//go:build windows || darwin || (linux && desktop)

package main

// The desktop's Wails v3 shell: one launch path, the page's message door, the tray. The
// window is a client - the agent is a detached background instance (docs/adr/0010). A
// platform file supplies the runtime gate, the window's own chrome fields, the tray glyph
// and the pre-Run failure surface; the rest of this file is shared by every desktop build.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/observability"
)

// desktopPlatform is what a platform's desktop build supplies to the one launch path.
type desktopPlatform struct {
	// navigation is the event a finished page load fires; it arms the chrome bound.
	navigation events.WindowEventType
	// trayIcon is the tray glyph. Both backends decode PNG.
	trayIcon []byte
	// appIcon is the mark handed to the application options. Windows sets it so the
	// window opens carrying the big icon at creation; other platforms leave it nil.
	appIcon []byte
	// setWindowIcon runs when the window is shown, with the window's native handle.
	// Windows uses it to send the mark to the small and big window icons; Wails v3.1.0
	// offers no per-window icon option there.
	setWindowIcon func(nativeWindow uintptr) error
	// trayTemplate marks the glyph as a macOS template image: the status bar tints one
	// alpha channel for the light and the dark bar, so no colour survives.
	trayTemplate bool
	// preflight is the window runtime gate, run before an agent is spawned.
	preflight func(logf agent.LoggerProvider, boot *desktopBootErrors) error
	// showBootError names a failure that happens before app.Run, where the user sees it.
	showBootError func(title, msg string)
	// setFrameless supplies the page's frame binding; the window's own SetFrameless is
	// the default. macOS keeps AppKit's title bar, so there the binding absorbs the
	// request - a frameless mac window has no drag surface the page can reach.
	setFrameless func(win *application.WebviewWindow) func(bool)
	// trayPress wires the status item's presses; the shared default is a left click that
	// opens the window and a right click that refreshes the checkable rows then opens
	// the menu. A macOS status item opens its menu on either button, so there the
	// refresh rides the same press.
	trayPress func(tray *application.SystemTray, refresh, open func())
	// tieOwner binds an agent this launch spawned to this process. Windows and linux
	// hold it through the handle ensureInstance already returned; macOS has no job
	// object, so the app's shutdown path signals the agent's process group.
	tieOwner func(app *application.App, owner instanceOwner)
}

// desktopSingleInstanceID is the one Wails instance lock: a second `omega desktop`
// wakes the first window instead of starting a second shell.
const desktopSingleInstanceID = "dev.omega.desktop"

// desktopWindowHook is the window surface the icon hook is registered on. Wails'
// *application.WebviewWindow satisfies it; the handle is read when the show event fires,
// because Wails creates the window during Run, after this registration.
type desktopWindowHook interface {
	RegisterHook(events.WindowEventType, func(*application.WindowEvent)) func()
	NativeWindow() unsafe.Pointer
}

// desktopRegisterWindowIconHook registers the show hook that hands the platform the
// window's handle on every show: before the taskbar button is drawn for the first time
// and again after each hide-to-tray cycle. A platform with no icon setter registers
// nothing.
func desktopRegisterWindowIconHook(win desktopWindowHook, platform desktopPlatform, warnf func(string, ...any)) {
	if platform.setWindowIcon == nil {
		return
	}
	win.RegisterHook(events.Common.WindowShow, func(*application.WindowEvent) {
		if err := platform.setWindowIcon(uintptr(win.NativeWindow())); err != nil {
			warnf("desktop: set the window icon: %v", err)
		}
	})
}

// desktopApplicationCallbacks are the shell-bound halves of the application options; the
// shell supplies the ones that close over its later locals.
type desktopApplicationCallbacks struct {
	errorHandler   func(error)
	notifier       *notifications.NotificationService
	rawMessage     func(application.Window, string, *application.OriginInfo)
	secondInstance func(application.SecondInstanceData)
}

// desktopApplicationOptions is the Wails application the shell runs. The mark comes from
// the platform here, so the options the launch hands Wails are pinned by a test.
func desktopApplicationOptions(platform desktopPlatform, callbacks desktopApplicationCallbacks) application.Options {
	return application.Options{
		Name:        "omega",
		Description: "omega desktop",
		Icon:        platform.appIcon,
		// Wails' own fatal paths (a window that cannot be created, a service failure)
		// land here; the WebView2 init failure is caught by the runtime gate above.
		ErrorHandler: callbacks.errorHandler,
		Services: []application.Service{
			application.NewService(callbacks.notifier),
		},
		RawMessageHandler: callbacks.rawMessage,
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               desktopSingleInstanceID,
			OnSecondInstanceLaunch: callbacks.secondInstance,
		},
		// macOS reads these; the other backends ignore them. A regular app has a dock
		// icon, menus and a focusable window, and the tray outlives the window: closing
		// it is a hide, never a quit.
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyRegular,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	}
}

// desktopShellLaunch is the launch every desktop build runs: runtime gate, agent,
// window, the page's surfaces, the tray, then the app loop.
func desktopShellLaunch(cfg Config, configPath string, platform desktopPlatform) error {
	// The fallback dialog's record: Wails discards its own logger, so the boot failure
	logger, logErr := observability.NewLogger(observability.Config{Enabled: cfg.Logging.Enabled, File: cfg.Logging.File})
	if logErr != nil {
		logger = observability.NopLogger{}
	}
	defer logger.Close()
	bootErrors := newDesktopBootErrors(logger, cfg.Logging.File, platform.showBootError)

	// The runtime gate runs before the agent and the window exist: a platform whose
	// window cannot open must not spawn an agent only to die beside it.
	if err := platform.preflight(logger, bootErrors); err != nil {
		return err
	}

	notifier := notifications.New()
	// A second launch restores this one; a hidden window needs Show, not just Restore.
	var shell *desktopShell
	var app *application.App
	// The page -> host door: the app's own surfaces answer raw JSON, never a server's
	// route. The handler is installed at New and bound to the window below, so a message
	// that arrives before the window exists is dropped rather than misrouted.
	var host *desktopHost
	app = application.New(desktopApplicationOptions(platform, desktopApplicationCallbacks{
		errorHandler: bootErrors.Handle,
		notifier:     notifier,
		rawMessage: func(_ application.Window, message string, info *application.OriginInfo) {
			if host == nil {
				return
			}
			if err := host.Handle(info, message); err != nil {
				logger.Warnf("desktop: dropped a page message: %v", err)
			}
		},
		secondInstance: func(application.SecondInstanceData) {
			if shell != nil {
				shell.openWindow()
			}
		},
	}))

	// The owner is this process's hold on an agent the launch SPAWNED, and nil when it
	// connected to one already running. It is held for the whole run: the platform's
	// release is the only thing that kills an owned agent.
	origin, owner, err := ensureInstance(cfg, configPath)
	if err != nil {
		// The failure is diagnosed: a held port is named, never a silent spinner.
		platform.showBootError("omega", err.Error())
		return err
	}
	if owner != nil && platform.tieOwner != nil {
		platform.tieOwner(app, owner)
	}

	// One dialog for both directions: a registration the app cannot read or write says
	// so, and the row re-reads status afterwards instead of guessing.
	autostart := newAutostartControl(wailsAutostart{manager: app.Autostart}, func(err error) {
		app.Dialog.Error().SetTitle("omega").SetMessage(autostartItemLabel + ": " + err.Error()).Show()
	})

	win := app.Window.NewWithOptions(desktopWindowOptions(origin))
	desktopRegisterWindowIconHook(win, platform, logger.Warnf)
	// Launch to tray: the window is created without a show. Hide before Run sets the
	// option the Wails Windows host reads at CreateWindowEx - no WS_VISIBLE, so no flash
	// and no taskbar seat - and a window that was never meant to show is not a boot
	// failure, so the gate stands down.
	if desktopStartsHidden(cfg) {
		win.Hide()
		bootErrors.WindowUp()
	}

	// The app's own surfaces, bound to the window they drive: the list (stored in THIS
	// home's config.yaml, whatever server the page came from), the window options, the
	// origin the window is showing, and the frame state. omegaSettings is the one
	// validator and writer.
	appSettings := &omegaSettings{path: configPath}
	host = newDesktopHost(origin, appSettings)
	host.setWindowOptions(appSettings, autostart)
	host.emit = func(name string, payload any) { app.Event.Emit(name, payload) }
	host.setFrameless = func(frameless bool) { win.SetFrameless(frameless) }
	if platform.setFrameless != nil {
		host.setFrameless = platform.setFrameless(win)
	}
	host.navigate = func(url string) { win.SetURL(url) }
	// Every load gets its chance to announce the page's own chrome; a silent page on
	// another origin hands the caption back to the OS.
	win.RegisterHook(platform.navigation, func(*application.WindowEvent) {
		host.beginNavigation()
	})

	// The caption cells' presses come back here: the hit test routes them to the page,
	// so the page names the action and the shell decides it. shell is bound below, before
	// Run - no press can arrive earlier.
	for _, event := range desktopWindowEvents {
		app.Event.On(event, func(*application.CustomEvent) {
			desktopWindowAction(win, shell, event)
		})
	}

	// The tray's update row talks to the home's own engine - the desktop adds an
	// affordance, never a second updater.
	updates := newTrayUpdates(origin,
		func(title, body string) {
			application.InvokeSync(func() {
				app.Dialog.Info().SetTitle(title).SetMessage(body).Show()
			})
		},
		func(title, body string, yes func()) {
			application.InvokeSync(func() {
				dialog := app.Dialog.Question()
				dialog.SetTitle(title)
				dialog.SetMessage(body)
				dialog.AddButtons([]*application.Button{
					{Label: "Restart now", IsDefault: true, Callback: yes},
					{Label: "Later", IsCancel: true},
				})
				dialog.Show()
			})
		})

	shell = newDesktopShell(
		func() { win.Show(); win.Restore(); win.Focus() },
		func() { win.Hide() },
		func() { app.Quit() },
		autostart,
	)
	shell.setUpdates(updates)
	// Both window decisions are read per press from the app's own config, so a save in
	// the pane (or a hand edit) applies at once; an unreadable file keeps this snapshot.
	launchPolicy := desktopWindowPolicy{
		MinimizeToTray: cfg.Desktop.MinimizeToTray,
		CloseToTray:    cfg.Desktop.CloseToTray,
	}
	shell.setWindowPolicy(func() desktopWindowPolicy {
		return desktopWindowPolicyNow(configPath, launchPolicy)
	})
	// A session with no StatusNotifier host registers no tray; the close and minimize
	// presses read it here, so the window is never hidden behind an icon that is not drawn.
	shell.setTrayAvailable(func() bool { return !bootErrors.TrayUnavailable() })
	// The way back is the app's too: the tray's Connection rows come from the app-local
	// list, not from whatever page the window is showing, and home is the origin this
	// launch resolved - the one row no list and no page can take away.
	shell.setInstances(host.instances, host.ActiveOrigin, host.SwitchTo)
	shell.setHome(host.HomeOrigin)
	win.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		shell.windowClosing(event.Cancel)
	})
	// The boot gate: an error after this event is a running app's complaint, not a
	// window that failed to open.
	win.RegisterHook(events.Common.WindowShow, func(*application.WindowEvent) {
		bootErrors.WindowUp()
	})

	tray := app.SystemTray.New()
	if platform.trayTemplate {
		tray.SetTemplateIcon(platform.trayIcon)
	} else {
		tray.SetIcon(platform.trayIcon)
	}
	tray.SetTooltip("omega")
	menu := app.Menu.New()
	type menuRow struct {
		entry desktopMenuEntry
		item  *application.MenuItem
	}
	rows := make([]menuRow, 0, 4)
	var connection *application.Menu
	for _, entry := range shell.menu() {
		// A submenu is filled where the popup is drawn (fillConnections below): its rows
		// are live data, not the snapshot a startup build would freeze.
		if entry.Children != nil {
			connection = menu.AddSubmenu(entry.Label)
			continue
		}
		var item *application.MenuItem
		if entry.Checked == nil {
			item = menu.Add(entry.Label)
		} else {
			item = menu.AddCheckbox(entry.Label, entry.Checked())
		}
		item.OnClick(func(*application.Context) {
			entry.Action()
			if entry.Checked == nil {
				return
			}
			// The native row flipped itself on the click; the registration decides.
			checked := entry.Checked()
			application.InvokeSync(func() { item.SetChecked(checked) })
		})
		rows = append(rows, menuRow{entry: entry, item: item})
	}
	tray.SetMenu(menu)

	// Every app-local row, the window's own origin checked, one click to switch. Read at
	// open, so a row the pane saved a moment ago is already there and the check follows a
	// switch the page made.
	fillConnections := func() {
		if connection == nil {
			return
		}
		connection.Clear()
		for _, child := range shell.connectionRows() {
			row := child
			var item *application.MenuItem
			if row.Checked == nil {
				item = connection.Add(row.Label)
			} else {
				item = connection.AddCheckbox(row.Label, row.Checked())
			}
			item.OnClick(func(*application.Context) {
				if row.Action != nil {
					row.Action()
				}
			})
		}
		// The tray's popup is its own native snapshot, so a row added to this tree stays
		// invisible until the popup is rebuilt from it. Update is that lever.
		application.InvokeSync(func() { menu.Update() })
	}

	// The popup is a native snapshot and Wails exposes no will-open hook, so every
	// checkable row is re-read in the press that opens it. A registration changed
	// outside the tray (regedit, an installer, System Settings) then shows the truth.
	refresh := func() {
		fillConnections()
		for _, row := range rows {
			if row.entry.Checked != nil {
				row.item.SetChecked(row.entry.Checked())
			}
		}
	}
	if platform.trayPress != nil {
		platform.trayPress(tray, refresh, shell.openWindow)
	} else {
		tray.OnClick(shell.openWindow)
		tray.OnRightClick(func() {
			refresh()
			tray.OpenMenu()
		})
	}

	// A toast click asks for the window: the same action as the "Open omega" item.
	notifier.OnNotificationResponse(func(notifications.NotificationResult) { shell.openWindow() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The tray follows the window's ACTIVE origin, not the launch origin: a switch to a
	// saved remote instance moves the toasts with it.
	go newNoticeConsumer(host.ActiveOrigin, wailsToastSink{svc: notifier}).Run(ctx)

	// A spawned agent dies with this process: its job handle closes on exit. An agent
	// this launch found is never touched, and closing the window only hides it.
	runErr := app.Run()
	// The instance this launch spawned dies with it; one the launch found is untouched.
	if owner != nil {
		owner.release()
	}
	// A window that never came up usually exits inside Run; this covers a run that
	// returns cleanly with the window still down, and the boot gate turns the usual case
	// into a second log line only.
	bootErrors.Handle(runErr)
	return runErr
}

// desktopBaseWindowOptions is the window every desktop build opens: omega's own header
// IS the title bar, so the frame is off and the whole window rect is the page's. 420 is
// the floor because the band's fold range sits inside the designed layout: narrow.ts
// folds the clock below 620 and the layout icons below 470, so a window dragged to its
// floor still spans both rungs instead of opening under the whole ladder.
// AllowSimpleEventEmit is the caption cells' return path: the page sends the bare
// omega:window:* name back and the host performs it.
func desktopBaseWindowOptions(origin string) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Title:                "omega",
		URL:                  origin,
		Width:                1280,
		Height:               860,
		MinWidth:             420,
		MinHeight:            480,
		Frameless:            true,
		AllowSimpleEventEmit: true,
	}
}

// The caption cells' page -> host names. The page's WindowControls sends the bare name
// (wails:event:emit:<name>); desktopWindowAction performs it.
const (
	desktopWindowEventMinimise       = "omega:window:minimise"
	desktopWindowEventToggleMaximise = "omega:window:toggle-maximise"
	desktopWindowEventClose          = "omega:window:close"
)

var desktopWindowEvents = []string{
	desktopWindowEventMinimise,
	desktopWindowEventToggleMaximise,
	desktopWindowEventClose,
}

// captionWindow is the slice of the Wails window the caption cells drive. A test counts
// the calls instead of moving a window.
type captionWindow interface {
	Minimise() application.Window
	ToggleMaximise()
	Close()
}

// desktopWindowAction performs one caption-cell press. The minimize press asks the shell
// - hide to the tray, or the OS minimize - so that decision has one home; close rides the
// existing WindowClosing hook, so the close cell follows close-to-tray too.
func desktopWindowAction(win captionWindow, shell *desktopShell, event string) {
	switch event {
	case desktopWindowEventMinimise:
		shell.minimizeWindow(func() { win.Minimise() })
	case desktopWindowEventToggleMaximise:
		win.ToggleMaximise()
	case desktopWindowEventClose:
		win.Close()
	}
}

// The app-local surfaces the page asks for over the raw message door. Each body is one
// JSON object whose `omega` member names it; anything that is not one of these is
// dropped, never guessed at. `instances:switch` keeps its member name and carries a row
// KEY, not a destination: the host resolves it against the shell's own list.
// `window:set` names one window row and its new state.
const (
	desktopMessageGetInstances    = "instances:get"
	desktopMessageSaveInstances   = "instances:save"
	desktopMessageSwitchInstance  = "instances:switch"
	desktopMessageChromeReady     = "chrome:ready"
	desktopMessageGetWindow       = "window:get"
	desktopMessageSetWindow       = "window:set"
	desktopInstancesEvent         = "omega:instances"
	desktopWindowOptionsEvent     = "omega:window-options"
	desktopChromeReadyBoundWindow = 5 * time.Second
)

// desktopInstancesReply is the answer to every instance request: the app's list and the
// refusal when a write was declined. The pane renders the words; the bar repaints.
//
// `home` is the desktop's own local origin, the one place this window was launched on. It
// is shell-side state, not page-callable: home is resolved from the launch config, held by
// the host, and read by the tray from the shell's own store. No page message can set,
// retarget, hide or redefine it - the message door admits four bodies and none of them is
// home, a switch only shows a member of the shell's own set, and the tray is app-level, so
// a loaded page has no channel to it at all. The field is a READ on the answer the shell
// already sends that page; it widens nothing beyond the connection list that answer
// already carries, and a page that ignores it loses only its own badge, never the route.
type desktopInstancesReply struct {
	Instances []core.SavedInstance `json:"instances"`
	Error     string               `json:"error"`
	Home      string               `json:"home"`
}

// desktopWindowReply is the answer to every window-options request: the four rows'
// states, re-read, and the refusal when a write was declined. Start with system is the
// OS registration the tray row reads too; the other three are the app's config.yaml.
type desktopWindowReply struct {
	StartWithSystem bool   `json:"start_with_system"`
	StartMinimized  bool   `json:"start_minimized"`
	MinimizeToTray  bool   `json:"minimize_to_tray"`
	CloseToTray     bool   `json:"close_to_tray"`
	Error           string `json:"error"`
}

// desktopRequest is one decoded message body. `key` is a row key: the switch body's `url`
// member, or the window body's row name. `value` is the window body's new state.
type desktopRequest struct {
	kind      string
	instances []core.SavedInstance
	key       string
	value     bool
}

// decodeDesktopRequest parses one page message. Malformed JSON and an unknown `omega`
// member are refusals carried back to the caller's log, never a silent no-op.
func decodeDesktopRequest(raw string) (desktopRequest, error) {
	var body struct {
		Omega     string               `json:"omega"`
		Instances []core.SavedInstance `json:"instances"`
		URL       string               `json:"url"`
		Key       string               `json:"key"`
		Value     *bool                `json:"value"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return desktopRequest{}, fmt.Errorf("not a desktop message: %v", err)
	}
	switch body.Omega {
	case desktopMessageGetInstances, desktopMessageChromeReady, desktopMessageGetWindow:
		return desktopRequest{kind: body.Omega}, nil
	case desktopMessageSaveInstances:
		return desktopRequest{kind: body.Omega, instances: body.Instances}, nil
	case desktopMessageSwitchInstance:
		if strings.TrimSpace(body.URL) == "" {
			return desktopRequest{}, errors.New("instances:switch carries no url")
		}
		return desktopRequest{kind: body.Omega, key: body.URL}, nil
	case desktopMessageSetWindow:
		if strings.TrimSpace(body.Key) == "" {
			return desktopRequest{}, errors.New("window:set carries no key")
		}
		if body.Value == nil {
			return desktopRequest{}, fmt.Errorf("window:set for %s carries no value", body.Key)
		}
		return desktopRequest{kind: body.Omega, key: body.Key, value: *body.Value}, nil
	case "":
		return desktopRequest{}, errors.New("not a desktop message: no omega member")
	default:
		return desktopRequest{}, fmt.Errorf("unknown desktop message %q", body.Omega)
	}
}

// desktopFrameDecision is what the host does about the caption at the end of a
// navigation's bound.
type desktopFrameDecision int

const (
	// desktopFrameKeep: the page carries omega's own title bar, so the frame stays off.
	desktopFrameKeep desktopFrameDecision = iota
	// desktopFrameRestore: nothing announced a title bar on a foreign page, so the OS
	// draws the caption and the three cells exist again.
	desktopFrameRestore
)

// desktopFrameOf decides the frame at the end of a navigation's bound. A page that
// announced its chrome keeps the frameless frame; a silent page keeps it too when it is
// the app's own origin, because a cold start must never flash a native bar under omega's
// header.
func desktopFrameOf(chromeReady bool, activeOrigin, appOrigin string) desktopFrameDecision {
	if chromeReady {
		return desktopFrameKeep
	}
	if desktopOriginKey(activeOrigin) == desktopOriginKey(appOrigin) {
		return desktopFrameKeep
	}
	return desktopFrameRestore
}

// desktopChromeBoundWindow bounds how long a freshly loaded page gets to announce its own
// chrome. A test seam: a test must not wait on a wall clock.
var desktopChromeBoundWindow = func(d time.Duration, fn func()) *time.Timer {
	return time.AfterFunc(d, fn)
}

// desktopWindowStore is the app's own window options: three booleans in its config.yaml,
// read and written through the one settings store (the same atomic writer as every knob).
type desktopWindowStore interface {
	WindowOptions() (DesktopConfig, error)
	SaveWindowOption(key string, on bool) error
}

// desktopHost is the app behind the window: the connection list, the window options, the
// origin the window shows, and the frame state. It takes no Wails type in its decisions,
// so the whole surface is assertable without a window.
type desktopHost struct {
	mu           sync.Mutex
	appOrigin    string
	activeOrigin string
	chromeReady  bool
	bound        *time.Timer

	instances    desktopInstanceStore
	windows      desktopWindowStore
	autostart    *autostartControl
	emit         func(name string, payload any)
	setFrameless func(bool)
	navigate     func(string)
}

func newDesktopHost(appOrigin string, store desktopInstanceStore) *desktopHost {
	return &desktopHost{appOrigin: appOrigin, activeOrigin: appOrigin, instances: store}
}

// setWindowOptions binds the pane's four-row surface: the app's own config store, and the
// ONE autostart control the tray row also flips. Nil leaves the rows absent - a hand-built
// host in a test answers the refusal instead of guessing a state.
func (h *desktopHost) setWindowOptions(store desktopWindowStore, autostart *autostartControl) {
	h.windows = store
	h.autostart = autostart
}

// ActiveOrigin is the origin the window is showing: the tray's check mark and the frame
// rule both read it.
func (h *desktopHost) ActiveOrigin() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.activeOrigin
}

// HomeOrigin is the origin the window was launched on. It never moves - a switch rewrites
// the active origin only - and it is the ONE holder of the value: the tray's home row and
// the instances answer's `home` member both read it here.
func (h *desktopHost) HomeOrigin() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.appOrigin
}

func (h *desktopHost) setActiveOrigin(origin string) {
	h.mu.Lock()
	h.activeOrigin = origin
	h.mu.Unlock()
}

// SwitchTo shows url in the window. The host records it first, so the check mark and the
// frame rule already know the page the load is about to produce.
func (h *desktopHost) SwitchTo(url string) {
	h.switchTo(url)
}

// accepts is the trust gate on the door: only the window's own top document may ask, and
// a child frame of another origin may not. The two engines report different halves of
// that, so both are honoured: WebView2 names the top document's origin on every message
// and has no main-frame bit; WKWebView names the message's own origin and its frame bit.
func (h *desktopHost) accepts(info *application.OriginInfo) bool {
	if info == nil {
		return false
	}
	active := desktopOriginKey(h.ActiveOrigin())
	if active == "" {
		return false
	}
	if top := desktopOriginKey(info.TopOrigin); top != "" {
		if top != active {
			return false
		}
		if !info.IsMainFrame && desktopOriginKey(info.Origin) != "" && desktopOriginKey(info.Origin) != top {
			return false
		}
		return true
	}
	return info.IsMainFrame && desktopOriginKey(info.Origin) == active
}

// Handle routes one raw page message. The error is the caller's log line, never the page's
// answer: an accepted request answers on the event.
func (h *desktopHost) Handle(info *application.OriginInfo, raw string) error {
	if !h.accepts(info) {
		return fmt.Errorf("not the window's own page (%q over %q, showing %q)",
			originOf(info), topOriginOf(info), h.ActiveOrigin())
	}
	request, err := decodeDesktopRequest(raw)
	if err != nil {
		return err
	}
	switch request.kind {
	case desktopMessageGetInstances:
		h.answerInstances("")
	case desktopMessageSaveInstances:
		h.saveInstances(request.instances)
	case desktopMessageSwitchInstance:
		h.switchToRow(request.key)
	case desktopMessageChromeReady:
		h.chromeArmed()
	case desktopMessageGetWindow:
		h.answerWindowOptions("")
	case desktopMessageSetWindow:
		h.setWindowOption(request.key, request.value)
	}
	return nil
}

// answerWindowOptions is the one shape of every window-options answer: the four states,
// re-read, and the refusal when a write was declined. Start with system reads the OS
// registration on every answer - nothing here caches either.
func (h *desktopHost) answerWindowOptions(refusal string) {
	reply := desktopWindowReply{Error: refusal}
	if h.autostart != nil {
		reply.StartWithSystem = h.autostart.checked()
	}
	if h.windows == nil {
		if reply.Error == "" {
			reply.Error = "this window has no options surface"
		}
	} else if options, err := h.windows.WindowOptions(); err != nil {
		if reply.Error == "" {
			reply.Error = err.Error()
		}
	} else {
		reply.StartMinimized = options.StartMinimized
		reply.MinimizeToTray = options.MinimizeToTray
		reply.CloseToTray = options.CloseToTray
	}
	h.emit(desktopWindowOptionsEvent, reply)
}

// setWindowOption flips one row. Start with system is the registration the tray row flips
// (the same autostartControl); the other three are the app's own config, written through
// the same atomic writer every knob uses.
func (h *desktopHost) setWindowOption(key string, on bool) {
	if h.windows == nil || h.autostart == nil {
		h.answerWindowOptions("this window has no options surface")
		return
	}
	if key == desktopOptionStartWithSystem {
		h.autostart.apply(on)
		h.answerWindowOptions("")
		return
	}
	if err := h.windows.SaveWindowOption(key, on); err != nil {
		h.answerWindowOptions(err.Error())
		return
	}
	h.answerWindowOptions("")
}

// answerInstances emits the app's list, with a refusal in place of an empty error when a
// write was declined.
func (h *desktopHost) answerInstances(refusal string) {
	list, err := h.instances.Instances()
	if err != nil && refusal == "" {
		refusal = err.Error()
	}
	h.emit(desktopInstancesEvent, h.instancesReply(list, refusal))
}

// instancesReply is the one shape of every instance answer, so a read, a save and a
// refusal all carry the same list, the same words and the same home.
func (h *desktopHost) instancesReply(list []core.SavedInstance, refusal string) desktopInstancesReply {
	if list == nil {
		list = []core.SavedInstance{}
	}
	return desktopInstancesReply{Instances: list, Error: refusal, Home: h.HomeOrigin()}
}

// saveInstances validates through core.NormalizeInstances and writes through the one
// atomic writer. A refusal answers with the host's words and the list unchanged.
func (h *desktopHost) saveInstances(rows []core.SavedInstance) {
	list, err := core.NormalizeInstances(rows)
	if err != nil {
		h.answerInstances(err.Error())
		return
	}
	if err := h.instances.SaveInstances(list); err != nil {
		h.answerInstances(err.Error())
		return
	}
	h.emit(desktopInstancesEvent, h.instancesReply(list, ""))
}

// switchTo navigates the WINDOW to an address the shell itself owns: the tray's rows come
// from the store and from home, and every switch inside the desktop is the host's, so the
// active origin is never a guess. The page's own switch takes switchToRow, which resolves
// its key first. A browser tab keeps navigating itself.
func (h *desktopHost) switchTo(raw string) {
	rows, err := core.NormalizeInstances([]core.SavedInstance{{Name: "switch", URL: raw}})
	if err != nil {
		h.answerInstances(err.Error())
		return
	}
	target := rows[0].URL
	h.setActiveOrigin(target)
	h.navigate(target)
}

// switchToRow performs a page's switch. The body names a row KEY, never a destination:
// the key resolves against the shell's own set and a miss navigates nothing, answering
// the refusal on omega:instances. No loaded page can steer the window outside the list.
func (h *desktopHost) switchToRow(key string) {
	target, refusal := h.resolveRow(key)
	if refusal != "" {
		h.answerInstances(refusal)
		return
	}
	h.switchTo(target)
}

// resolveRow resolves one page-supplied key against the shell's own set - home plus the
// saved list - by exact normalized address first, then by origin. It answers the member's
// own spelling, so the page cannot smuggle a path onto a row's address, and a miss answers
// the refusal. An unreadable list costs only the list's members, never home.
func (h *desktopHost) resolveRow(key string) (string, string) {
	normalized, err := core.NormalizeInstances([]core.SavedInstance{{Name: "switch", URL: key}})
	if err != nil {
		return "", err.Error()
	}
	wanted := normalized[0].URL
	list, listErr := h.instances.Instances()
	members := make([]string, 0, len(list)+1)
	if home := h.HomeOrigin(); home != "" {
		members = append(members, home)
	}
	for _, row := range list {
		members = append(members, row.URL)
	}
	for _, member := range members {
		if member == wanted {
			return member, ""
		}
	}
	if wantedKey := desktopOriginKey(wanted); wantedKey != "" {
		for _, member := range members {
			if desktopOriginKey(member) == wantedKey {
				return member, ""
			}
		}
	}
	if listErr != nil {
		return "", fmt.Sprintf("%s is not one of this desktop's connections (%v)", wanted, listErr)
	}
	return "", fmt.Sprintf("%s is not one of this desktop's connections", wanted)
}

// beginNavigation arms the chrome bound for the page that just loaded.
func (h *desktopHost) beginNavigation() {
	h.mu.Lock()
	if h.bound != nil {
		h.bound.Stop()
	}
	h.chromeReady = false
	h.bound = desktopChromeBoundWindow(desktopChromeReadyBoundWindow, h.expireChromeBound)
	h.mu.Unlock()
}

// expireChromeBound is what the bound runs: a silent page on another origin gets the OS
// caption. It is a method rather than a closure so the test drives it without a clock.
func (h *desktopHost) expireChromeBound() {
	h.mu.Lock()
	ready := h.chromeReady
	active := h.activeOrigin
	h.bound = nil
	h.mu.Unlock()
	if desktopFrameOf(ready, active, h.appOrigin) == desktopFrameRestore {
		h.setFrameless(false)
	}
}

// chromeArmed answers the page's announcement: the frame goes frameless (already is, on a
// cold start) and the bound stands down. A late arm after the OS took the caption puts
// omega's own title bar back.
func (h *desktopHost) chromeArmed() {
	h.mu.Lock()
	h.chromeReady = true
	if h.bound != nil {
		h.bound.Stop()
		h.bound = nil
	}
	h.mu.Unlock()
	h.setFrameless(true)
}

// originOf / topOriginOf keep the refusal message honest when a nil record arrives.
func originOf(info *application.OriginInfo) string {
	if info == nil {
		return ""
	}
	return info.Origin
}

func topOriginOf(info *application.OriginInfo) string {
	if info == nil {
		return ""
	}
	return info.TopOrigin
}

// wailsAutostart is the production autostartBackend: Wails v3 owns the registration
// (the Run key on Windows), so omega never hand-rolls one.
type wailsAutostart struct {
	manager *application.AutostartManager
}

// Status reports whether a registration points at THIS binary.
func (w wailsAutostart) Status() (bool, error) {
	st, err := w.manager.Status()
	if err != nil {
		return false, err
	}
	return st.Enabled, nil
}

// Enable pins the value name and carries the caller's launch arguments.
func (w wailsAutostart) Enable(args []string) error {
	return w.manager.EnableWithOptions(application.AutostartOptions{
		Identifier: autostartIdentifier,
		Arguments:  args,
	})
}

// Disable removes the registration; Wails no-ops when there is none.
func (w wailsAutostart) Disable() error { return w.manager.Disable() }

// wailsToastSink is the native toast surface behind the consumer.
type wailsToastSink struct {
	svc *notifications.NotificationService
}

func (s wailsToastSink) SendToast(id, title, body string) error {
	return s.svc.SendNotification(notifications.NotificationOptions{ID: id, Title: title, Body: body})
}
