//go:build !windows && !(linux && desktop)

package main

import "fmt"

// The window is a desktop build: Windows links it, and on linux it is the desktop asset
// (`-tags "desktop,gtk3"`), because the GTK backend needs cgo and the system's GTK/WebKit
// headers - so the plain linux build, the core asset and every cross build, carries no
// window. desktop_other.go is the no-window answer every other build compiles.

// The fallback dialog's words where no window runtime is linked at all.
const (
	desktopRuntimeName = "the window runtime"
	desktopRuntimeHelp = "This build carries no desktop shell. Install the desktop asset for your platform, or run `omega serve` and open the address in a browser."
)

func desktopWindowSupported() error {
	return fmt.Errorf("desktop is not in this build: on linux the desktop asset is built with -tags \"desktop,gtk3\" (mac follows in 0.19.x)")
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
