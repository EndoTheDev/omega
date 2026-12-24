//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const instanceJobHelperEnv = "OMEGA_INSTANCE_JOB_HELPER"

// TestInstanceJobHelperProcess is the long-lived child TestInstanceJobKillOnClose puts
// in the job: it does nothing until the job handle closing terminates it. The parent
// re-executes this test binary with the env var set and -test.run pinned to it.
func TestInstanceJobHelperProcess(t *testing.T) {
	if os.Getenv(instanceJobHelperEnv) != "1" {
		t.Skip("helper process for TestInstanceJobKillOnClose")
	}
	time.Sleep(2 * testWaitTimeout)
}

// TestInstanceJobKillOnClose is the real mechanism end to end: a child assigned to the
// job dies when the job's last handle closes, which is what a desktop process exit does.
func TestInstanceJobKillOnClose(t *testing.T) {
	job, err := newInstanceJob()
	if err != nil {
		t.Fatalf("newInstanceJob: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestInstanceJobHelperProcess$")
	cmd.Env = append(os.Environ(), instanceJobHelperEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the helper: %v", err)
	}
	exited := make(chan struct{})
	t.Cleanup(func() {
		// Bounded: a failure before the waiter starts leaves the channel unclosed.
		_ = cmd.Process.Kill()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
	})
	if err := job.assign(cmd.Process); err != nil {
		t.Fatalf("assign the helper to the job: %v", err)
	}
	go func() {
		_, _ = cmd.Process.Wait()
		close(exited)
	}()

	job.release()

	// The poll catches a hang; it does not measure the kill's latency.
	deadline := time.Now().Add(testWaitTimeout)
	for {
		select {
		case <-exited:
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("the helper outlived the closed job handle by %s", testWaitTimeout)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestDesktopConsoleTwinReadsAsATerminalLaunch pins the console-subsystem image's
// routing: a process that already owns a console is a terminal launch, never the
// desktop branch. Without it omega.com (PATHEXT's pick for the typed word) would open
// the window on a bare `omega` in cmd.exe and PowerShell.
func TestDesktopConsoleTwinReadsAsATerminalLaunch(t *testing.T) {
	if !hasAttachedConsole() {
		t.Skip("no console behind this test process; the attach path is covered by the answer-stable test")
	}
	if !attachCallerConsole() {
		t.Fatal("a process with a console attached read as a shell launch: the console twin would open the window")
	}
	if bareLaunchWantsDesktop() {
		t.Fatal("bareLaunchWantsDesktop = true with a console attached")
	}
}

// TestDesktopAttachAnswerIsStable pins the memo behind the routing: main attaches
// before its first write and bareLaunchWantsDesktop asks again, while a second
// AttachConsole on an attached process fails. One answer per process keeps a terminal
// launch out of the desktop branch.
func TestDesktopAttachAnswerIsStable(t *testing.T) {
	first := attachCallerConsole()
	t.Logf("attach answer in the test process = %v", first)
	for i := 2; i <= 4; i++ {
		if got := attachCallerConsole(); got != first {
			t.Fatalf("attach answer #%d = %v, want the first answer %v", i, got, first)
		}
	}
	if got := bareLaunchWantsDesktop(); got == first {
		t.Fatalf("bareLaunchWantsDesktop = %v after attach = %v, want its negation", got, first)
	}
}

// TestDesktopWebView2RuntimeProbe is the host receipt for the gate's input: the same
// client-state keys the WebView2 loader reads, answered by this machine.
func TestDesktopWebView2RuntimeProbe(t *testing.T) {
	version, err := webView2RuntimeVersion()
	if err != nil {
		t.Fatalf("webView2RuntimeVersion on this host: %v", err)
	}
	t.Logf("webView2RuntimeVersion on this host = %q", version)
	if version == "" {
		t.Skip("no WebView2 runtime on this host; the missing path is covered by the seam test")
	}
	if version[0] < '0' || version[0] > '9' {
		t.Fatalf("probe answered %q, want the installed runtime's version", version)
	}
}

// TestDesktopLaunchStopsWhenWebView2IsMissing is the defect's end-to-end proof without a
// broken machine: the probe answers "nothing installed", and the launch must log, draw
// exactly one box, start no agent, and return the error main turns into exit 1.
func TestDesktopLaunchStopsWhenWebView2IsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	cfgPath := desktopTestConfig(t, freeDesktopPort(t))
	cfg, _, err := desktopConfig(cfgPath)
	if err != nil {
		t.Fatalf("desktopConfig: %v", err)
	}

	oldProbe, oldBox, oldSpawn := desktopWebView2Version, desktopBootBox, spawnInstanceServe
	t.Cleanup(func() {
		desktopWebView2Version, desktopBootBox, spawnInstanceServe = oldProbe, oldBox, oldSpawn
	})
	desktopWebView2Version = func() (string, error) { return "", nil }
	var boxes []string
	desktopBootBox = func(title, msg string) { boxes = append(boxes, title+"\n"+msg) }
	spawnInstanceServe = func(string) (instanceProcess, instanceOwner, error) {
		t.Error("a WebView2-less launch started the agent: the gate must stop before ensureInstance")
		return nil, nil, errors.New("unreachable")
	}

	launchErr := desktopLaunch(cfg, cfgPath)
	if launchErr == nil {
		t.Fatal("desktopLaunch returned nil with no WebView2 runtime")
	}
	if !strings.Contains(launchErr.Error(), "WebView2") {
		t.Fatalf("launch error = %q, want it to name WebView2", launchErr)
	}
	if len(boxes) != 1 {
		t.Fatalf("boxes = %d, want exactly 1", len(boxes))
	}
	if !strings.HasPrefix(boxes[0], "omega\n") {
		t.Fatalf("box = %q, want the omega caption first", boxes[0])
	}
	for _, want := range []string{"omega could not open its window.", "WebView2", "go.microsoft.com/fwlink", cfg.Logging.File} {
		if !strings.Contains(boxes[0], want) {
			t.Fatalf("box text is missing %q:\n%s", want, boxes[0])
		}
	}

	body, readErr := os.ReadFile(cfg.Logging.File)
	if readErr != nil {
		t.Fatalf("read the desktop log: %v", readErr)
	}
	for _, want := range []string{"desktop: window boot failed:", "no WebView2 runtime is installed", "the user saw the fallback dialog"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("log is missing %q:\n%s", want, body)
		}
	}
}

// TestDesktopWindowOptionsIsAFramelessHostOwnedTitleBar pins the window the merged
// title bar and the dock's tab drag both depend on: without Frameless the system
// caption comes back above the header; with WebView2CompositionHosting the window's
// input never reaches Chromium's drag controller (a dock tab starts a drag and is
// cancelled at once), so the caption is the header's app-region surface answered by
// WebView2's own non-client support instead; turning either decoration or resize off
// costs the Win11 shadow and the edge resize borders.
func TestDesktopWindowOptionsIsAFramelessHostOwnedTitleBar(t *testing.T) {
	const origin = "http://127.0.0.1:18123"
	opts := desktopWindowOptions(origin)

	if !opts.Frameless {
		t.Error("Frameless is off: the system caption still stacks above omega's header")
	}
	if opts.Windows.WebView2CompositionHosting {
		t.Error("WebView2CompositionHosting is on: a composition-hosted controller has no OLE drag source, so a page drag dies at dragstart")
	}
	if !opts.Windows.NonClientRegionSupport {
		t.Error("NonClientRegionSupport is off: windowed hosting then has no native route for the header's app-region drag surface")
	}
	if opts.Windows.DisableFramelessWindowDecorations {
		t.Error("DisableFramelessWindowDecorations is on: the Win11 shadow and rounded corners go with it")
	}
	if opts.Windows.DisableIcon {
		t.Error("DisableIcon is on: the window would carry no icon path at all")
	}
	if opts.DisableResize {
		t.Error("DisableResize is on: a frameless window then has no resize borders")
	}
	if opts.MinWidth != 420 {
		t.Errorf("MinWidth = %d, want 420: the window can be dragged below the floor the band's fold range is designed for", opts.MinWidth)
	}
	if opts.MinHeight != 480 {
		t.Errorf("MinHeight = %d, want 480: header, one message row, composer and statusbar need that height", opts.MinHeight)
	}
	if !opts.AllowSimpleEventEmit {
		t.Error("AllowSimpleEventEmit is off: the caption cells' presses never reach the host")
	}
	for _, event := range desktopWindowEvents {
		if !strings.HasPrefix(event, "omega:window:") {
			t.Errorf("window event %q is not in the omega:window: namespace", event)
		}
	}
	if len(desktopWindowEvents) != 3 {
		t.Errorf("desktopWindowEvents = %v, want the three caption cells", desktopWindowEvents)
	}
	if opts.Title != "omega" {
		t.Errorf("Title = %q, want omega", opts.Title)
	}
	if opts.URL != origin {
		t.Errorf("URL = %q, want %q", opts.URL, origin)
	}
}

// TestDesktopApplicationCarriesTheWindowMark pins the wiring that puts the omega mark on
// the window: the application options the Windows launch hands Wails carry the embedded
// ICO (Wails turns it into ICON_BIG at creation) and the platform supplies the show hook
// that sends the small icon through the handle. Dropping either reds the suite.
func TestDesktopApplicationCarriesTheWindowMark(t *testing.T) {
	icon := desktopApplicationOptions(windowsDesktopPlatform, desktopApplicationCallbacks{}).Icon
	if len(icon) == 0 {
		t.Fatal("the application options carry no window icon: Wails falls back to the generic class icon")
	}
	if !bytes.Equal(icon, desktopTrayIcon) {
		t.Fatal("the application options carry bytes other than the embedded omega mark")
	}
	if got, want := icoSizes(t, icon), []int{16, 24, 32, 48, 64, 128, 256}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the application mark holds sizes %v, want %v", got, want)
	}
	if windowsDesktopPlatform.setWindowIcon == nil {
		t.Fatal("windowsDesktopPlatform.setWindowIcon is nil: nothing sends WM_SETICON ICON_SMALL to the window")
	}
	if err := windowsDesktopPlatform.setWindowIcon(0); err == nil {
		t.Fatal("windowsDesktopPlatform.setWindowIcon(0) succeeded: a missing window handle must be a refused call")
	}
}

// TestDesktopWindowIconCallSetsBothWindowIcons drives the Windows call on a real hidden
// window: before it the window owns no icon, after it WM_GETICON returns the omega mark
// for both ICON_SMALL (taskbar button and preview title) and ICON_BIG (Alt+Tab).
func TestDesktopWindowIconCallSetsBothWindowIcons(t *testing.T) {
	hwnd := w32.CreateWindowEx(0,
		w32.MustStringToUTF16Ptr("STATIC"), w32.MustStringToUTF16Ptr("omega-icon-test"),
		0, 0, 0, 16, 16, 0, 0, w32.GetModuleHandle(""), nil)
	if hwnd == 0 {
		t.Fatal("CreateWindowEx returned no window")
	}
	t.Cleanup(func() { w32.DestroyWindow(hwnd) })

	if got := w32.SendMessage(w32.HWND(hwnd), w32.WM_GETICON, w32.ICON_SMALL, 0); got != 0 {
		t.Fatalf("a fresh window already answers ICON_SMALL %#x", got)
	}
	if err := desktopApplyWindowIcon(hwnd); err != nil {
		t.Fatalf("desktopApplyWindowIcon: %v", err)
	}
	if err := desktopApplyWindowIcon(0); err == nil {
		t.Fatal("desktopApplyWindowIcon(0) succeeded: a missing window handle must be a refused call")
	}
	small := windows.Handle(w32.SendMessage(w32.HWND(hwnd), w32.WM_GETICON, w32.ICON_SMALL, 0))
	big := windows.Handle(w32.SendMessage(w32.HWND(hwnd), w32.WM_GETICON, w32.ICON_BIG, 0))
	if small == 0 {
		t.Fatal("WM_GETICON ICON_SMALL is 0: the taskbar button and the preview title fall back to the class icon")
	}
	if big == 0 {
		t.Fatal("WM_GETICON ICON_BIG is 0")
	}
	for _, entry := range []struct {
		name string
		icon windows.Handle
	}{{"ICON_SMALL", small}, {"ICON_BIG", big}} {
		problem, err := iconCarriesTheMark(entry.icon)
		if err != nil {
			t.Fatalf("read %s: %v", entry.name, err)
		}
		if problem != "" {
			t.Fatalf("%s does not carry the omega mark: %s", entry.name, problem)
		}
	}

	// The check above proves nothing unless the generic Windows icon reads as absent.
	generic, _, _ := procLoadIcon.Call(0, 32512)
	if generic == 0 {
		t.Fatal("LoadIconW(IDI_APPLICATION) returned no icon")
	}
	if problem, err := iconCarriesTheMark(windows.Handle(generic)); err == nil && problem == "" {
		t.Fatal("the generic Windows application icon reads as the omega mark")
	}
}

// TestOpenDesktopWindowCarriesTheOmegaMark is the open-window check: OMEGA_CHECK_WINDOW
// names the desktop pid, or "any" for the first visible omega window. It reads the
// window's own icons and fails when the window carries none or carries something other
// than the mark. Without the variable it skips, so a host with no window open stays
// green; the worker or main runs it with the desktop up.
func TestOpenDesktopWindowCarriesTheOmegaMark(t *testing.T) {
	want := os.Getenv("OMEGA_CHECK_WINDOW")
	if want == "" {
		t.Skip("set OMEGA_CHECK_WINDOW=<desktop pid> or OMEGA_CHECK_WINDOW=any with the omega window open")
	}
	hwnd, err := findOmegaWindow(want)
	if err != nil {
		t.Fatalf("OMEGA_CHECK_WINDOW=%q: %v", want, err)
	}
	small := windows.Handle(w32.SendMessage(w32.HWND(hwnd), w32.WM_GETICON, w32.ICON_SMALL, 0))
	big := windows.Handle(w32.SendMessage(w32.HWND(hwnd), w32.WM_GETICON, w32.ICON_BIG, 0))
	if small == 0 {
		t.Fatalf("window %#x answers no WM_GETICON ICON_SMALL: the taskbar button and the preview title carry the class icon", hwnd)
	}
	if big == 0 {
		t.Fatalf("window %#x answers no WM_GETICON ICON_BIG", hwnd)
	}
	for _, entry := range []struct {
		name string
		icon windows.Handle
	}{{"ICON_SMALL", small}, {"ICON_BIG", big}} {
		problem, err := iconCarriesTheMark(entry.icon)
		if err != nil {
			t.Fatalf("read the window's %s icon: %v", entry.name, err)
		}
		if problem != "" {
			t.Fatalf("window %#x %s does not carry the omega mark: %s", hwnd, entry.name, problem)
		}
	}
	t.Logf("window %#x carries the omega mark in ICON_SMALL=%#x and ICON_BIG=%#x", hwnd, small, big)
}

// icoSizes reads an ICO container's entry sizes. The mark must carry the whole set so
// the metric-sized HICONs (SM_CXSMICON, SM_CXICON) select a real entry.
func icoSizes(t *testing.T, data []byte) []int {
	t.Helper()
	if len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		t.Fatal("the embedded mark is not an ICO container")
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if len(data) < 6+16*count {
		t.Fatal("the ICO directory is truncated")
	}
	sizes := make([]int, count)
	for i := range sizes {
		size := int(data[6+i*16])
		if size == 0 {
			size = 256
		}
		sizes[i] = size
	}
	return sizes
}

var (
	testUser32                   = windows.NewLazySystemDLL("user32.dll")
	testGdi32                    = windows.NewLazySystemDLL("gdi32.dll")
	procEnumWindows              = testUser32.NewProc("EnumWindows")
	procGetWindowTextW           = testUser32.NewProc("GetWindowTextW")
	procGetClassNameW            = testUser32.NewProc("GetClassNameW")
	procIsWindowVisible          = testUser32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessID = testUser32.NewProc("GetWindowThreadProcessId")
	procGetIconInfo              = testUser32.NewProc("GetIconInfo")
	procGetDC                    = testUser32.NewProc("GetDC")
	procReleaseDC                = testUser32.NewProc("ReleaseDC")
	procLoadIcon                 = testUser32.NewProc("LoadIconW")
	procGetObjectW               = testGdi32.NewProc("GetObjectW")
	procGetDIBits                = testGdi32.NewProc("GetDIBits")
	procDeleteObject             = testGdi32.NewProc("DeleteObject")
)

// findOmegaWindow locates the visible desktop window: title "omega", Wails' class, and
// the pid when one is named.
func findOmegaWindow(want string) (windows.Handle, error) {
	var wantPID uint32
	if want != "any" {
		pid, err := strconv.Atoi(want)
		if err != nil || pid <= 0 {
			return 0, fmt.Errorf("expected a desktop pid or \"any\", got %q", want)
		}
		wantPID = uint32(pid)
	}
	var found windows.Handle
	cb := syscall.NewCallback(func(hwnd windows.Handle, _ uintptr) uintptr {
		if windowText(hwnd, procGetWindowTextW) != "omega" ||
			windowText(hwnd, procGetClassNameW) != "WailsWebviewWindow" {
			return 1
		}
		if visible, _, _ := procIsWindowVisible.Call(uintptr(hwnd)); visible == 0 {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessID.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&pid)))
		if wantPID != 0 && pid != wantPID {
			return 1
		}
		found = hwnd
		return 0
	})
	procEnumWindows.Call(cb, 0)
	if found == 0 {
		return 0, fmt.Errorf("no visible window titled omega (class WailsWebviewWindow) for %q", want)
	}
	return found, nil
}

func windowText(hwnd windows.Handle, proc *windows.LazyProc) string {
	buf := make([]uint16, 256)
	n, _, _ := proc.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

type testIconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  windows.Handle
	hbmColor windows.Handle
}

type testBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type testBitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// iconPixels renders an HICON to top-down 32bpp BGRA bytes and its edge in pixels.
func iconPixels(icon windows.Handle) (width, height int, pixels []byte, err error) {
	var info testIconInfo
	if ok, _, callErr := procGetIconInfo.Call(uintptr(icon), uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0, 0, nil, fmt.Errorf("GetIconInfo: %v", callErr)
	}
	defer procDeleteObject.Call(uintptr(info.hbmMask))
	defer procDeleteObject.Call(uintptr(info.hbmColor))
	var bmp testBitmap
	if n, _, callErr := procGetObjectW.Call(uintptr(info.hbmColor), uintptr(unsafe.Sizeof(bmp)), uintptr(unsafe.Pointer(&bmp))); n == 0 {
		return 0, 0, nil, fmt.Errorf("GetObjectW: %v", callErr)
	}
	w, h := int(bmp.bmWidth), int(bmp.bmHeight)
	if w <= 0 || h <= 0 {
		return 0, 0, nil, fmt.Errorf("icon bitmap is %dx%d", w, h)
	}
	header := testBitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(testBitmapInfoHeader{})),
		biWidth:       int32(w),
		biHeight:      int32(-h),
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0,
	}
	pixels = make([]byte, w*h*4)
	hdc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, hdc)
	if got, _, callErr := procGetDIBits.Call(hdc, uintptr(info.hbmColor), 0, uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0); got == 0 {
		return 0, 0, nil, fmt.Errorf("GetDIBits: %v", callErr)
	}
	return w, h, pixels, nil
}

// iconCarriesTheMark reports whether an HICON is the omega mark: the centre pixel is the
// disc ink (0x242A31) and the white glyph ink is present. An empty problem means the mark
// is there; a non-empty problem names what was found instead.
func iconCarriesTheMark(icon windows.Handle) (problem string, err error) {
	w, h, px, err := iconPixels(icon)
	if err != nil {
		return "", err
	}
	at := func(x, y int) (r, g, b, a uint8) {
		i := (y*w + x) * 4
		return px[i+2], px[i+1], px[i], px[i+3]
	}
	r, g, b, a := at(w/2, h/2)
	if a < 0x80 || r != 0x24 || g != 0x2A || b != 0x31 {
		return fmt.Sprintf("%dx%d centre pixel is (%#x,%#x,%#x,%#x), want the disc ink (0x24,0x2a,0x31)", w, h, r, g, b, a), nil
	}
	glyph := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := at(x, y)
			if a >= 0xC0 && r >= 0xE0 && g >= 0xE0 && b >= 0xE0 {
				glyph++
			}
		}
	}
	if glyph == 0 {
		return fmt.Sprintf("%dx%d is a plain disc with no glyph ink", w, h), nil
	}
	return "", nil
}
