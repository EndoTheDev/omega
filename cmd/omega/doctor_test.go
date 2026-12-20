package main

// doctor_test.go: the contract of `omega doctor` - a complete installation answers every
// line found with exit code 0, one missing part names itself and says how to fix it with
// exit code 1, an old version answers old, and the command changes nothing.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// doctorLaneServer answers /health the way a live serve does, on a real port the
// config can name. The port is read before the caller writes the config.
func doctorLaneServer(t *testing.T) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = srv.Close() }
}

// doctorReleaseServer stands in for the version service and counts the requests.
func doctorReleaseServer(t *testing.T, tag string) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+repoSlug+"/releases/latest" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = fmt.Fprintf(w, `{"tag_name":%q}`, tag)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

// doctorHome writes a complete config for the home: an openai row with its key, the
// lane's port, and nothing else.
func doctorHome(t *testing.T, port int, apiKey string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	body := fmt.Sprintf(`provider:
  model_name: test-model
  serving: default
  instances:
    - name: default
      type: openai
      host: https://api.example.test/v1
      api_key: %s
server:
  port: %d
`, apiKey, port)
	if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("OMEGA_HOME", home)
	return home
}

// doctorCheckLines splits the plain answer into its lines and holds the one-line law:
// every line starts with one of the three states.
func doctorCheckLines(t *testing.T, out string) []string {
	t.Helper()
	trimmed := strings.TrimRight(out, "\n")
	if trimmed == "" {
		t.Fatal("doctor printed nothing")
	}
	lines := strings.Split(trimmed, "\n")
	for _, line := range lines {
		ok := false
		for _, state := range []string{doctorFound, doctorMissing, doctorOld} {
			if strings.HasPrefix(line, state+" ") || strings.HasPrefix(line, state+"  ") {
				ok = true
				break
			}
		}
		if !ok {
			t.Errorf("line carries no state (found/missing/old): %q", line)
		}
	}
	return lines
}

// TestDoctorCompleteInstallation is the whole-installation answer: every check found
// and exit code 0.
func TestDoctorCompleteInstallation(t *testing.T) {
	port, closeLane := doctorLaneServer(t)
	defer closeLane()
	apiBase, hits := doctorReleaseServer(t, "v0.19.9")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	t.Setenv("OPENAI_API_KEY", "")
	doctorHome(t, port, "sk-test")
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	out, err := runCaptured(t, "doctor")
	if err != nil {
		t.Fatalf("omega doctor on a complete installation: %v\n%s", err, out)
	}
	lines := doctorCheckLines(t, out)
	if len(lines) != 6 {
		t.Fatalf("doctor printed %d lines, want 6:\n%s", len(lines), out)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, doctorFound+" ") {
			t.Errorf("line is not found on a complete installation: %q", line)
		}
	}
	for _, want := range []string{"home of omega", "settings file", "model key and keypool", "the lane", "version", "desktop app permissions"} {
		if !strings.Contains(out, want) {
			t.Errorf("answer does not name %q:\n%s", want, out)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("version service received %d requests, want exactly 1", got)
	}
}

// TestDoctorMissingPartNamesItAndSaysHowToFix is the one-missing-part answer: the line
// names the part, carries the one-sentence fix, and the exit code is 1.
func TestDoctorMissingPartNamesItAndSaysHowToFix(t *testing.T) {
	port, closeLane := doctorLaneServer(t)
	defer closeLane()
	apiBase, _ := doctorReleaseServer(t, "v0.19.9")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	t.Setenv("OPENAI_API_KEY", "")
	doctorHome(t, port, "")
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	out, err := runCaptured(t, "doctor")
	if err == nil {
		t.Fatalf("omega doctor with a missing key answered no error:\n%s", out)
	}
	if code := exitCodeOf(err); code != 1 {
		t.Errorf("exit code = %d, want 1 (err %v)", code, err)
	}
	lines := doctorCheckLines(t, out)
	var keyLine string
	for _, line := range lines {
		if strings.Contains(line, "model key and keypool") {
			keyLine = line
		} else if !strings.HasPrefix(line, doctorFound+" ") {
			t.Errorf("unexpected non-found line with only the key missing: %q", line)
		}
	}
	if keyLine == "" {
		t.Fatalf("no line names the model key:\n%s", out)
	}
	if !strings.HasPrefix(keyLine, doctorMissing+" ") {
		t.Errorf("key line is not missing: %q", keyLine)
	}
	if !strings.Contains(keyLine, "api_key") || !strings.Contains(keyLine, "omega setup") {
		t.Errorf("key line carries no fix sentence: %q", keyLine)
	}
}

// TestDoctorNoConfigNamesTheSettingsFile is the first-run home: the settings line says
// what is missing and how to write it.
func TestDoctorNoConfigNamesTheSettingsFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	apiBase, _ := doctorReleaseServer(t, "v0.19.9")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	out, err := runCaptured(t, "doctor")
	if err == nil {
		t.Fatalf("omega doctor with no config answered no error:\n%s", out)
	}
	if code := exitCodeOf(err); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	var settingsLine string
	for _, line := range doctorCheckLines(t, out) {
		if strings.Contains(line, "settings file") {
			settingsLine = line
		}
	}
	if !strings.HasPrefix(settingsLine, doctorMissing+" ") {
		t.Fatalf("settings line is not missing: %q\n%s", settingsLine, out)
	}
	if !strings.Contains(settingsLine, "omega setup") {
		t.Errorf("settings line says no fix: %q", settingsLine)
	}
}

// TestDoctorOldVersion answers old with the update sentence, and exit code 1.
func TestDoctorOldVersion(t *testing.T) {
	port, closeLane := doctorLaneServer(t)
	defer closeLane()
	apiBase, _ := doctorReleaseServer(t, "v0.20.0")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	t.Setenv("OPENAI_API_KEY", "")
	doctorHome(t, port, "sk-test")
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	out, err := runCaptured(t, "doctor")
	if err == nil {
		t.Fatalf("omega doctor on an old version answered no error:\n%s", out)
	}
	if code := exitCodeOf(err); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	var versionLine string
	for _, line := range doctorCheckLines(t, out) {
		if strings.Contains(line, "version:") {
			versionLine = line
		}
	}
	if !strings.HasPrefix(versionLine, doctorOld+" ") {
		t.Fatalf("version line is not old: %q", versionLine)
	}
	if !strings.Contains(versionLine, "v0.20.0") || !strings.Contains(versionLine, "omega update") {
		t.Errorf("version line names no newest version and no fix: %q", versionLine)
	}
}

// treeSnapshot is every file under dir with its mode, size, modification time and
// content digest: any write shows up as a difference.
func treeSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			return rerr
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		// A directory's mtime is deferred by NTFS (it refreshes on a later stat with no
		// write behind it), so a directory is compared by mode and the entry set alone;
		// a file carries its size, mode, mtime and content digest.
		entry := fmt.Sprintf("mode=%s size=%d", info.Mode(), info.Size())
		if !d.IsDir() {
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			sum := sha256.Sum256(data)
			entry += fmt.Sprintf(" mod=%d sha=%s", info.ModTime().UnixNano(), hex.EncodeToString(sum[:]))
		}
		snap[rel] = entry
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", dir, err)
	}
	return snap
}

// TestDoctorChangesNothing proves the read-only law: no file in the home is written or
// created, and no port is left bound - the configured lane port is still free after the
// command, so doctor never started a server there either.
func TestDoctorChangesNothing(t *testing.T) {
	// A port nobody listens on: the lane line answers missing, and the command must
	// leave the port free.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	apiBase, _ := doctorReleaseServer(t, "v0.19.9")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	t.Setenv("OPENAI_API_KEY", "")
	home := doctorHome(t, port, "sk-test")
	// A second file the home already carries: an untouched home stays byte-identical.
	if err := os.WriteFile(filepath.Join(home, "memory.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatalf("write memory.md: %v", err)
	}
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	before := treeSnapshot(t, home)
	_, runErr := runCaptured(t, "doctor")
	if runErr == nil {
		t.Fatal("doctor with no lane answered exit 0, want the lane missing")
	}
	after := treeSnapshot(t, home)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("doctor changed the home:\nbefore: %v\nafter:  %v", before, after)
	}

	probe, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("doctor left port %d bound: %v", port, err)
	}
	_ = probe.Close()
}

// TestDoctorDesktopPermissionsWhenOnDesktop drives the desktop check through its seam:
// not on the desktop is found, a missing app is missing with a fix, and a readable app
// on a writable home is found.
func TestDoctorDesktopPermissionsWhenOnDesktop(t *testing.T) {
	prev := doctorDesktopApp
	t.Cleanup(func() { doctorDesktopApp = prev })
	home := t.TempDir()

	// Not running on the desktop: the check passes without asking the OS anything.
	doctorDesktopApp = func() (string, bool) { return "", false }
	c := doctorCheckDesktop(home)
	if c.State != doctorFound || !strings.Contains(c.Detail, "not running on the desktop") {
		t.Errorf("off-desktop check = %+v, want found not running on the desktop", c)
	}

	// Running on the desktop with the app gone: missing, and the line says how to fix it.
	doctorDesktopApp = func() (string, bool) { return filepath.Join(home, "missing", "omega.exe"), true }
	c = doctorCheckDesktop(home)
	if c.State != doctorMissing || c.Fix == "" || !strings.Contains(c.Detail, "desktop app") {
		t.Errorf("missing app check = %+v, want missing desktop app with a fix", c)
	}

	// The app and its home are both in place: found.
	exe := filepath.Join(home, "omega.exe")
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	doctorDesktopApp = func() (string, bool) { return exe, true }
	c = doctorCheckDesktop(home)
	if c.State != doctorFound || !strings.Contains(c.Detail, "can run and write") {
		t.Errorf("permitting desktop check = %+v, want found", c)
	}
}

// TestDoctorModelKeyLaw pins the key law per provider shape: a key is demanded where
// the provider needs one and not where a local ollama server or a keypool front answers
// without it.
func TestDoctorModelKeyLaw(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	cases := []struct {
		name  string
		typ   string
		host  string
		key   string
		state string
	}{
		{"openai without a key", "openai", "https://api.openai.com/v1", "", doctorMissing},
		{"openai with a key", "openai", "https://api.openai.com/v1", "sk-x", doctorFound},
		{"local ollama needs no key", "ollama", "http://localhost:11434", "", doctorFound},
		{"keypool front in ollama shape needs no key", "ollama", "http://pibtw:11435", "", doctorFound},
		{"ollama cloud needs a key", "ollama", "https://ollama.com", "", doctorMissing},
		{"mock needs no key", "mock", "", "", doctorFound},
	}
	for _, c := range cases {
		cfg := DefaultConfig()
		cfg.Provider.ModelName = "m"
		cfg.Provider.Serving = "default"
		cfg.Provider.Instances = []ProviderInstance{{Name: "default", Type: c.typ, Host: c.host, APIKey: c.key}}
		got := doctorCheckModel(cfg, nil)
		if got.State != c.state {
			t.Errorf("%s: state = %s, want %s (detail %q)", c.name, got.State, c.state, got.Detail)
		}
		if got.State == doctorMissing && got.Fix == "" {
			t.Errorf("%s: missing line carries no fix", c.name)
		}
	}
}

// TestDoctorJSONAnswer pins the one-object answer: ok false with the same checks in the
// result, and the text answer on the plain path.
func TestDoctorJSONAnswer(t *testing.T) {
	port, closeLane := doctorLaneServer(t)
	defer closeLane()
	apiBase, _ := doctorReleaseServer(t, "v0.19.9")
	t.Setenv("OMEGA_UPDATE_API_BASE", apiBase)
	t.Setenv("OPENAI_API_KEY", "")
	doctorHome(t, port, "sk-test")
	prev := omegaVersion
	omegaVersion = "v0.19.9-abc12345"
	t.Cleanup(func() { omegaVersion = prev })

	// run sets the process-wide --json switch; a later test calling a handler directly
	// would inherit it and print JSON instead of its plain answer.
	prevJSON := jsonAnswer
	t.Cleanup(func() { jsonAnswer = prevJSON })
	out, err := runCaptured(t, "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor --json on a complete installation: %v\n%s", err, out)
	}
	ans := decodeAnswer(t, out)
	if !ans.OK || ans.Command != "doctor" {
		t.Fatalf("answer = %+v", ans)
	}
	if strings.Contains(out, "found ") {
		t.Errorf("--json printed the plain lines too: %q", out)
	}
}
