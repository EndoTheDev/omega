package cron

// rawdoc.go: the whole-document door beside the job editor. GET/PUT /cron/yaml reads
// and writes the same crons.yaml `omega crons` writes, so a settings tab can edit the
// file as text without a form standing between the operator and the fields.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// maxRawDocumentBytes caps the PUT body. Over the cap the request is REFUSED, never
// truncated: a YAML document cut at a key boundary still parses.
const maxRawDocumentBytes = 1 << 20

// emptyJobsDocument is what a missing crons.yaml reads as: the loader treats a missing
// file as an empty job set, so the tab starts from the same truth the scheduler holds.
const emptyJobsDocument = "jobs: []\n"

// RawDocument is the GET/PUT /cron/yaml body. Text is the file byte-for-byte, comments
// and key order included; Writable false carries the reason the door is shut.
type RawDocument struct {
	Path     string `json:"path"`
	Source   string `json:"source"`
	Writable bool   `json:"writable"`
	Reason   string `json:"reason,omitempty"`
	Text     string `json:"text"`
}

// rawDocument assembles the tab's view: the main crons.yaml path and its text. A
// document the loader would refuse is not handed over for editing - the operator fixes
// it in an editor first, and the reason names the fault.
func (r *Runner) rawDocument() (RawDocument, error) {
	path := homeFile(r.home)
	out := RawDocument{Path: path, Source: stateFileName, Writable: true}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			out.Text = emptyJobsDocument
			return out, nil
		}
		return out, fmt.Errorf("read %s: %w", path, err)
	}
	if _, err := ParseConfig(data); err != nil {
		out.Writable = false
		out.Reason = fmt.Sprintf("%s will not parse (%v) - fix it in an editor first", stateFileName, err)
		return out, nil
	}
	out.Text = string(data)
	return out, nil
}

// writeRawDocument writes the operator's text verbatim - tmp+rename, because the file is
// hand-owned and a crash mid-write must never truncate it to zero bytes. The directory is
// created on demand: a fresh home has no config/ yet, and the first save is what
// materializes it (the structured writers' first-save law).
func writeRawDocument(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// writeRawJSON answers the tab's body shape.
func writeRawJSON(w http.ResponseWriter, doc RawDocument) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}

// handleRawDocument serves GET/PUT /cron/yaml. GET hands the document (or its refusal);
// PUT parse-checks with the loader's own law, writes, and hot-reloads the runner - a
// document the loader would reject never reaches the disk.
func (p *Plugin) handleRawDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A nil *Runner converts to a non-nil interface value (the classic Go nil trap) -
	// the guard must test the pointer.
	if p.runner == nil {
		http.Error(w, "cron yaml: no cron runner mounted", http.StatusNotImplemented)
		return
	}
	if r.Method == http.MethodGet {
		doc, err := p.runner.rawDocument()
		if err != nil {
			http.Error(w, "cron yaml: "+err.Error(), http.StatusInternalServerError)
			return
		}
		writeRawJSON(w, doc)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRawDocumentBytes+1))
	if err != nil {
		http.Error(w, "cron yaml: read body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(body) > maxRawDocumentBytes {
		http.Error(w, "cron yaml: document exceeds 1 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	text := string(body)
	// The hot-reload watcher refuses a whitespace-only file (it cannot tell a truncated
	// write from an emptied schedule), so the door refuses it too rather than land a file
	// the next reload would reject.
	if strings.TrimSpace(text) == "" {
		http.Error(w, `cron yaml: empty document - write "jobs: []" to remove every job`, http.StatusBadRequest)
		return
	}
	if _, err := ParseConfig(body); err != nil {
		http.Error(w, "cron yaml: "+err.Error(), http.StatusBadRequest)
		return
	}
	path := homeFile(p.runner.home)
	if err := writeRawDocument(path, body); err != nil {
		http.Error(w, "cron yaml: "+err.Error(), http.StatusInternalServerError)
		return
	}
	cfg, err := LoadAllConfigs(p.runner.home)
	if err != nil {
		http.Error(w, "cron yaml: saved, reload failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	p.runner.applyReload(context.Background(), cfg)
	writeRawJSON(w, RawDocument{Path: path, Source: stateFileName, Writable: true, Text: text})
}
