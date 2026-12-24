//go:build windows || darwin || (linux && desktop)

package main

// The shell's own surfaces, asserted without a window: the raw message door's grammar,
// the app-local list and its refusals, the home origin, the four window rows, the chrome
// bound and the caption presses. Every platform's desktop build runs these.

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/EndoTheDev/omega/core"
)

// hostProbe records what the desktop host asked the window to do. The seams are set by
// newTestDesktopHost, so every assertion below is a value, not a Wails call.
type hostProbe struct {
	events []hostEvent
	frames []bool
	navs   []string
}

type hostEvent struct {
	name    string
	payload any
}

func newTestDesktopHost(origin string, store desktopInstanceStore) (*desktopHost, *hostProbe) {
	probe := &hostProbe{}
	host := newDesktopHost(origin, store)
	host.emit = func(name string, payload any) {
		probe.events = append(probe.events, hostEvent{name: name, payload: payload})
	}
	host.setFrameless = func(frameless bool) { probe.frames = append(probe.frames, frameless) }
	host.navigate = func(url string) { probe.navs = append(probe.navs, url) }
	return host, probe
}

// TestDecodeDesktopRequest pins the raw message grammar: three members, the chrome
// greeting, and a refusal for everything else.
func TestDecodeDesktopRequest(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "get", raw: `{"omega":"instances:get"}`, want: desktopMessageGetInstances},
		{name: "save", raw: `{"omega":"instances:save","instances":[{"name":"pi","url":"http://192.0.2.10:8098"}]}`, want: desktopMessageSaveInstances},
		{name: "save empty", raw: `{"omega":"instances:save","instances":[]}`, want: desktopMessageSaveInstances},
		{name: "switch", raw: `{"omega":"instances:switch","url":"http://127.0.0.1:18101"}`, want: desktopMessageSwitchInstance},
		{name: "chrome ready", raw: `{"omega":"chrome:ready"}`, want: desktopMessageChromeReady},
		{name: "window get", raw: `{"omega":"window:get"}`, want: desktopMessageGetWindow},
		{name: "window set", raw: `{"omega":"window:set","key":"close_to_tray","value":false}`, want: desktopMessageSetWindow},
		{name: "window set without a key", raw: `{"omega":"window:set","value":true}`, wantErr: "carries no key"},
		{name: "window set without a value", raw: `{"omega":"window:set","key":"close_to_tray"}`, wantErr: "carries no value"},
		{name: "unknown member", raw: `{"omega":"instances:delete"}`, wantErr: "unknown desktop message"},
		{name: "malformed json", raw: `{"omega":`, wantErr: "not a desktop message"},
		{name: "not an object", raw: `"instances:get"`, wantErr: "not a desktop message"},
		{name: "no omega member", raw: `{"instances":[]}`, wantErr: "no omega member"},
		{name: "switch without a url", raw: `{"omega":"instances:switch"}`, wantErr: "carries no url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeDesktopRequest(tc.raw)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("decodeDesktopRequest(%s) error = %v, want it to name %q", tc.raw, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeDesktopRequest(%s): %v", tc.raw, err)
			}
			if got.kind != tc.want {
				t.Fatalf("kind = %q, want %q", got.kind, tc.want)
			}
		})
	}

	saved, err := decodeDesktopRequest(`{"omega":"instances:save","instances":[{"name":"pi","url":"http://192.0.2.10:8098"}]}`)
	if err != nil || len(saved.instances) != 1 || saved.instances[0].Name != "pi" {
		t.Fatalf("the save body did not carry its rows: %+v, %v", saved, err)
	}

	set, err := decodeDesktopRequest(`{"omega":"window:set","key":"close_to_tray","value":false}`)
	if err != nil || set.key != "close_to_tray" || set.value {
		t.Fatalf("the window body did not carry its row and state: %+v, %v", set, err)
	}
}

// TestDesktopHostServesTheAppLocalList is the whole round trip without a window: the page
// asks, the host answers with the app's rows; a save is validated and written; a refusal
// answers with the host's words and the list unchanged.
func TestDesktopHostServesTheAppLocalList(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	store := &fakeInstanceStore{list: []core.SavedInstance{{Name: "main", URL: origin}}}
	host, probe := newTestDesktopHost(origin, store)
	page := &application.OriginInfo{Origin: origin + "/", TopOrigin: origin + "/"}

	if err := host.Handle(page, `{"omega":"instances:get"}`); err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(probe.events) != 1 || probe.events[0].name != desktopInstancesEvent {
		t.Fatalf("events = %+v, want one %q", probe.events, desktopInstancesEvent)
	}
	first, ok := probe.events[0].payload.(desktopInstancesReply)
	if !ok {
		t.Fatalf("payload type = %T, want desktopInstancesReply", probe.events[0].payload)
	}
	if first.Error != "" || len(first.Instances) != 1 || first.Instances[0].Name != "main" {
		t.Fatalf("get answered %+v, want the app's one row and no error", first)
	}

	// a save lands through the one writer, normalized on the way in
	if err := host.Handle(page, `{"omega":"instances:save","instances":[{"name":" pi ","url":"HTTP://192.0.2.10:8098/"}]}`); err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(store.saved) != 1 || store.saved[0] != (core.SavedInstance{Name: "pi", URL: "http://192.0.2.10:8098"}) {
		t.Fatalf("saved = %+v, want the normalized row", store.saved)
	}
	if last := probe.events[len(probe.events)-1].payload.(desktopInstancesReply); last.Error != "" {
		t.Fatalf("a clean save refused: %q", last.Error)
	}

	// a refused save answers the validator's words and leaves the list alone
	before := store.saved
	if err := host.Handle(page, `{"omega":"instances:save","instances":[{"name":"","url":"http://192.0.2.10:8099"}]}`); err != nil {
		t.Fatalf("a refused save is the page's answer, not a dropped message: %v", err)
	}
	refusal := probe.events[len(probe.events)-1].payload.(desktopInstancesReply)
	if !strings.Contains(refusal.Error, "name is required") {
		t.Fatalf("refusal = %q, want the validator's words", refusal.Error)
	}
	if len(refusal.Instances) != 1 || refusal.Instances[0] != before[0] {
		t.Fatalf("a refused save answered %+v, want the unchanged list", refusal.Instances)
	}
	if len(store.saved) != len(before) {
		t.Fatal("a refused save still reached the writer")
	}

	// the writer's own refusal is carried the same way
	store.saveErr = errors.New("config.yaml is read-only")
	if err := host.Handle(page, `{"omega":"instances:save","instances":[]}`); err != nil {
		t.Fatalf("writer refusal: %v", err)
	}
	if got := probe.events[len(probe.events)-1].payload.(desktopInstancesReply); !strings.Contains(got.Error, "read-only") {
		t.Fatalf("writer refusal answered %q, want the writer's words", got.Error)
	}
}

// TestDesktopHostRefusesEveryOtherPage is the door's trust gate: the window's own top
// document may ask; a foreign page and a child frame may not. Both halves of the record
// are covered - WebView2's top origin, and WKWebView's main-frame bit with no top origin.
func TestDesktopHostRefusesEveryOtherPage(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	const foreign = "http://192.0.2.10:8098"
	host, probe := newTestDesktopHost(origin, &fakeInstanceStore{})
	host.setFrameless = func(bool) { t.Error("a foreign frame changed the frame state") }

	cases := []struct {
		name string
		info *application.OriginInfo
	}{
		{"nil record", nil},
		{"foreign page", &application.OriginInfo{Origin: foreign + "/", TopOrigin: foreign + "/"}},
		{"child frame on a foreign page", &application.OriginInfo{Origin: foreign + "/frame", TopOrigin: foreign + "/"}},
		{"child frame on this page", &application.OriginInfo{Origin: foreign + "/frame", TopOrigin: origin + "/"}},
		{"no top origin", &application.OriginInfo{Origin: origin + "/"}},
		{"a sub-frame of this page", &application.OriginInfo{Origin: origin + "/frame"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := host.Handle(tc.info, `{"omega":"instances:get"}`); err == nil {
				t.Fatal("a message outside the window's own top document was accepted")
			}
		})
	}
	if len(probe.events) != 0 {
		t.Fatalf("refused messages emitted %+v", probe.events)
	}

	// the window's own main frame is honoured in both report shapes
	for _, info := range []*application.OriginInfo{
		{Origin: origin + "/", TopOrigin: origin + "/"},
		{Origin: origin + "/", TopOrigin: origin + "/", IsMainFrame: true},
		{Origin: origin + "/", IsMainFrame: true},
	} {
		if err := host.Handle(info, `{"omega":"instances:get"}`); err != nil {
			t.Fatalf("the window's own main frame %+v was refused: %v", info, err)
		}
	}
	if len(probe.events) != 3 {
		t.Fatalf("the accepted messages answered %+v, want three events", probe.events)
	}
}

// TestDesktopHostSwitchResolvesTheShellsRows: a page switch names a ROW, never a
// destination. The host resolves the key against its own set - an exact saved row, then
// an origin match, then home - and the window moves to the member's own spelling. A miss
// navigates nothing and answers the refusal on the event.
func TestDesktopHostSwitchResolvesTheShellsRows(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	const saved = "http://192.0.2.10:8098"
	const prefixed = "http://192.0.2.10:8100/omega"
	store := &fakeInstanceStore{list: []core.SavedInstance{
		{Name: "pi", URL: saved},
		{Name: "work", URL: prefixed},
	}}
	host, probe := newTestDesktopHost(origin, store)
	page := func(at string) *application.OriginInfo {
		return &application.OriginInfo{Origin: at + "/", TopOrigin: at + "/"}
	}
	last := func() desktopInstancesReply {
		if len(probe.events) == 0 {
			t.Fatal("the host answered nothing")
		}
		return probe.events[len(probe.events)-1].payload.(desktopInstancesReply)
	}

	// an exact saved row: the key's spelling is normalized, the window gets the row's own
	if err := host.Handle(page(origin), `{"omega":"instances:switch","url":"HTTP://192.0.2.10:8098/"}`); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if len(probe.navs) != 1 || probe.navs[0] != saved {
		t.Fatalf("navigations = %q, want the saved row %q", probe.navs, saved)
	}
	if got := host.ActiveOrigin(); got != saved {
		t.Fatalf("active origin = %q, want %q", got, saved)
	}

	// an origin-key match resolves a prefixed row, and the window gets the stored path
	if err := host.Handle(page(saved), `{"omega":"instances:switch","url":"http://192.0.2.10:8100"}`); err != nil {
		t.Fatalf("origin-key switch: %v", err)
	}
	if len(probe.navs) != 2 || probe.navs[1] != prefixed {
		t.Fatalf("navigations = %q, want the stored row %q", probe.navs, prefixed)
	}

	// home is a member: the page names it with the address the answer carried
	if err := host.Handle(page(prefixed), `{"omega":"instances:switch","url":"`+origin+`"}`); err != nil {
		t.Fatalf("switch home: %v", err)
	}
	if len(probe.navs) != 3 || probe.navs[2] != origin {
		t.Fatalf("navigations = %q, want home %q", probe.navs, origin)
	}
	if got := host.HomeOrigin(); got != origin {
		t.Fatalf("a switch rewrote home to %q", got)
	}

	// a stranger address is a miss: the refusal answers, the window does not move
	before := len(probe.navs)
	if err := host.Handle(page(origin), `{"omega":"instances:switch","url":"http://198.51.100.7:1234"}`); err != nil {
		t.Fatalf("a miss is the page's answer, not a dropped message: %v", err)
	}
	if len(probe.navs) != before {
		t.Fatalf("a refused switch navigated the window: %q", probe.navs)
	}
	if got := host.ActiveOrigin(); got != origin {
		t.Fatalf("a refused switch moved the active origin to %q", got)
	}
	refusal := last()
	if !strings.Contains(refusal.Error, "not one of this desktop's connections") {
		t.Fatalf("a miss answered %q, want the refusal", refusal.Error)
	}
	if len(refusal.Instances) != len(store.list) {
		t.Fatalf("a refused switch answered %d rows, want the unchanged list of %d", len(refusal.Instances), len(store.list))
	}

	// a non-http key never reaches the list
	if err := host.Handle(page(origin), `{"omega":"instances:switch","url":"javascript:alert(1)"}`); err != nil {
		t.Fatalf("a bad scheme is the page's answer, not a dropped message: %v", err)
	}
	if len(probe.navs) != before {
		t.Fatal("a refused scheme still navigated the window")
	}
	if got := last(); !strings.Contains(got.Error, "http") {
		t.Fatalf("a refused scheme answered %q, want the validator's words", got.Error)
	}

	// a page the window has left is refused, as before: the door's origin gate stands
	if err := host.Handle(page(prefixed), `{"omega":"instances:switch","url":"`+saved+`"}`); err == nil {
		t.Fatal("the origin the window left could still ask")
	}
	if len(probe.navs) != before {
		t.Fatal("a refused page still navigated the window")
	}

	// an unreadable list costs the list's members, never home
	store.readErr = errors.New("config.yaml is unreadable")
	if err := host.Handle(page(origin), `{"omega":"instances:switch","url":"`+origin+`"}`); err != nil {
		t.Fatalf("switch home with an unreadable list: %v", err)
	}
	if len(probe.navs) != before+1 || probe.navs[before] != origin {
		t.Fatalf("navigations = %q, want home still resolvable", probe.navs)
	}
}

// TestDesktopHostHomeIsShellState: home is the launch origin - answered with every list,
// outside the message door, and untouched by a switch. A page that names a home of its own
// either gets its body refused or has the field dropped; the answer keeps the launch
// origin either way.
func TestDesktopHostHomeIsShellState(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	const other = "http://192.0.2.10:8098"
	store := &fakeInstanceStore{list: []core.SavedInstance{{Name: "pi", URL: other}}}
	host, probe := newTestDesktopHost(origin, store)
	page := func(at string) *application.OriginInfo {
		return &application.OriginInfo{Origin: at + "/", TopOrigin: at + "/"}
	}
	last := func() desktopInstancesReply {
		if len(probe.events) == 0 {
			t.Fatal("the host answered nothing")
		}
		return probe.events[len(probe.events)-1].payload.(desktopInstancesReply)
	}

	if got := host.HomeOrigin(); got != origin {
		t.Fatalf("HomeOrigin = %q, want the launch origin", got)
	}
	if err := host.Handle(page(origin), `{"omega":"instances:get"}`); err != nil {
		t.Fatalf("get: %v", err)
	}
	if got := last().Home; got != origin {
		t.Fatalf("the answer carries home %q, want the launch origin", got)
	}

	// a page-named home is not a body the door knows
	if err := host.Handle(page(origin), `{"omega":"instances:home","home":"http://198.51.100.7:1234"}`); err == nil {
		t.Fatal("a page message naming home was accepted")
	}
	// and the same field smuggled onto a known body is dropped, not read
	if err := host.Handle(page(origin), `{"omega":"instances:get","home":"http://198.51.100.7:1234"}`); err != nil {
		t.Fatalf("get with an extra member: %v", err)
	}
	if got := last().Home; got != origin {
		t.Fatalf("a page-supplied home reached the answer: %q", got)
	}

	// a switch shows a member of the shell's own set and moves the active origin only
	if err := host.Handle(page(origin), `{"omega":"instances:switch","url":"http://192.0.2.10:8098"}`); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if got := host.HomeOrigin(); got != origin {
		t.Fatalf("a switch rewrote home to %q", got)
	}
	if got := host.ActiveOrigin(); got != other {
		t.Fatalf("active origin = %q, want the switch target", got)
	}

	// the remote page's own answer still carries the desktop's home
	if err := host.Handle(page(other), `{"omega":"instances:get"}`); err != nil {
		t.Fatalf("the page the window shows was refused: %v", err)
	}
	if got := last().Home; got != origin {
		t.Fatalf("the answer on another origin carries home %q, want the launch origin", got)
	}

	// a save answers the same home: home is never a row a write can move
	if err := host.Handle(page(other), `{"omega":"instances:save","instances":[{"name":"pi","url":"http://192.0.2.10:8098"}]}`); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := last().Home; got != origin {
		t.Fatalf("a save's answer carries home %q, want the launch origin", got)
	}
}

// TestDesktopFrameOf is the frame policy table: the page's own announcement wins, and the
// app's own origin never un-frames.
func TestDesktopFrameOf(t *testing.T) {
	const app = "http://127.0.0.1:18101"
	const foreign = "http://192.0.2.10:8098"
	cases := []struct {
		name        string
		chromeReady bool
		active      string
		want        desktopFrameDecision
	}{
		{"app origin, armed", true, app, desktopFrameKeep},
		{"app origin, silent", false, app, desktopFrameKeep},
		{"app origin with a path, silent", false, app + "/index.html", desktopFrameKeep},
		{"foreign origin, armed", true, foreign, desktopFrameKeep},
		{"foreign origin, silent", false, foreign, desktopFrameRestore},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := desktopFrameOf(tc.chromeReady, tc.active, app); got != tc.want {
				t.Fatalf("desktopFrameOf(%v, %q) = %v, want %v", tc.chromeReady, tc.active, got, tc.want)
			}
		})
	}
}

// TestDesktopChromeBound: a page that announces its chrome keeps the frameless frame, a
// silent page on another origin gets the OS caption, and a late announcement puts omega's
// own bar back.
func TestDesktopChromeBound(t *testing.T) {
	const app = "http://127.0.0.1:18101"
	const foreign = "http://192.0.2.10:8098"

	if desktopChromeReadyBoundWindow != 5*time.Second {
		t.Fatalf("the chrome bound is %s, want the 5s window", desktopChromeReadyBoundWindow)
	}

	// a fake clock: the bound records what it was armed with and never runs on its own
	var armed time.Duration
	var fired []func()
	old := desktopChromeBoundWindow
	t.Cleanup(func() { desktopChromeBoundWindow = old })
	desktopChromeBoundWindow = func(d time.Duration, fn func()) *time.Timer {
		armed = d
		fired = append(fired, fn)
		return time.NewTimer(time.Hour)
	}

	host, probe := newTestDesktopHost(app, &fakeInstanceStore{})
	host.beginNavigation()
	if armed != 5*time.Second || len(fired) != 1 {
		t.Fatalf("beginNavigation armed %s / %d bounds, want one 5s bound", armed, len(fired))
	}
	if err := host.Handle(&application.OriginInfo{Origin: app + "/", TopOrigin: app + "/"}, `{"omega":"chrome:ready"}`); err != nil {
		t.Fatalf("chrome:ready: %v", err)
	}
	if len(probe.frames) != 1 || probe.frames[0] != true {
		t.Fatalf("the announcement asked for frames %v, want one frameless request", probe.frames)
	}
	fired[0]()
	if len(probe.frames) != 1 {
		t.Fatalf("an announced page was un-framed anyway: %v", probe.frames)
	}

	// the app's own origin never un-frames, announced or not
	host, probe = newTestDesktopHost(app, &fakeInstanceStore{})
	host.beginNavigation()
	fired[1]()
	if len(probe.frames) != 0 {
		t.Fatalf("a silent cold start un-framed the app's own page: %v", probe.frames)
	}

	// a silent foreign page gets the OS caption
	host, probe = newTestDesktopHost(app, &fakeInstanceStore{})
	host.SwitchTo(foreign)
	host.beginNavigation()
	fired[2]()
	if len(probe.frames) != 1 || probe.frames[0] != false {
		t.Fatalf("a silent foreign page asked for frames %v, want the caption back", probe.frames)
	}

	// a late announcement after the caption returned puts omega's bar back
	if err := host.Handle(&application.OriginInfo{Origin: foreign + "/", TopOrigin: foreign + "/"}, `{"omega":"chrome:ready"}`); err != nil {
		t.Fatalf("late chrome:ready: %v", err)
	}
	if len(probe.frames) != 2 || probe.frames[1] != true {
		t.Fatalf("the late announcement asked for frames %v, want frameless again", probe.frames)
	}
}

// fakeWindowStore is the app's own window options behind the door: three booleans and the
// writes that landed.
type fakeWindowStore struct {
	options DesktopConfig
	saved   map[string]bool
	err     error
}

func (f *fakeWindowStore) WindowOptions() (DesktopConfig, error) {
	if f.err != nil {
		return DesktopConfig{}, f.err
	}
	return f.options, nil
}

func (f *fakeWindowStore) SaveWindowOption(key string, on bool) error {
	if f.err != nil {
		return f.err
	}
	if f.saved == nil {
		f.saved = make(map[string]bool, 3)
	}
	f.saved[key] = on
	switch key {
	case desktopOptionStartMinimized:
		f.options.StartMinimized = on
	case desktopOptionMinimizeToTray:
		f.options.MinimizeToTray = on
	case desktopOptionCloseToTray:
		f.options.CloseToTray = on
	}
	return nil
}

// TestDesktopHostServesTheWindowOptions is the pane's four-row surface without a window:
// the read answers the registration and the app's three config values, a write lands
// through the one store (or the ONE autostart control the tray row flips), and a refusal
// answers with the writer's words.
func TestDesktopHostServesTheWindowOptions(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	store := &fakeWindowStore{options: DesktopConfig{CloseToTray: true}}
	backend := &fakeAutostart{}
	host, probe := newTestDesktopHost(origin, &fakeInstanceStore{})
	host.setWindowOptions(store, newAutostartControl(backend, nil))
	page := &application.OriginInfo{Origin: origin + "/", TopOrigin: origin + "/"}

	last := func() desktopWindowReply {
		t.Helper()
		if len(probe.events) == 0 {
			t.Fatal("the host answered nothing")
		}
		event := probe.events[len(probe.events)-1]
		if event.name != desktopWindowOptionsEvent {
			t.Fatalf("event = %q, want %q", event.name, desktopWindowOptionsEvent)
		}
		reply, ok := event.payload.(desktopWindowReply)
		if !ok {
			t.Fatalf("payload type = %T, want desktopWindowReply", event.payload)
		}
		return reply
	}

	if err := host.Handle(page, `{"omega":"window:get"}`); err != nil {
		t.Fatalf("window:get: %v", err)
	}
	first := last()
	if first.Error != "" || first.StartWithSystem || first.StartMinimized || first.MinimizeToTray || !first.CloseToTray {
		t.Fatalf("the first answer = %+v, want the registration off and the app's false/false/true", first)
	}

	// a config row writes through the store and the answer is the re-read state
	if err := host.Handle(page, `{"omega":"window:set","key":"minimize_to_tray","value":true}`); err != nil {
		t.Fatalf("window:set minimize: %v", err)
	}
	if !store.saved[desktopOptionMinimizeToTray] {
		t.Fatalf("the write did not reach the store: %+v", store.saved)
	}
	if got := last(); !got.MinimizeToTray {
		t.Fatalf("the answer after the write = %+v, want minimize_to_tray on", got)
	}

	// start with system flips the SAME registration the tray row flips
	if err := host.Handle(page, `{"omega":"window:set","key":"start_with_system","value":true}`); err != nil {
		t.Fatalf("window:set autostart: %v", err)
	}
	if !backend.enabled {
		t.Fatal("the pane's Start with Windows row did not write the registration")
	}
	if len(backend.args) != 1 || len(backend.args[0]) != 1 || backend.args[0][0] != autostartDesktopArg {
		t.Fatalf("registration args = %q, want exactly [%q]", backend.args, autostartDesktopArg)
	}
	if got := last(); !got.StartWithSystem {
		t.Fatalf("the answer after the autostart flip = %+v, want start_with_system on", got)
	}
	if _, configWrite := store.saved[desktopOptionStartWithSystem]; configWrite {
		t.Fatal("the autostart row wrote a config key")
	}

	// a refused write answers the writer's words; the read behind the same broken store
	// cannot answer a state either, so the rows fall to their zero values under the error
	// line - never a row that silently reads the pre-write state as truth
	store.err = errors.New("config.yaml is read-only")
	if err := host.Handle(page, `{"omega":"window:set","key":"close_to_tray","value":false}`); err != nil {
		t.Fatalf("window:set refusal: %v", err)
	}
	if got := last(); !strings.Contains(got.Error, "read-only") {
		t.Fatalf("a refused write answered %+v, want the writer's words", got)
	}
}

// TestDesktopHostWindowOptionsWithoutASurface: a host built without the store answers the
// refusal instead of guessing a state - never a row that silently reads off.
func TestDesktopHostWindowOptionsWithoutASurface(t *testing.T) {
	const origin = "http://127.0.0.1:18101"
	host, probe := newTestDesktopHost(origin, &fakeInstanceStore{})
	page := &application.OriginInfo{Origin: origin + "/", TopOrigin: origin + "/"}

	if err := host.Handle(page, `{"omega":"window:get"}`); err != nil {
		t.Fatalf("window:get: %v", err)
	}
	reply := probe.events[len(probe.events)-1].payload.(desktopWindowReply)
	if !strings.Contains(reply.Error, "no options surface") {
		t.Fatalf("a host without a surface answered %+v, want the refusal", reply)
	}
}

// fakeCaptionWindow counts the caption presses that reached the window itself.
type fakeCaptionWindow struct{ minimised, toggled, closed int }

func (f *fakeCaptionWindow) Minimise() application.Window { f.minimised++; return nil }
func (f *fakeCaptionWindow) ToggleMaximise()              { f.toggled++ }
func (f *fakeCaptionWindow) Close()                       { f.closed++ }

// TestDesktopCaptionPressesReachTheShell: the minimize cell asks the shell, so
// minimize-to-tray hides and never touches the window's own minimize; the other two cells
// are the window's.
func TestDesktopCaptionPressesReachTheShell(t *testing.T) {
	win := &fakeCaptionWindow{}
	shell, probe := newTrayShell()
	shell.setWindowPolicy(func() desktopWindowPolicy {
		return desktopWindowPolicy{MinimizeToTray: true}
	})

	desktopWindowAction(win, shell, desktopWindowEventMinimise)
	if win.minimised != 0 {
		t.Fatalf("the caption's minimize called the window's own minimize (%d times)", win.minimised)
	}
	if probe.hidden != 1 {
		t.Fatalf("hides = %d, want 1", probe.hidden)
	}

	desktopWindowAction(win, shell, desktopWindowEventToggleMaximise)
	desktopWindowAction(win, shell, desktopWindowEventClose)
	if win.toggled != 1 || win.closed != 1 {
		t.Fatalf("toggles = %d closes = %d, want one each", win.toggled, win.closed)
	}
}

// TestDesktopApplicationOptionsCarryTheWindowMark pins the application Icon option the
// launch hands Wails: the mark comes from the platform, so a platform that supplies none
// hands Wails no icon and a drop of the field reds this test.
func TestDesktopApplicationOptionsCarryTheWindowMark(t *testing.T) {
	mark := []byte{0, 0, 1, 0, 1, 0, 16, 16}
	opts := desktopApplicationOptions(desktopPlatform{appIcon: mark}, desktopApplicationCallbacks{})
	if !bytes.Equal(opts.Icon, mark) {
		t.Fatalf("options Icon = %v, want the platform's mark %v", opts.Icon, mark)
	}
	if opts.Name != "omega" || opts.Description != "omega desktop" {
		t.Fatalf("options Name = %q Description = %q, want the omega application", opts.Name, opts.Description)
	}
	if opts.SingleInstance == nil || opts.SingleInstance.UniqueID != desktopSingleInstanceID {
		t.Fatalf("options SingleInstance = %+v, want the one desktop lock %q", opts.SingleInstance, desktopSingleInstanceID)
	}
	if opts := desktopApplicationOptions(desktopPlatform{}, desktopApplicationCallbacks{}); len(opts.Icon) != 0 {
		t.Fatalf("a platform without appIcon handed Wails Icon %v, want nil", opts.Icon)
	}
}

// fakeDesktopWindowHook records the hooks registered on the window and answers the
// native handle the shell reads when a show fires.
type fakeDesktopWindowHook struct {
	native unsafe.Pointer
	hooks  map[events.WindowEventType][]func(*application.WindowEvent)
}

func (f *fakeDesktopWindowHook) NativeWindow() unsafe.Pointer { return f.native }

func (f *fakeDesktopWindowHook) RegisterHook(eventType events.WindowEventType, callback func(*application.WindowEvent)) func() {
	f.hooks[eventType] = append(f.hooks[eventType], callback)
	return func() {}
}

// TestDesktopShellRegistersTheWindowIconHook pins the show hook: it registers on
// WindowShow, hands the platform the handle the window answers when the show fires, and
// warns when the platform's icon call fails. A platform with no setter registers nothing.
func TestDesktopShellRegistersTheWindowIconHook(t *testing.T) {
	var handle byte
	win := &fakeDesktopWindowHook{
		native: unsafe.Pointer(&handle),
		hooks:  map[events.WindowEventType][]func(*application.WindowEvent){},
	}
	var got []uintptr
	platform := desktopPlatform{setWindowIcon: func(nativeWindow uintptr) error {
		got = append(got, nativeWindow)
		return nil
	}}
	var warns []string
	desktopRegisterWindowIconHook(win, platform, func(format string, args ...any) {
		warns = append(warns, fmt.Sprintf(format, args...))
	})

	callbacks := win.hooks[events.Common.WindowShow]
	if len(callbacks) != 1 {
		t.Fatalf("WindowShow hooks = %d, want one that sets the window icon", len(callbacks))
	}
	callbacks[0](nil)
	want := uintptr(unsafe.Pointer(&handle))
	if len(got) != 1 || got[0] != want {
		t.Fatalf("setWindowIcon handles = %#x, want the window's %#x", got, want)
	}
	if len(warns) != 0 {
		t.Fatalf("a clean icon call warned %q", warns)
	}

	platform.setWindowIcon = nil
	failing := desktopPlatform{setWindowIcon: func(uintptr) error { return errors.New("no icon") }}
	desktopRegisterWindowIconHook(win, failing, func(format string, args ...any) {
		warns = append(warns, fmt.Sprintf(format, args...))
	})
	if len(callbacks) != 1 || len(win.hooks[events.Common.WindowShow]) != 2 {
		t.Fatalf("WindowShow hooks = %d, want a second hook for the failing platform", len(win.hooks[events.Common.WindowShow]))
	}
	win.hooks[events.Common.WindowShow][1](nil)
	if len(warns) != 1 || !strings.Contains(warns[0], "set the window icon: no icon") {
		t.Fatalf("warnings = %q, want the failed icon call named", warns)
	}

	noIcon := &fakeDesktopWindowHook{hooks: map[events.WindowEventType][]func(*application.WindowEvent){}}
	desktopRegisterWindowIconHook(noIcon, desktopPlatform{}, func(string, ...any) {})
	if len(noIcon.hooks) != 0 {
		t.Fatalf("a platform with no setWindowIcon registered hooks %v, want none", noIcon.hooks)
	}
}