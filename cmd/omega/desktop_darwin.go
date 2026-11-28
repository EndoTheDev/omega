//go:build darwin

package main

// The macOS half of the desktop shell: the runtime gate (none - WebKit ships with the
// OS), the native-titlebar window, the template tray glyph and the process plumbing. The
// shared half is desktop_shell.go. UNSIGNED by ruling: a first launch is right-click >
// Open (docs/cli.md). The window is a client - the agent is detached (docs/adr/0010).

import (
	_ "embed"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/EndoTheDev/omega/agent"
)

// desktopTrayIcon is the status-bar glyph: a template image, so macOS tints one alpha
// channel for the light and the dark menu bar. scripts/desktopicon renders it.
//
//go:embed assets/omega-tray.png
var desktopTrayIcon []byte

// autostartIdentifier is the login item's label: the bundle id, so the SMAppService and
// LaunchAgent paths both name the app itself.
const autostartIdentifier = "dev.omega.desktop"

// autostartItemLabel is the tray row's words on macOS.
const autostartItemLabel = "Start at login"

// desktopRuntimeName/Help name the window runtime in a boot failure; WebKit needs no
// install, so the log below carries the cause.
const (
	desktopRuntimeName = "WebKit"
	desktopRuntimeHelp = "The system WebKit view did not start. Reopen omega; the cause is in the log below."
)

// desktopWindowSupported: the window is the 0.19.x desktop surface.
func desktopWindowSupported() error { return nil }

// bareLaunchWantsDesktop: a Finder or Dock launch has no terminal on stdin, so a bare
// launch opens the window; a launch typed into a terminal keeps the CLI loop.
func bareLaunchWantsDesktop() bool {
	return !term.IsTerminal(int(os.Stdin.Fd()))
}

// desktopLaunch connects the one window to the home's agent.
func desktopLaunch(cfg Config, configPath string) error {
	return desktopShellLaunch(cfg, configPath, darwinDesktopPlatform)
}

// desktopDarwinPlatform is macOS' half of the launch: no runtime probe (WKWebView ships
// with the OS), the mac navigation hook, the template tray glyph, the native pre-Run alert
// and the process-group hold on an agent this launch started.
var darwinDesktopPlatform = desktopPlatform{
	navigation:   events.Mac.WebViewDidFinishNavigation,
	trayIcon:     desktopTrayIcon,
	trayTemplate: true,
	preflight:    darwinRuntimeGate,
	showBootError: func(title, msg string) {
		desktopBootBox(title, msg)
	},
	// The page's caption handshake is the Windows frameless contract, and the page sets no
	// --wails-draggable marker: AppKit's title bar stays and these requests are absorbed.
	setFrameless: func(*application.WebviewWindow) func(bool) {
		return func(bool) {}
	},
	// A status item opens its menu on a press, so the refresh rides that press - on either
	// button, because Wails only draws the native menu untracked when no handler is set.
	trayPress: func(tray *application.SystemTray, refresh, _ func()) {
		tray.OnClick(func() {
			refresh()
			tray.OpenMenu()
		})
		tray.OnRightClick(func() {
			refresh()
			tray.OpenMenu()
		})
	},
	// No job object on macOS: the app's shutdown path signals the agent's process group.
	tieOwner: func(app *application.App, owner instanceOwner) {
		app.OnShutdown(owner.release)
	},
}

// darwinRuntimeGate is the shared launch's runtime gate on a platform whose runtime is
// part of the OS: nothing to probe, so nothing to refuse.
func darwinRuntimeGate(agent.LoggerProvider, *desktopBootErrors) error { return nil }

// desktopWindowOptions is the mac window: the OS title bar stays, so the window is moved,
// resized and zoomed by AppKit, and the page's caption cells still name their actions to
// the shell (desktopWindowEvents).
func desktopWindowOptions(origin string) application.WebviewWindowOptions {
	options := desktopBaseWindowOptions(origin)
	// Frameless hands the whole rect to the page and takes AppKit's title bar with it.
	options.Frameless = false
	// The window is a document surface: the app never claims an appearance of its own, so
	// the system's light/dark setting reaches the SPA.
	options.Mac = application.MacWindow{Appearance: application.DefaultAppearance}
	return options
}

// spawnDetachedServe starts `omega serve` from this binary in its own session: no
// terminal, its own process group, and a group the app can signal at once.
func spawnDetachedServe(configPath string) (instanceProcess, instanceOwner, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	args := []string{"serve"}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd.Process, &darwinOwner{proc: cmd.Process}, nil
}

// desktopBootBox is the surface the fallback dialog draws on. A test seam: a native
// alert would block a headless test.
var desktopBootBox = func(_ string, msg string) { showBootError(msg) }

// showBootError names a pre-Run boot failure in a native alert. The Wails dialog manager
// refuses to draw before app.Run, and a boot failure is exactly that state, so the box is
// osascript's.
func showBootError(msg string) {
	script := `display alert "omega" message ` + appleScriptString(oneLine(msg)) + " as critical"
	_ = exec.Command("osascript", "-e", script).Run()
}

// oneLine keeps an alert's text on one line: the AppleScript literal is then the simplest
// thing that cannot be read as code.
func oneLine(msg string) string {
	return strings.Join(strings.Fields(msg), " ")
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// shellQuote quotes s as one POSIX shell word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// spawnSetupConsole runs the reused setup wizard in Terminal, the console this platform
// has: the wizard needs a tty, and a windowed app has none. The parent exits; the next
// launch finds config.yaml and opens the window.
func spawnSetupConsole() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	script := `tell application "Terminal" to do script ` + appleScriptString(shellQuote(exe)+" setup")
	if err := exec.Command("osascript", "-e", script).Run(); err != nil {
		// The automation prompt may be refused; the alert still names the way out.
		showBootError("omega needs setup: run `omega setup` in Terminal, then open omega again.")
	}
	return nil
}
