//go:build darwin

package main

// The macOS half's own receipts: the window the shell opens, the login item's identity,
// the AppleScript quoting every osascript call rides on, and the embedded tray glyph.

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/EndoTheDev/omega/harness/observability"
)

// TestDesktopWindowOptionsKeepsTheNativeTitleBar pins the mac window: AppKit's title bar
// stays (the page sets no --wails-draggable marker, so a frameless window could not be
// moved), the floors match the Windows lane, and the URL is the instance's origin.
func TestDesktopWindowOptionsKeepsTheNativeTitleBar(t *testing.T) {
	const origin = "http://127.0.0.1:18123"
	opts := desktopWindowOptions(origin)

	if opts.Frameless {
		t.Error("Frameless is on: the window would have no drag surface the page can reach")
	}
	if opts.Mac.TitleBar.Hide {
		t.Error("the mac title bar is hidden: the window would have no traffic lights and no drag band")
	}
	if opts.MinWidth != 420 {
		t.Errorf("MinWidth = %d, want 420: the band's fold range (620 then 470) sits inside the designed layout", opts.MinWidth)
	}
	if opts.MinHeight != 480 {
		t.Errorf("MinHeight = %d, want 480: header, one message row, composer and statusbar need that height", opts.MinHeight)
	}
	if opts.Title != "omega" {
		t.Errorf("Title = %q, want omega", opts.Title)
	}
	if opts.URL != origin {
		t.Errorf("URL = %q, want %q", opts.URL, origin)
	}
	if opts.DisableResize {
		t.Error("DisableResize is on: the window loses its edge resize")
	}
}

// TestDarwinAutostartNamesTheBundle: the login item is the bundle id, so SMAppService and
// the LaunchAgent fallback agree with the .app the packer writes.
func TestDarwinAutostartNamesTheBundle(t *testing.T) {
	if autostartIdentifier != "dev.omega.desktop" {
		t.Fatalf("autostartIdentifier = %q, want the bundle id dev.omega.desktop", autostartIdentifier)
	}
	if autostartItemLabel != "Start at login" {
		t.Fatalf("autostartItemLabel = %q, want the mac wording", autostartItemLabel)
	}
	if autostartDesktopArg != "desktop" {
		t.Fatalf("autostartDesktopArg = %q, want desktop: the login item must open the window", autostartDesktopArg)
	}
}

// TestDarwinGateNeverRefuses: WebKit is part of macOS, so the runtime gate must not stop a
// launch - unlike Windows' WebView2 probe.
func TestDarwinGateNeverRefuses(t *testing.T) {
	boot := newDesktopBootErrors(observability.NopLogger{}, "", func(title, msg string) {
		t.Errorf("a mac boot showed the box: %s: %s", title, msg)
	})
	if err := darwinDesktopPlatform.preflight(observability.NopLogger{}, boot); err != nil {
		t.Fatalf("the darwin gate refused a launch: %v", err)
	}
}

// TestAppleScriptQuoting pins the one interpolation every osascript call makes: quotes and
// backslashes escape, and nothing else moves.
func TestAppleScriptQuoting(t *testing.T) {
	cases := []struct{ raw, want string }{
		{`/Applications/omega.app`, `"/Applications/omega.app"`},
		{`say "hi"`, `"say \"hi\""`},
		{`C:\Users`, `"C:\\Users"`},
		{"", `""`},
	}
	for _, tc := range cases {
		if got := appleScriptString(tc.raw); got != tc.want {
			t.Errorf("appleScriptString(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	// a path with a space and a quote survives the shell as one word
	if got, want := shellQuote(`/Users/a b/it's omega`), `'/Users/a b/it'\''s omega'`; got != want {
		t.Errorf("shellQuote = %q, want %q", got, want)
	}

	// an alert message is one line: newlines never reach the AppleScript literal
	if got := oneLine("line one\n\nline two\ttabbed"); got != "line one line two tabbed" {
		t.Errorf("oneLine = %q, want the words joined", got)
	}
}

// TestDesktopTrayIconIsATemplatePNG decodes the embedded glyph: a square 44px image whose
// corners are transparent and whose ink is black, which is what SetTemplateIcon needs.
func TestDesktopTrayIconIsATemplatePNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(desktopTrayIcon))
	if err != nil {
		t.Fatalf("the embedded tray glyph is not a PNG: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != 44 || bounds.Dy() != 44 {
		t.Fatalf("tray glyph is %dx%d, want 44x44", bounds.Dx(), bounds.Dy())
	}
	for _, corner := range [][2]int{{0, 0}, {43, 0}, {0, 43}, {43, 43}} {
		if _, _, _, a := img.At(corner[0], corner[1]).RGBA(); a != 0 {
			t.Fatalf("corner %v carries alpha %d, want a transparent template", corner, a)
		}
	}
	opaque := 0
	for y := 0; y < 44; y++ {
		for x := 0; x < 44; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if r>>8 != 0 || g>>8 != 0 || b>>8 != 0 {
				t.Fatalf("pixel (%d,%d) carries colour: %d,%d,%d", x, y, r>>8, g>>8, b>>8)
			}
			if a == 0xffff {
				opaque++
			}
		}
	}
	if opaque == 0 {
		t.Fatal("no opaque pixel: the glyph never landed in the image")
	}
}

// TestDarwinOwnerSignalsTheGroup: the owner's release reaches the child's process group
// (a process that has already exited answers ESRCH, which is not a failure).
func TestDarwinOwnerSignalsTheGroup(t *testing.T) {
	owner := &darwinOwner{}
	owner.release() // nil process: a no-op, never a panic

	proc, err := os.StartProcess("/usr/bin/true", []string{"/usr/bin/true"}, &os.ProcAttr{})
	if err != nil {
		t.Skipf("cannot start a child to release: %v", err)
	}
	_, _ = proc.Wait()
	owner = &darwinOwner{proc: proc}
	owner.release()
	if owner.proc != nil {
		t.Fatal("release left the handle armed")
	}
}
