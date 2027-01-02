package cron

// runs.go: the console's output viewing. A fire's material already exists at run time -
// the final assistant message and the outcome - so this file keeps it: a bounded
// per-fire record, landed where the fire's last-status record is written, and the two
// read-only routes the console lists and opens it through.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"
)

const (
	// runOutputCap is the byte budget for one fire's output TAIL. A fire that prints more
	// keeps its end - where a failure usually is - and the record says it was cut.
	runOutputCap = 8 * 1024
	// runsPerJobCap bounds the ring: the console lists the recent fires, never a ledger.
	runsPerJobCap = 20
)

// runRecord is the persisted shape: unix stamps and the capped output tail.
type runRecord struct {
	ID        string `json:"id"`
	Started   int64  `json:"started"`
	Finished  int64  `json:"finished"`
	Status    string `json:"status"` // running | ok | error | stopped
	Error     string `json:"error,omitempty"`
	Manual    bool   `json:"manual,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Output    string `json:"output,omitempty"`
}

// RunSummary is one GET /cron/runs row: everything a run row paints, never the output.
type RunSummary struct {
	ID         string `json:"id"`
	Started    string `json:"started"`  // RFC3339 local (the job row's clock)
	Finished   string `json:"finished"` // RFC3339 local
	DurationMS int64  `json:"duration_ms"`
	Status     string `json:"status"` // running | ok | error | stopped
	Error      string `json:"error,omitempty"`
	Manual     bool   `json:"manual,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// RunDetail is GET /cron/run's answer: one fire with its output.
type RunDetail struct {
	RunSummary
	Job    string `json:"job"`
	Output string `json:"output"`
}

// runsPayload is GET /cron/runs' answer: the job key the rows belong to, newest first.
type runsPayload struct {
	Job  string       `json:"job"`
	Runs []RunSummary `json:"runs"`
}

// UnknownRunError marks a run id no record of the job carries - the 404 lane, like an
// unknown job key.
type UnknownRunError struct{ Job, ID string }

func (e UnknownRunError) Error() string {
	return fmt.Sprintf("no run %q for job %q", e.ID, e.Job)
}

// Runs lists one job's recent fires, newest first. An unknown job is refused before any
// record is read: a removed job's leftovers answer 404, never a ghost listing.
func (r *Runner) Runs(key string) ([]RunSummary, error) {
	if _, ok := r.jobByKey(key); !ok {
		return nil, UnknownJobError{Key: key}
	}
	r.mu.Lock()
	records := append([]runRecord(nil), r.runs[key]...)
	r.mu.Unlock()
	out := make([]RunSummary, 0, len(records))
	for _, rec := range records {
		out = append(out, summaryOf(rec))
	}
	return out, nil
}

// Run reads one fire's record, output included.
func (r *Runner) Run(key, id string) (RunDetail, error) {
	if _, ok := r.jobByKey(key); !ok {
		return RunDetail{}, UnknownJobError{Key: key}
	}
	r.mu.Lock()
	var found *runRecord
	for i := range r.runs[key] {
		if r.runs[key][i].ID == id {
			rec := r.runs[key][i]
			found = &rec
			break
		}
	}
	r.mu.Unlock()
	if found == nil {
		return RunDetail{}, UnknownRunError{Job: key, ID: id}
	}
	return RunDetail{RunSummary: summaryOf(*found), Job: key, Output: found.Output}, nil
}

func summaryOf(rec runRecord) RunSummary {
	row := RunSummary{
		ID:        rec.ID,
		Started:   time.Unix(rec.Started, 0).Local().Format(time.RFC3339),
		Status:    rec.Status,
		Error:     rec.Error,
		Manual:    rec.Manual,
		Truncated: rec.Truncated,
	}
	// A running row has no end, so its end and its duration stay empty.
	if rec.Status != "running" {
		row.Finished = time.Unix(rec.Finished, 0).Local().Format(time.RFC3339)
		row.DurationMS = (rec.Finished - rec.Started) * 1000
	}
	return row
}

// recordRunningLocked puts a fire's row on the run list when the fire starts, with the
// running status and no end, so the run history shows the fire while it runs. The fire's
// id is made here and kept on the fire, so its finished record lands on the same row.
func (r *Runner) recordRunningLocked(job Job, f *fireRun) {
	r.runSeq++
	f.id = fmt.Sprintf("%d-%d", f.started.UnixMilli(), r.runSeq)
	rec := runRecord{
		ID:      f.id,
		Started: f.started.Unix(),
		Status:  "running",
		Manual:  f.manual,
	}
	if r.runs == nil {
		r.runs = map[string][]runRecord{}
	}
	list := append([]runRecord{rec}, r.runs[job.StateKey()]...)
	if len(list) > runsPerJobCap {
		list = list[:runsPerJobCap]
	}
	r.runs[job.StateKey()] = list
}

// recordRunLocked lands one fire's finished record. The fire's running row was put on
// the list when the fire started, so this finds it by id and fills it in: a reader
// between the two writes sees a running row, and never a missing one. The caller holds
// r.mu (finishFire lands it with the outcome).
func (r *Runner) recordRunLocked(job Job, f *fireRun) {
	rec := runRecord{
		ID:       f.id,
		Started:  f.started.Unix(),
		Finished: f.finished.Unix(),
		Status:   "ok",
		Manual:   f.manual,
	}
	if f.err != nil {
		rec.Status = "error"
		rec.Error = truncateNote(f.err)
	} else if f.stopped {
		rec.Status = "stopped"
		rec.Error = "stopped by a request"
	}
	rec.Output, rec.Truncated = tailText(f.output, runOutputCap)
	key := job.StateKey()
	if r.runs == nil {
		r.runs = map[string][]runRecord{}
	}
	// The finished record lands on the row the fire's start put on the list, found by
	// the id made there. A row the list no longer holds joins it as new.
	for i := range r.runs[key] {
		if r.runs[key][i].ID == rec.ID {
			r.runs[key][i] = rec
			return
		}
	}
	list := append([]runRecord{rec}, r.runs[key]...)
	if len(list) > runsPerJobCap {
		list = list[:runsPerJobCap]
	}
	r.runs[key] = list
}

// tailText keeps the last limit bytes of s, cut on a rune boundary so the record stays
// valid text. The second return is the truncation mark the console renders.
func tailText(s string, limit int) (string, bool) {
	if limit <= 0 || len(s) <= limit {
		return s, false
	}
	cut := len(s) - limit
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return s[cut:], true
}

// handleRuns serves GET /cron/runs?job=<key>: the job's recent fires, newest first.
func (p *Plugin) handleRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.runner == nil {
		http.Error(w, "cron runs: no cron runner mounted", http.StatusNotImplemented)
		return
	}
	job := r.URL.Query().Get("job")
	if job == "" {
		http.Error(w, "cron runs: job is required", http.StatusBadRequest)
		return
	}
	runs, err := p.runner.Runs(job)
	if err != nil {
		writeCronReadError(w, "cron runs", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(runsPayload{Job: job, Runs: runs})
}

// handleRunRecord serves GET /cron/run?job=<key>&id=<run id>: one fire's record with its
// output. POST on the same path starts a fire - one path, two verbs.
func (p *Plugin) handleRunRecord(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if p.runner == nil {
		http.Error(w, "cron run: no cron runner mounted", http.StatusNotImplemented)
		return
	}
	query := r.URL.Query()
	job, id := query.Get("job"), query.Get("id")
	if job == "" || id == "" {
		http.Error(w, "cron run: job and id are required", http.StatusBadRequest)
		return
	}
	detail, err := p.runner.Run(job, id)
	if err != nil {
		writeCronReadError(w, "cron run", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(detail)
}

// writeCronReadError maps the read routes' refusals: an unknown job or run id is 404,
// anything else the caller's fault is 400.
func writeCronReadError(w http.ResponseWriter, label string, err error) {
	var unknownJob UnknownJobError
	var unknownRun UnknownRunError
	switch {
	case errors.As(err, &unknownJob), errors.As(err, &unknownRun):
		http.Error(w, label+": "+err.Error(), http.StatusNotFound)
	default:
		http.Error(w, label+": "+err.Error(), http.StatusBadRequest)
	}
}
