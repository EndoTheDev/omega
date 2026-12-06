//go:build !windows && !darwin && !(linux && desktop)

package main

import "fmt"

// The window is a desktop build on Windows and macOS, and on linux only from source
// (`-tags "desktop,gtk3"`): the GTK backend needs cgo and the system's GTK/WebKit headers,
// and a WebKitGTK link is a loader dependency a headless server cannot satisfy - so the
// one linux release binary, the core asset and every cross build, carries no window.
// desktop_other.go is the no-window answer every other build compiles.

// The fallback dialog's words where no window runtime is linked at all.
const (
	desktopRuntimeName = "the window runtime"
	desktopRuntimeHelp = "This build carries no desktop shell. The Windows and macOS releases ship the app; on linux run `omega serve` and open the address in a browser, or build the window with -tags \"desktop,gtk3\"."
)

// autostartIdentifier / autostartItemLabel: the autostart row is a desktop affordance, so
// the no-window build names it without ever writing a registration.
const (
	autostartIdentifier = "omega"
	autostartItemLabel  = "Start at login"
)

func desktopWindowSupported() error {
	return fmt.Errorf("desktop is not in this build: on linux the window is built from source with -tags \"desktop,gtk3\"")
}

func desktopLaunch(Config, string) error { return desktopWindowSupported() }

// bareLaunchWantsDesktop: bare-launch routing is a desktop-shell affordance.
func bareLaunchWantsDesktop() bool { return false }

func spawnDetachedServe(string) (instanceProcess, instanceOwner, error) {
	return nil, nil, fmt.Errorf("the detached agent spawn is a desktop-shell feature")
}

func showBootError(string) {}

func spawnSetupConsole() error {
	return fmt.Errorf("the setup console spawn is a desktop-shell feature")
}
