package main

// The autostart row: one checkable tray row over the Wails autostart surface
// (application.AutostartManager). Nothing here caches - every menu open re-reads the
// registration, and a failed write shows a dialog. The identifier and the row's words
// are the platform's (desktop_windows.go / desktop_darwin.go / desktop_linux.go /
// desktop_other.go).

const (
	// autostartDesktopArg is load-bearing: the registration must launch the desktop,
	// never the bare CLI agent loop.
	autostartDesktopArg = "desktop"
)

// autostartBackend is the Wails autostart surface behind an interface. Tests drive a
// fake: a real enable writes the runner's HKCU.
type autostartBackend interface {
	Status() (bool, error)
	Enable(args []string) error
	Disable() error
}

// autostartControl is the row's behavior: read on open, flip on click.
type autostartControl struct {
	backend autostartBackend
	report  func(error)
}

func newAutostartControl(backend autostartBackend, report func(error)) *autostartControl {
	if report == nil {
		report = func(error) {}
	}
	return &autostartControl{backend: backend, report: report}
}

// launchArgs is what the registration launches.
func (c *autostartControl) launchArgs() []string { return []string{autostartDesktopArg} }

// checked is the row's state for the menu being opened. A status failure is reported
// and reads as off, so a broken registration never renders as on.
func (c *autostartControl) checked() bool {
	on, err := c.backend.Status()
	if err != nil {
		c.report(err)
	}
	return on
}

// flip inverts the live registration. A status failure is reported and writes nothing -
// the direction is unknown; a clean write is re-read by apply, and the row's own Checked
// read is what shows the state.
func (c *autostartControl) flip() {
	on, err := c.backend.Status()
	if err != nil {
		c.report(err)
		return
	}
	c.apply(!on)
}

// apply sets the registration, then re-reads: a failed write is reported, and the row
// follows status rather than the click's intent.
func (c *autostartControl) apply(want bool) bool {
	var err error
	if want {
		err = c.backend.Enable(c.launchArgs())
	} else {
		err = c.backend.Disable()
	}
	if err != nil {
		c.report(err)
	}
	return c.checked()
}
