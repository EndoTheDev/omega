//go:build windows

package main

// The Windows desktop build: the Wails v3 window over the home's agent, linked as a
// GUI-subsystem image. The shell itself is desktop_shell.go; this file is the platform.

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/EndoTheDev/omega/agent"
)

// desktopTrayIcon is the omega mark in the ICO's seven sizes: the tray glyph and the
// window icon (the application icon at creation and both window icons on show), a
// dark disc carrying a white omega, so it reads on both light and dark taskbars.
//
//go:embed assets/omega.ico
var desktopTrayIcon []byte

// autostartIdentifier is the Run value name: stable, so a repeated enable rewrites the
// one entry instead of stacking a second.
const autostartIdentifier = "omega"

// autostartItemLabel is the tray row's words on Windows.
const autostartItemLabel = "Start with Windows"

// desktopRuntimeName / desktopRuntimeHelp are the fallback dialog's words for this
// platform's window runtime.
const (
	desktopRuntimeName = "WebView2"
	desktopRuntimeHelp = "The Microsoft Edge WebView2 Runtime is missing or failed to start. " +
		"Install it from https://go.microsoft.com/fwlink/p/?LinkId=2124703 and start omega again."
)

// desktopWindowSupported: the window is the Windows desktop surface.
func desktopWindowSupported() error { return nil }

// bareLaunchWantsDesktop reports a shell launch: no parent console to attach to. A
// terminal launch attached at startup and keeps the CLI loop; the console itself is the
// discriminator, so no process or file-manager list is involved.
func bareLaunchWantsDesktop() bool {
	return !attachCallerConsole()
}

// desktopLaunch connects the one window to the home's agent, starting a detached
// instance when none answers.
func desktopLaunch(cfg Config, configPath string) error {
	return desktopShellLaunch(cfg, configPath, windowsDesktopPlatform)
}

// windowsDesktopPlatform is the Windows half of the launch: the WebView2 runtime gate,
// the windowed-hosting window fields and the native pre-Run box.
var windowsDesktopPlatform = desktopPlatform{
	navigation: events.Windows.WebViewNavigationCompleted,
	trayIcon:   desktopTrayIcon,
	appIcon:    desktopTrayIcon,
	setWindowIcon: func(win *application.WebviewWindow) error {
		return desktopApplyWindowIcon(w32.HWND(win.NativeWindow()))
	},
	preflight: windowsRuntimeGate,
	showBootError: func(title, msg string) {
		desktopBootBox(title, msg)
	},
}

// desktopWindowIcons caches the HICONs made from the embedded mark: the window keeps
// the handles it was set to, so they are made once per process.
var desktopWindowIcons struct {
	once  sync.Once
	small w32.HICON
	big   w32.HICON
}

// desktopApplyWindowIcon puts the omega mark on the window through its handle:
// ICON_SMALL is the taskbar button and the preview title line, ICON_BIG the Alt+Tab
// entry. Wails v3.1.0 only sends ICON_BIG itself (from the application Icon option, or
// resource id 3 when the build carries it) and exposes no Windows API for the small
// icon, so both are sent here; the metric-sized ICO entries supply the pixels.
func desktopApplyWindowIcon(hwnd w32.HWND) error {
	if hwnd == 0 {
		return errors.New("the window has no handle yet")
	}
	desktopWindowIcons.once.Do(func() {
		if small, err := w32.CreateSmallHIconFromImage(desktopTrayIcon); err == nil {
			desktopWindowIcons.small = small
		}
		if big, err := w32.CreateLargeHIconFromImage(desktopTrayIcon); err == nil {
			desktopWindowIcons.big = big
		}
	})
	if desktopWindowIcons.small == 0 || desktopWindowIcons.big == 0 {
		return errors.New("the embedded icon set did not produce a window icon")
	}
	w32.SetWindowIcon(hwnd, desktopWindowIcons.small)
	w32.SendMessage(hwnd, w32.WM_SETICON, w32.ICON_BIG, uintptr(desktopWindowIcons.big))
	return nil
}

// windowsRuntimeGate refuses a host with no WebView2 before an agent or a window exists.
// Wails installs its error handler on the WebView2 instance and then resets it from that
// instance's Close before the failure callback runs (internal/webview2 Chromium.Embed ->
// EmbedWithError defer Close -> ShuttingDown), so a missing runtime exits the process with
// the handler never called. The gate is the only surface that survives that path.
func windowsRuntimeGate(logger agent.LoggerProvider, bootErrors *desktopBootErrors) error {
	version, probeErr := desktopWebView2Version()
	if probeErr != nil {
		// An unreadable registry is not a missing runtime: let Wails try.
		logger.Warnf("desktop: check the WebView2 runtime: %v", probeErr)
	}
	if probeErr != nil || version != "" {
		return nil
	}
	bootErr := errors.New("no WebView2 runtime is installed (Software\\Microsoft\\EdgeUpdate\\ClientState)")
	bootErrors.Handle(bootErr)
	return fmt.Errorf("desktop: %w", bootErr)
}

// desktopWindowOptions is the window this platform opens: omega's own header IS the
// title bar, so the frame is off and the whole window rect is the page's.
//
// The window is WINDOWED-hosted (no WebView2CompositionHosting): a composition-hosted
// controller replays mouse input through SendMouseInput and never gives Chromium an OLE
// drag source, so a page drag (the dock's tab move) starts and is cancelled at once -
// dragstart then dragend, no dragover, no drop. Windowed hosting keeps the child HWND
// that owns the drag. NonClientRegionSupport is what turns the header's app-region
// surface into the native caption in that mode (the frame drag and the double-click
// maximise); the border resize is the page's no-drag edge strips reporting to this
// window, so all four edges - the top one under the header band included - are grabbable.
//
// Decorations stay on for the Win11 shadow and rounded corners; resizing stays enabled.
//
// AllowSimpleEventEmit is the caption cells' return path: a press on a minimize /
// maximize / close region is forwarded to the page as mouse input instead of being
// performed, so the page sends the bare event name back (see desktopWindowEvents). The
// shortcut carries names only and cannot reach the binding path, but a script in this
// window could trigger those three handlers - window chrome, on the same loopback
// channel the whole app already trusts.
//
// DefaultContextMenuDisabled turns off WebView2's own menu: every content surface answers
// with the SPA's one menu, so the runtime's spelling and navigation rows would be a second
// menu in another visual language. The flag is a no-op outside the Windows runtime.
func desktopWindowOptions(origin string) application.WebviewWindowOptions {
	options := desktopBaseWindowOptions(origin)
	options.DefaultContextMenuDisabled = true
	// 340 is the floor the SPA's narrow layout is designed for (narrow.ts NARROW_MAX_PX = 360).
	options.Windows = application.WindowsWindow{
		NonClientRegionSupport: true,
	}
	return options
}

// spawnDetachedServe starts `omega serve` from this binary as a console-detached
// background process and ties it to this process's job object: the child gets no
// console, and it dies when the desktop does.
func spawnDetachedServe(configPath string) (instanceProcess, instanceOwner, error) {
	job, err := newInstanceJob()
	if err != nil {
		return nil, nil, err
	}
	proc, err := startDetachedServe(configPath)
	if err != nil {
		return nil, nil, err
	}
	if err := job.assign(proc); err != nil {
		return nil, nil, fmt.Errorf("the agent did not join the desktop's job, so it would outlive the desktop: %w", err)
	}
	return proc, job, nil
}

// startDetachedServe starts `omega serve` from this binary with no console window and
// no parent-death tie. The updater's restart uses it too: that child must outlive the
// process that spawned it.
func startDetachedServe(configPath string) (*os.Process, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"serve"}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}

// desktopWebView2Version is the runtime probe. A test seam: the missing-runtime gate is
// asserted on a host whose WebView2 works.
var desktopWebView2Version = webView2RuntimeVersion

// webView2ClientStateKeys are the Evergreen runtime's registration keys in the loader's
// channel order - stable, beta, dev, canary.
var webView2ClientStateKeys = []string{
	`{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`,
	`{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}`,
	`{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}`,
	`{65C35B14-6C1D-4122-AC46-7148CC9D6497}`,
}

// webView2RuntimeVersion is the same lookup the WebView2 loader makes: an install writes
// an EBWebView folder naming its version under one of the client-state keys. An empty
// version with no error is the "nobody is home" answer, which Wails cannot survive. The
// loader's fixed-version override is honoured too, so a developer pointing at a local
// runtime is never told the runtime is missing.
func webView2RuntimeVersion() (string, error) {
	if dir := os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER"); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return "fixed-version runtime at " + dir, nil
		}
	}
	for _, uuid := range webView2ClientStateKeys {
		for _, hive := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			version, err := webView2ClientStateVersion(hive, uuid)
			if err != nil {
				return "", err
			}
			if version != "" {
				return version, nil
			}
		}
	}
	return "", nil
}

func webView2ClientStateVersion(hive registry.Key, uuid string) (string, error) {
	key, err := registry.OpenKey(hive, `Software\Microsoft\EdgeUpdate\ClientState\`+uuid, registry.READ|registry.WOW64_32KEY)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer key.Close()
	folder, _, err := key.GetStringValue("EBWebView")
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if folder == "" {
		return "", nil
	}
	return filepath.Base(folder), nil
}

// desktopBootBox is the surface the fallback dialog draws on; the native box hardcodes
// the "omega" caption. A test seam: a native box would block a headless test.
var desktopBootBox = func(_ string, msg string) { showBootError(msg) }

// showBootError names a pre-Run boot failure in a native message box. The Wails
// dialog manager refuses to draw before app.Run, and a boot failure is exactly that
// state, so the box is the native one.
func showBootError(msg string) {
	text, terr := windows.UTF16PtrFromString(msg)
	caption, cerr := windows.UTF16PtrFromString("omega")
	if terr != nil || cerr != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
}

// spawnSetupConsole runs the reused setup wizard in its own console, so a first-run
// desktop launch is not a dead end. The parent exits immediately; the next launch
// finds config.yaml and opens the window.
func spawnSetupConsole() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "setup")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	// A console-attached parent can hand the wizard the live console; a windowless
	// parent (Explorer launch) cannot, and the child then reads the null device.
	if in, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		defer in.Close()
		cmd.Stdin = in
		if out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			defer out.Close()
			cmd.Stdout, cmd.Stderr = out, out
		}
	}
	return cmd.Start()
}
