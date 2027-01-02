package cron

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/delegate"
)

// engineStub hands a runner the engine, with a child script as the binary the engine
// starts. A fire on this runner runs through the engine, as it does when omega serves.
// The script is the fire's child: what it prints is the fire's answer, and a non-zero
// exit is the fire's failure.
//
// Each way a fire can end is a script shape here:
//   - "answer": the child prints the given text and ends well.
//   - "fail": the child prints the given text and exits 1.
//   - "hang": the child sleeps until it is killed.
func engineStub(t *testing.T, r *Runner, shape, text string) string {
	t.Helper()
	path := stubPath(t, shape, text)
	t.Setenv("OMEGA_BIN", path)
	r.starterFn = func() core.WorkerStarter { return delegate.NewDelegate() }
	return path
}

// engineStubMarked is engineStub for a child that must tell the test it started. The
// child is its own process, so it writes one line to the mark file, and the test reads it.
func engineStubMarked(t *testing.T, r *Runner, markPath string) {
	t.Helper()
	path := stubPathMarked(t, markPath)
	t.Setenv("OMEGA_BIN", path)
	r.starterFn = func() core.WorkerStarter { return delegate.NewDelegate() }
}

// engineStubMarkedNamed is engineStubMarked for a test that fires more than one job. The
// child writes the job's own prompt, which the fire hands it, so one stub tells the
// tests apart.
func engineStubMarkedNamed(t *testing.T, r *Runner, markPath string) {
	t.Helper()
	path := stubPathMarkedNamed(t, markPath)
	t.Setenv("OMEGA_BIN", path)
	r.starterFn = func() core.WorkerStarter { return delegate.NewDelegate() }
}

// stubPathMarkedNamed writes a child that writes the last word it was given to
// markPath and then sleeps until it is stopped.
func stubPathMarkedNamed(t *testing.T, markPath string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "omega-stub")
	body := "#!/bin/sh\necho \"$*\" >> \"" + markPath + "\"\nsleep 60\nexit 0\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitMarkNamed polls markPath until it holds the named line.
func waitMarkNamed(t *testing.T, markPath, name string) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(markPath); err == nil && strings.Contains(string(b), name) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the fire's child never wrote its mark for %s", name)
}

// stubPathMarked writes a child that writes a line to markPath and then sleeps until
// it is stopped.
func stubPathMarked(t *testing.T, markPath string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "omega-stub")
	body := "#!/bin/sh\necho started >> \"" + markPath + "\"\nsleep 60\nexit 0\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitMark polls markPath until it holds the started line.
func waitMark(t *testing.T, markPath string) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(markPath); err == nil && strings.Contains(string(b), "started") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the fire's child never wrote its start mark")
}

// stubPath writes the child script for one shape and returns its path.
func stubPath(t *testing.T, shape, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "omega-stub")
	var body string
	switch shape {
	case "answer":
		body = "#!/bin/sh\necho \"" + strings.ReplaceAll(text, "\"", "\\\"") + "\"\nexit 0\n"
	case "fail":
		// A failed child's words go to its error output, where the engine's report
		// reads them. A real failed run writes its reason the same way.
		body = "#!/bin/sh\necho \"" + strings.ReplaceAll(text, "\"", "\\\"") + "\" >&2\nexit 1\n"
	case "hang":
		body = "#!/bin/sh\nsleep 60\nexit 0\n"
	default:
		t.Fatalf("unknown stub shape %q", shape)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}
