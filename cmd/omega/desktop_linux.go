//go:build linux && desktop

package main

// The Linux desktop build: the same Wails v3 window over the home's agent, drawn by
// WebKitGTK through the GTK3 backend (`-tags "desktop,gtk3"`). The GTK3 backend is the
// one with the drag and resize bridge, and the page's frameless header drives both
// through wails:drag / wails:resize:<edge>. The shell itself is desktop_shell.go.

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/EndoTheDev/omega/agent"
)

// desktopTrayIcon is the tray glyph, the same mark the Windows shell draws. The tray
// backends decode PNG; assets/omega.png is rendered by `desktopicon -png`.
//
//go:embed assets/omega.png
var desktopTrayIcon []byte

// autostartIdentifier is the registration name: stable, so a repeated enable rewrites the
// one entry instead of stacking a second.
const autostartIdentifier = "omega"

// autostartItemLabel is the tray row's words on linux.
const autostartItemLabel = "Start at login"

// desktopRuntimeName / desktopRuntimeHelp are the fallback dialog's words for this
// platform's window runtime.
const (
	desktopRuntimeName = "WebKitGTK"
	desktopRuntimeHelp = "The WebKitGTK runtime is missing or failed to start. " +
		"Install libwebkit2gtk-4.1 (Debian/Ubuntu: `sudo apt install libwebkit2gtk-4.1-0`, " +
		"Arch: `sudo pacman -S webkit2gtk-4.1`) and start omega again."
)

// desktopWindowSupported refuses a launch with no display server: GTK would fail with a
// message about a missing display after the agent had already been spawned. The headless
// health probe never asks - it needs no window.
func desktopWindowSupported() error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("desktop: no display - set DISPLAY or WAYLAND_DISPLAY, or run `omega serve` and open the address in a browser")
	}
	return nil
}

// bareLaunchWantsDesktop reports a launcher start: no terminal behind stdin. A terminal
// launch keeps the CLI loop. A service or cron start also reads as a launcher, so give
// automation an argument (`omega serve`, `omega run`).
func bareLaunchWantsDesktop() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice == 0
}

// desktopLaunch connects the one window to the home's agent, starting a detached
// instance when none answers.
func desktopLaunch(cfg Config, configPath string) error {
	return desktopShellLaunch(cfg, configPath, linuxDesktopPlatform)
}

// linuxDesktopPlatform is the Linux half of the launch. WebKitGTK is linked at build
// time, so a missing runtime is a loader failure at exec rather than a probe: the gate
// here is the display check in desktopWindowSupported.
var linuxDesktopPlatform = desktopPlatform{
	navigation: events.Linux.WindowLoadFinished,
	trayIcon:   desktopTrayIcon,
	preflight:  linuxRuntimeGate,
	showBootError: func(title, msg string) {
		linuxBootError(title, msg)
	},
}

// linuxRuntimeGate is the shared launch's runtime gate on a platform whose runtime is a
// link-time dependency. The dialog's own text covers the missing-runtime case.
func linuxRuntimeGate(agent.LoggerProvider, *desktopBootErrors) error { return nil }

// desktopWindowOptions is the window this platform opens: omega's own header IS the
// title bar, so the frame is off. The GTK window is undecorated, movable and resizable
// through the page's own bands (WebKitGTK has no app-region CSS).
func desktopWindowOptions(origin string) application.WebviewWindowOptions {
	return desktopBaseWindowOptions(origin)
}

// desktopBootBox is the pre-Run failure surface: a desktop dialog helper when the session
// has one, stderr otherwise. A window cannot draw before app.Run, so the Wails dialog
// manager is not an option here.
var desktopBootBox = func(title, msg string) { linuxBootError(title, msg) }

// linuxBootError shows the pre-Run failure where a desktop user will see it.
func linuxBootError(title, msg string) {
	for _, helper := range []string{"zenity", "kdialog"} {
		path, err := exec.LookPath(helper)
		if err != nil {
			continue
		}
		args := []string{"--error", "--title", title, "--text", msg}
		if helper == "kdialog" {
			args = []string{"--title", title, "--error", msg}
		}
		if err := exec.Command(path, args...).Run(); err == nil {
			return
		}
	}
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
}

// spawnDetachedServe starts `omega serve` from this binary in its own session and hands
// back the group handle that owns it.
func spawnDetachedServe(configPath string) (instanceProcess, instanceOwner, error) {
	proc, err := startDetachedServe(configPath)
	if err != nil {
		return nil, nil, err
	}
	return proc, processGroup{Pid: proc.Pid}, nil
}

// processGroup is the desktop's ownership handle: the agent leads its own session, so one
// signal to the group takes the server and anything it started down with the desktop.
type processGroup struct{ Pid int }

func (g processGroup) release() { _ = syscall.Kill(-g.Pid, syscall.SIGTERM) }

// setupTerminals are the emulators a first-run launch tries, in order; each takes
// `-e <command>`.
var setupTerminals = []string{
	"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal",
	"alacritty", "kitty", "foot", "xterm",
}

// startDetachedServe starts `omega serve` from this binary with no terminal and a
// parent-death tie. The updater's restart uses it too: that child must outlive the process
// that spawned it, so the tie is the session, not this launch.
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
	// Pdeathsig fires when the spawning THREAD exits, not the process, so the thread that
	// forks has to outlive the server: the launch takes this on the main goroutine, which
	// stays for the app loop. The desktop also signals the group on its way out.
	runtime.LockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}

// spawnSetupConsole runs the reused setup wizard in a terminal, so a first-run desktop
// launch is not a dead end. The parent exits immediately; the next launch finds
// config.yaml and opens the window.
func spawnSetupConsole() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	candidates := setupTerminals
	if term := strings.TrimSpace(os.Getenv("TERMINAL")); term != "" {
		candidates = append([]string{term}, candidates...)
	}
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if err := exec.Command(path, "-e", exe, "setup").Start(); err == nil {
			return nil
		}
	}
	return errors.New("no terminal emulator found - run `omega setup` in a terminal, then start omega again")
}
