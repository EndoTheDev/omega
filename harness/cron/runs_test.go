package cron

// runs_test.go: the console's output viewing - a fire lands one bounded record where its
// outcome lands, the caps hold, and the two read routes refuse what the job set does not
// own.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func firedRunner(t *testing.T, home string, output string) *Runner {
	t.Helper()
	r := newTestRunner(t, home, Job{Name: "digest", Schedule: "0 8 * * *", Prompt: "p"})
	r.runTurn = func(context.Context, string, Job, string) (string, error) {
		return output, nil
	}
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	return r
}

func TestFireWritesOneRunRecord(t *testing.T) {
	home := t.TempDir()
	r := firedRunner(t, home, "the journal entry")

	runs, err := r.Runs("digest")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1 (one fire, one record)", len(runs))
	}
	row := runs[0]
	if row.Status != "ok" || row.Started == "" || row.Finished == "" {
		t.Fatalf("run row = %+v, want an ok row with both stamps", row)
	}
	detail, err := r.Run("digest", row.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if detail.Output != "the journal entry" {
		t.Fatalf("run output = %q, want the fire's final message", detail.Output)
	}
	if detail.Truncated {
		t.Fatal("a short output must not read truncated")
	}

	// the record outlives the process: a runner on the same home reads it back
	again := newTestRunner(t, home, Job{Name: "digest", Schedule: "0 8 * * *", Prompt: "p"})
	again.loadCronState()
	rows, err := again.Runs("digest")
	if err != nil {
		t.Fatalf("reloaded Runs: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != row.ID {
		t.Fatalf("reloaded runs = %+v, want the fire's own record %q", rows, row.ID)
	}
}

func TestFireRecordsTheFailure(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "broken", Schedule: "0 8 * * *", Prompt: "p"})
	r.runTurn = func(context.Context, string, Job, string) (string, error) {
		return "", errString("provider exploded")
	}
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())

	runs, err := r.Runs("broken")
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v (err %v), want one failed row", runs, err)
	}
	if runs[0].Status != "error" || !strings.Contains(runs[0].Error, "provider exploded") {
		t.Fatalf("failed row = %+v, want status error carrying the message", runs[0])
	}
	detail, err := r.Run("broken", runs[0].ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if detail.Output != "" {
		t.Fatalf("failed fire output = %q, want empty (the turn produced no final message)", detail.Output)
	}
}

func TestRunRecordsAreBounded(t *testing.T) {
	const tail = "TAIL-END"
	r := newTestRunner(t, t.TempDir(), Job{Name: "noisy", Schedule: "0 8 * * *", Prompt: "p"})
	huge := strings.Repeat("x", runOutputCap*3) + tail
	r.runTurn = func(context.Context, string, Job, string) (string, error) {
		return huge, nil
	}
	for i := 0; i < runsPerJobCap+5; i++ {
		r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	}

	runs, err := r.Runs("noisy")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != runsPerJobCap {
		t.Fatalf("runs = %d, want the per-job cap %d", len(runs), runsPerJobCap)
	}
	detail, err := r.Run("noisy", runs[0].ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(detail.Output) > runOutputCap {
		t.Fatalf("output = %d bytes, want at most %d", len(detail.Output), runOutputCap)
	}
	if !detail.Truncated {
		t.Fatal("a cut output must say it was cut")
	}
	if !strings.HasSuffix(detail.Output, tail) {
		t.Fatal("the cap keeps the output TAIL - where a failure usually is")
	}
}

func TestCronRunReadRoutes(t *testing.T) {
	r := firedRunner(t, t.TempDir(), "hello from the fire")
	p := &Plugin{runner: r}
	rows, err := r.Runs("digest")
	if err != nil || len(rows) != 1 {
		t.Fatalf("seed run: %v %+v", err, rows)
	}
	id := rows[0].ID

	list := httptest.NewRecorder()
	p.handleRuns(list, httptest.NewRequest(http.MethodGet, "/cron/runs?job=digest", nil))
	if list.Code != http.StatusOK {
		t.Fatalf("GET /cron/runs = %d (%s), want 200", list.Code, list.Body.String())
	}
	var payload runsPayload
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatalf("list decode: %v", err)
	}
	if payload.Job != "digest" || len(payload.Runs) != 1 || payload.Runs[0].ID != id {
		t.Fatalf("list payload = %+v, want the job's one row", payload)
	}

	one := httptest.NewRecorder()
	p.handleRunRecord(one, httptest.NewRequest(http.MethodGet, "/cron/run?job=digest&id="+id, nil))
	if one.Code != http.StatusOK {
		t.Fatalf("GET /cron/run = %d (%s), want 200", one.Code, one.Body.String())
	}
	var detail RunDetail
	if err := json.Unmarshal(one.Body.Bytes(), &detail); err != nil {
		t.Fatalf("detail decode: %v", err)
	}
	if detail.Job != "digest" || detail.Output != "hello from the fire" {
		t.Fatalf("detail = %+v, want the record with its output", detail)
	}

	// the refusals: an unknown job is refused in BOTH routes, never a ghost listing
	ghost := httptest.NewRecorder()
	p.handleRuns(ghost, httptest.NewRequest(http.MethodGet, "/cron/runs?job=ghost", nil))
	if ghost.Code != http.StatusNotFound {
		t.Fatalf("unknown job list = %d, want 404", ghost.Code)
	}
	ghostOne := httptest.NewRecorder()
	p.handleRunRecord(ghostOne, httptest.NewRequest(http.MethodGet, "/cron/run?job=ghost&id="+id, nil))
	if ghostOne.Code != http.StatusNotFound {
		t.Fatalf("unknown job record = %d, want 404", ghostOne.Code)
	}
	ghostRun := httptest.NewRecorder()
	p.handleRunRecord(ghostRun, httptest.NewRequest(http.MethodGet, "/cron/run?job=digest&id=ghost", nil))
	if ghostRun.Code != http.StatusNotFound {
		t.Fatalf("unknown run id = %d, want 404", ghostRun.Code)
	}
	for _, req := range []struct {
		name string
		url  string
		list bool
	}{
		{"/cron/runs without job", "/cron/runs", true},
		{"/cron/run without id", "/cron/run?job=digest", false},
	} {
		rec := httptest.NewRecorder()
		if req.list {
			p.handleRuns(rec, httptest.NewRequest(http.MethodGet, req.url, nil))
		} else {
			p.handleRunRecord(rec, httptest.NewRequest(http.MethodGet, req.url, nil))
		}
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", req.name, rec.Code)
		}
	}
	nope := httptest.NewRecorder()
	p.handleRuns(nope, httptest.NewRequest(http.MethodPost, "/cron/runs?job=digest", nil))
	if nope.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /cron/runs = %d, want 405", nope.Code)
	}
	unmounted := httptest.NewRecorder()
	(&Plugin{}).handleRuns(unmounted, httptest.NewRequest(http.MethodGet, "/cron/runs?job=digest", nil))
	if unmounted.Code != http.StatusNotImplemented {
		t.Fatalf("unmounted list = %d, want 501", unmounted.Code)
	}
}

// errString is a bare error for the fake turn (no fmt import noise in the assertions).
type errString string

func (e errString) Error() string { return string(e) }
