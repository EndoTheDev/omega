//go:build windows

package main

// The Windows console twin's install paths: the CLI's copy beside the exe, the serve
// mode's stage-then-finalize, and the revert that keeps a failed release off the typed
// word. No test spawns a real process or waits the real window.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// writeReleaseZip writes a zip carrying the given name->content files under one
// release directory, the shape the release asset has.
func writeReleaseZip(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "omega.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create("omega-v9.9.9/" + name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write zip: %v", err)
	}
	return path
}

// TestInstallConsoleTwinLandsBesideTheExe: the CLI's update copies the release's
// omega.com beside the installed exe, one generation back on the second update.
func TestInstallConsoleTwinLandsBesideTheExe(t *testing.T) {
	archiveDir := t.TempDir()
	installDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(archiveDir, "omega.com"), []byte("v2"), 0o755); err != nil {
		t.Fatalf("archive twin: %v", err)
	}
	installConsoleTwin(archiveDir, installDir)

	got, err := os.ReadFile(filepath.Join(installDir, "omega.com"))
	if err != nil {
		t.Fatalf("installed twin: %v", err)
	}
	if string(got) != "v2" {
		t.Fatalf("installed twin = %q, want v2", got)
	}
	if _, err := os.Stat(filepath.Join(installDir, "omega.com.bak")); err == nil {
		t.Fatal("a first install invented an omega.com.bak nothing was replaced into")
	}

	installConsoleTwin(archiveDir, installDir)
	bak, err := os.ReadFile(filepath.Join(installDir, "omega.com.bak"))
	if err != nil {
		t.Fatalf("omega.com.bak after the second install: %v", err)
	}
	if string(bak) != "v2" {
		t.Fatalf("omega.com.bak = %q, want the replaced twin", bak)
	}
	// The twin keeps one generation back, never a chain.
	if _, err := os.Stat(filepath.Join(installDir, "omega.com.bak.bak")); err == nil {
		t.Fatal("the second install stacked a second backup")
	}
}

// TestInstallConsoleTwinAbsentIsNotAnError: an older release carries no twin; the exe
// alone keeps working.
func TestInstallConsoleTwinAbsentIsNotAnError(t *testing.T) {
	installDir := t.TempDir()
	installConsoleTwin(t.TempDir(), installDir)
	if entries, _ := os.ReadDir(installDir); len(entries) != 0 {
		t.Fatalf("install dir gained %d entries from a twin-less archive", len(entries))
	}
}

// TestExtractStagedBinaryStagesTheTwin: serve mode stages omega.com beside the exe as
// omega.com.staged; finalize is the only installer.
func TestExtractStagedBinaryStagesTheTwin(t *testing.T) {
	zipPath := writeReleaseZip(t, map[string]string{
		"omega.exe": "exe-v2",
		"omega.com": "twin-v2",
	})
	exePath := filepath.Join(t.TempDir(), "omega.exe")
	if err := os.WriteFile(exePath, []byte("exe-v1"), 0o700); err != nil {
		t.Fatalf("exe: %v", err)
	}

	staged, stagedTwin, err := extractStagedBinary(zipPath, exePath)
	if err != nil {
		t.Fatalf("extractStagedBinary: %v", err)
	}
	if body, _ := os.ReadFile(staged); string(body) != "exe-v2" {
		t.Fatalf("staged exe = %q, want exe-v2", body)
	}
	if want := filepath.Join(filepath.Dir(exePath), "omega.com"+stagedSuffix); stagedTwin != want {
		t.Fatalf("staged twin = %q, want %q", stagedTwin, want)
	}
	if body, _ := os.ReadFile(stagedTwin); string(body) != "twin-v2" {
		t.Fatalf("staged twin body = %q, want twin-v2", body)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exePath), "omega.com")); err == nil {
		t.Fatal("omega.com installed at stage time: a failed pre-flight must not land the twin")
	}
}

// TestFinalizePlatformInstallsTheTwin: a green window leaves both images installed.
func TestFinalizePlatformInstallsTheTwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	for path, body := range map[string]string{exe: "exe-old", exe + stagedSuffix: "exe-new", twin: "twin-old", twin + stagedSuffix: "twin-new"} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	req := finalizeRequest{
		ExePath:        exe,
		StagedPath:     exe + stagedSuffix,
		StagedTwinPath: twin + stagedSuffix,
		TwinPath:       twin,
		NewVersion:     "v9.9.9",
		Origin:         "http://127.0.0.1:1",
		PortAddr:       closedPortAddr(t),
		Window:         time.Second,
		Stop:           func() {},
		Probe:          func(context.Context, string, string) error { return nil },
		Spawn:          func(string) (finalizeChild, error) { return fakeChild{}, nil },
		Swap:           replaceBinary,
		Rollback:       rollbackSwap,
		Sleep:          func(time.Duration) {},
	}
	if _, err := finalizePlatform(req); err != nil {
		t.Fatalf("finalizePlatform: %v", err)
	}
	for path, want := range map[string]string{exe: "exe-new", twin: "twin-new"} {
		if body, _ := os.ReadFile(path); string(body) != want {
			t.Fatalf("%s = %q, want %q", path, body, want)
		}
	}
}

// TestFinalizePlatformRevertsTheTwin: a failed window puts BOTH images back, so the
// typed word never resolves to a release the exe reverted from.
func TestFinalizePlatformRevertsTheTwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	for path, body := range map[string]string{exe: "exe-old", exe + stagedSuffix: "exe-new", twin: "twin-old", twin + stagedSuffix: "twin-new"} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	req := finalizeRequest{
		ExePath:        exe,
		StagedPath:     exe + stagedSuffix,
		StagedTwinPath: twin + stagedSuffix,
		TwinPath:       twin,
		NewVersion:     "v9.9.9",
		Origin:         "http://127.0.0.1:1",
		PortAddr:       closedPortAddr(t),
		Window:         40 * time.Millisecond,
		Stop:           func() {},
		Probe:          func(context.Context, string, string) error { return errors.New("version mismatch") },
		Spawn:          func(string) (finalizeChild, error) { return &countingChild{}, nil },
		Swap:           replaceBinary,
		Rollback:       rollbackSwap,
		Sleep:          func(time.Duration) {},
	}
	if _, err := finalizePlatform(req); err == nil {
		t.Fatal("a window that never reported the new version passed")
	}
	for path, want := range map[string]string{exe: "exe-old", twin: "twin-old"} {
		if body, _ := os.ReadFile(path); string(body) != want {
			t.Fatalf("%s = %q after the revert, want %q", path, body, want)
		}
	}
}

// TestFinalizePlatformFirstTwinInstallRevertRemovesTheTwin: the first twin-carrying
// release has no prior omega.com, so its swap creates no .bak. A failed window must
// leave NO twin beside the reverted exe - a leftover would resolve the typed word to
// the release nobody accepted.
func TestFinalizePlatformFirstTwinInstallRevertRemovesTheTwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	for path, body := range map[string]string{exe: "exe-old", exe + stagedSuffix: "exe-new", twin + stagedSuffix: "twin-new"} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	req := finalizeRequest{
		ExePath:        exe,
		StagedPath:     exe + stagedSuffix,
		StagedTwinPath: twin + stagedSuffix,
		TwinPath:       twin,
		NewVersion:     "v9.9.9",
		Origin:         "http://127.0.0.1:1",
		PortAddr:       closedPortAddr(t),
		Window:         40 * time.Millisecond,
		Stop:           func() {},
		Probe:          func(context.Context, string, string) error { return errors.New("version mismatch") },
		Spawn:          func(string) (finalizeChild, error) { return &countingChild{}, nil },
		Swap:           replaceBinary,
		Rollback:       rollbackSwap,
		Sleep:          func(time.Duration) {},
	}
	if _, err := finalizePlatform(req); err == nil {
		t.Fatal("a window that never reported the new version passed")
	}
	if body, _ := os.ReadFile(exe); string(body) != "exe-old" {
		t.Fatalf("%s = %q after the revert, want exe-old", exe, body)
	}
	if _, err := os.Stat(twin); !os.IsNotExist(err) {
		body, _ := os.ReadFile(twin)
		t.Fatalf("omega.com still installed (%q) after a failed first-install window", body)
	}
}

// TestRollbackRemovesAFirstInstallTwin: a manual rollback on the first twin-carrying
// release finds no omega.com.bak, so it removes the rejected twin rather than leaving
// it on the typed word beside the restored exe.
func TestRollbackRemovesAFirstInstallTwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	for path, body := range map[string]string{
		exe: "NEW-EXE", exe + ".bak": "OLD-EXE",
		twin: "NEW-TWIN",
	} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	stubRollbackSeams(t)
	rollbackProbe = func(string) (bool, int) { return false, 0 }
	rollbackFindSnapshot = func(string, string) (*updateSnapshot, error) { return nil, nil }

	if err := rollbackTo(rollbackRequest{ExePath: exe}); err != nil {
		t.Fatalf("rollbackTo: %v", err)
	}
	if body, _ := os.ReadFile(exe); string(body) != "OLD-EXE" {
		t.Fatalf("%s = %q after the rollback, want OLD-EXE", exe, body)
	}
	if _, err := os.Stat(twin); !os.IsNotExist(err) {
		t.Fatalf("omega.com still installed after a first-install rollback")
	}
}

// TestNoOpUpdateRestoresTheConsoleTwin: an install that crossed the twin boundary in one
// update was finished by a pre-twin updater, so omega.com never landed beside the exe. The
// already-current path must fetch the offered release, land the twin and leave the running
// binary alone; a second run finds the twin and fetches nothing.
func TestNoOpUpdateRestoresTheConsoleTwin(t *testing.T) {
	installDir := t.TempDir()
	exe := filepath.Join(installDir, "omega.exe")
	if err := os.WriteFile(exe, []byte("exe-v0.19.4"), 0o700); err != nil {
		t.Fatalf("exe: %v", err)
	}
	zipPath := writeReleaseZip(t, map[string]string{
		"omega.exe": "exe-v0.19.5",
		"omega.com": "twin-v0.19.4",
	})
	archive, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}

	asset := "omega-v0.19.4-" + assetNameForOS(runtime.GOOS, runtime.GOARCH) + ".zip"
	var downloads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			json.NewEncoder(w).Encode(githubRelease{TagName: "v0.19.4", Assets: []githubAsset{
				{Name: asset, BrowserDownloadURL: "http://" + r.Host + "/download"},
			}})
		case r.URL.Path == "/download":
			downloads.Add(1)
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	oldBase := githubAPIBase
	t.Cleanup(func() { githubAPIBase = oldBase })
	githubAPIBase = srv.URL
	t.Setenv("OMEGA_UPDATE_API_BASE", "")
	oldVer := omegaVersion
	t.Cleanup(func() { omegaVersion = oldVer })
	omegaVersion = "v0.19.4"
	oldExe := updateExePath
	t.Cleanup(func() { updateExePath = oldExe })
	updateExePath = func() (string, error) { return exe, nil }

	if err := cmdUpdate(nil); err != nil {
		t.Fatalf("cmdUpdate: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(installDir, "omega.com"))
	if err != nil {
		t.Fatalf("the no-op update did not heal the twin: %v", err)
	}
	if string(body) != "twin-v0.19.4" {
		t.Fatalf("healed twin = %q, want twin-v0.19.4", body)
	}
	if body, _ := os.ReadFile(exe); string(body) != "exe-v0.19.4" {
		t.Fatalf("the repair replaced the running binary: %q", body)
	}
	if got := downloads.Load(); got != 1 {
		t.Fatalf("downloads = %d, want 1", got)
	}

	if err := cmdUpdate(nil); err != nil {
		t.Fatalf("second cmdUpdate: %v", err)
	}
	if got := downloads.Load(); got != 1 {
		t.Fatalf("a heal with the twin present fetched again (downloads = %d)", got)
	}
}

// TestNoOpUpdateWithoutATwinInTheArchive: a release that predates the twin cannot heal,
// and that is a warning on stderr - never a failed or a mutated update.
func TestNoOpUpdateWithoutATwinInTheArchive(t *testing.T) {
	installDir := t.TempDir()
	exe := filepath.Join(installDir, "omega.exe")
	if err := os.WriteFile(exe, []byte("exe-v0.19.2"), 0o700); err != nil {
		t.Fatalf("exe: %v", err)
	}
	zipPath := writeReleaseZip(t, map[string]string{"omega.exe": "exe-v0.19.2"})
	archive, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}

	asset := "omega-v0.19.2-" + assetNameForOS(runtime.GOOS, runtime.GOARCH) + ".zip"
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download" {
			w.Write(archive)
			return
		}
		json.NewEncoder(w).Encode(githubRelease{TagName: "v0.19.2", Assets: []githubAsset{
			{Name: asset, BrowserDownloadURL: "http://" + r.Host + "/download"},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	oldBase := githubAPIBase
	t.Cleanup(func() { githubAPIBase = oldBase })
	githubAPIBase = srv.URL
	t.Setenv("OMEGA_UPDATE_API_BASE", "")
	oldVer := omegaVersion
	t.Cleanup(func() { omegaVersion = oldVer })
	omegaVersion = "v0.19.2"
	oldExe := updateExePath
	t.Cleanup(func() { updateExePath = oldExe })
	updateExePath = func() (string, error) { return exe, nil }

	if err := cmdUpdate(nil); err != nil {
		t.Fatalf("cmdUpdate without a twin in the archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(installDir, "omega.com")); !os.IsNotExist(err) {
		t.Fatal("a twin-less release invented an omega.com")
	}
	if body, _ := os.ReadFile(exe); string(body) != "exe-v0.19.2" {
		t.Fatalf("exe = %q after the no-op repair, want exe-v0.19.2", body)
	}
}

// TestRollbackSwapsTheTwinToo: a manual rollback puts BOTH images back, so the typed
// word does not keep resolving to the release the exe reverted from.
func TestRollbackSwapsTheTwinToo(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	for path, body := range map[string]string{
		exe: "NEW-EXE", exe + ".bak": "OLD-EXE",
		twin: "NEW-TWIN", twin + ".bak": "OLD-TWIN",
	} {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	stubRollbackSeams(t)
	rollbackProbe = func(string) (bool, int) { return false, 0 }
	rollbackFindSnapshot = func(string, string) (*updateSnapshot, error) { return nil, nil }

	if err := rollbackTo(rollbackRequest{ExePath: exe}); err != nil {
		t.Fatalf("rollbackTo: %v", err)
	}
	for path, want := range map[string]string{exe: "OLD-EXE", twin: "OLD-TWIN"} {
		if body, _ := os.ReadFile(path); string(body) != want {
			t.Fatalf("%s = %q after the rollback, want %q", path, body, want)
		}
	}
}
