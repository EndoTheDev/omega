package cron

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rawDocCrons = `# the human-authored file
jobs:
  - name: daily-journal   # the owner's note rides the entry
    schedule: "0 8 * * *"
    prompt: journal
  - name: pulse
    kind: interval
    minutes: 5
    prompt: tick
`

func newRawDocPlugin(t *testing.T, mainYAML string) (*Plugin, string) {
	t.Helper()
	r, path := newSaveTestRunner(t, mainYAML)
	return &Plugin{runner: r}, path
}

func serveRawDoc(p *Plugin, method, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/cron/yaml", strings.NewReader(body))
	rec := httptest.NewRecorder()
	p.handleRawDocument(rec, req)
	return rec
}

// decodeRawDoc reads the body as the wire shape, so a JSON-escaped path compares equal.
func decodeRawDoc(t *testing.T, res *httptest.ResponseRecorder) RawDocument {
	t.Helper()
	var doc RawDocument
	if err := json.Unmarshal(res.Body.Bytes(), &doc); err != nil {
		t.Fatalf("body is not a RawDocument: %v\n%s", err, res.Body.String())
	}
	return doc
}

func TestRawDocumentReadsTheFileVerbatim(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)

	res := serveRawDoc(p, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200 (%s)", res.Code, res.Body.String())
	}
	doc := decodeRawDoc(t, res)
	if !doc.Writable {
		t.Errorf("a parseable file must be writable: %+v", doc)
	}
	if !strings.Contains(doc.Text, "# the human-authored file") ||
		!strings.Contains(doc.Text, "# the owner's note rides the entry") {
		t.Errorf("the document must carry the operator's comments:\n%s", doc.Text)
	}
	if doc.Path != path {
		t.Errorf("the caption must name the resolved file: got %q want %q", doc.Path, path)
	}
	if doc.Source != "crons.yaml" {
		t.Errorf("source = %q, want crons.yaml", doc.Source)
	}
}

func TestRawDocumentMissingFileReadsAsAnEmptyJobSet(t *testing.T) {
	p, path := newRawDocPlugin(t, "")

	res := serveRawDoc(p, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", res.Code)
	}
	if doc := decodeRawDoc(t, res); doc.Text != emptyJobsDocument {
		t.Errorf("a missing crons.yaml reads as the empty job set: %+v", doc)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the read must not create the file: %v", err)
	}
}

// TestRawDocumentFirstSaveOnABareHomeCreatesTheFile: the first-use shape - no config/
// directory at all. The read answers the empty document without touching the disk, and
// the first save is what materializes config/crons.yaml.
func TestRawDocumentFirstSaveOnABareHomeCreatesTheFile(t *testing.T) {
	home := t.TempDir()
	cfg, err := LoadAllConfigs(home)
	if err != nil {
		t.Fatal(err)
	}
	p := &Plugin{runner: NewRunner(cfg, home)}
	path := filepath.Join(home, "config", "crons.yaml")

	res := serveRawDoc(p, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200 (%s)", res.Code, res.Body.String())
	}
	if doc := decodeRawDoc(t, res); doc.Text != emptyJobsDocument {
		t.Errorf("a bare home reads as the empty job set: %+v", doc)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the read must not create the file: %v", err)
	}

	res = serveRawDoc(p, http.MethodPut, emptyJobsDocument)
	if res.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200 (%s)", res.Code, res.Body.String())
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the first save must materialize the file: %v", err)
	}
	if string(onDisk) != emptyJobsDocument {
		t.Errorf("the file holds the operator's bytes: %q", onDisk)
	}
}

func TestRawDocumentUnparseableFileIsReadOnlyWithTheReason(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)
	// the runner loads from a good file; the operator's editor then breaks it on disk
	if err := os.WriteFile(path, []byte("jobs: [\n  - half"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := serveRawDoc(p, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200 (a refusal is a body, not an error)", res.Code)
	}
	doc := decodeRawDoc(t, res)
	if doc.Writable {
		t.Errorf("an unparseable file must not be offered for editing: %+v", doc)
	}
	if !strings.Contains(doc.Reason, "will not parse") {
		t.Errorf("the refusal must name the fault: %q", doc.Reason)
	}
}

func TestRawDocumentSaveLandsVerbatimAndReloads(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)

	// the operator's own text, comments and layout included
	saved := `# a hand-written note the form would have eaten
jobs:
  - name: daily-journal
    schedule: "0 8 * * *"
    prompt: journal
  - name: pulse
    kind: interval
    minutes: 5
    prompt: tick
  - name: night-audit
    schedule: "30 2 * * *"
    prompt: audit the tree
`
	res := serveRawDoc(p, http.MethodPut, saved)
	if res.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200 (%s)", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "night-audit") {
		t.Errorf("the answer carries the text that landed:\n%s", res.Body.String())
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != saved {
		t.Errorf("the file must hold the operator's bytes verbatim:\n--- got ---\n%s\n--- want ---\n%s", onDisk, saved)
	}
	if _, ok := listingByKey(p.runner.Jobs())["night-audit"]; !ok {
		t.Errorf("the save must hot-reload the runner: %+v", listingByKey(p.runner.Jobs()))
	}
}

func TestRawDocumentSaveRefusesWhatTheLoaderWouldReject(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for name, doc := range map[string]string{
		"unknown job field": "jobs:\n  - name: bad\n    schedule: \"0 8 * * *\"\n    prompt: p\n    wat: 1\n",
		"no prompt":         "jobs:\n  - name: bad\n    schedule: \"0 8 * * *\"\n",
		"duplicate name":    "jobs:\n  - name: dup\n    schedule: \"0 8 * * *\"\n    prompt: a\n  - name: dup\n    schedule: \"0 9 * * *\"\n    prompt: b\n",
	} {
		res := serveRawDoc(p, http.MethodPut, doc)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, res.Code)
		}
		if !strings.HasPrefix(res.Body.String(), "cron yaml: ") {
			t.Errorf("%s: the refusal must name the door and the fault: %q", name, res.Body.String())
		}
	}

	// every refusal leaves the operator's file byte-identical
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("a refused save must not touch the file:\n--- after ---\n%s", after)
	}
}

func TestRawDocumentSaveRefusesAnEmptyDocument(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)

	for _, doc := range []string{"", "   \n\t\n"} {
		res := serveRawDoc(p, http.MethodPut, doc)
		if res.Code != http.StatusBadRequest {
			t.Errorf("empty document %q: status = %d, want 400", doc, res.Code)
		}
		if !strings.Contains(res.Body.String(), "jobs: []") {
			t.Errorf("the refusal must name the way to remove every job: %q", res.Body.String())
		}
	}
	if onDisk, err := os.ReadFile(path); err != nil || string(onDisk) != rawDocCrons {
		t.Errorf("an empty save must not touch the file: %v\n%s", err, onDisk)
	}
}

func TestRawDocumentSaveCapsTheBody(t *testing.T) {
	p, path := newRawDocPlugin(t, rawDocCrons)
	huge := "jobs: []\n#" + strings.Repeat("x", maxRawDocumentBytes)

	res := serveRawDoc(p, http.MethodPut, huge)
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", res.Code)
	}
	if onDisk, err := os.ReadFile(path); err != nil || string(onDisk) != rawDocCrons {
		t.Errorf("an over-cap save must not touch the file: %v", err)
	}
}

func TestRawDocumentMethodAndMountGates(t *testing.T) {
	p, _ := newRawDocPlugin(t, rawDocCrons)

	if res := serveRawDoc(p, http.MethodPost, "jobs: []"); res.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", res.Code)
	}
	res := serveRawDoc(&Plugin{}, http.MethodGet, "")
	if res.Code != http.StatusNotImplemented {
		t.Errorf("unmounted GET status = %d, want 501", res.Code)
	}
	if res := serveRawDoc(&Plugin{}, http.MethodPut, "jobs: []"); res.Code != http.StatusNotImplemented {
		t.Errorf("unmounted PUT status = %d, want 501", res.Code)
	}
}

func TestRawDocumentReadsTheConfigSubdirFile(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config", "crons.yaml"), []byte(rawDocCrons), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAllConfigs(home)
	if err != nil {
		t.Fatal(err)
	}
	p := &Plugin{runner: NewRunner(cfg, home)}

	res := serveRawDoc(p, http.MethodGet, "")
	if !strings.Contains(res.Body.String(), "# the human-authored file") {
		t.Fatalf("the door must read the config/ file the loader reads:\n%s", res.Body.String())
	}
	if res := serveRawDoc(p, http.MethodPut, "jobs: []\n"); res.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200", res.Code)
	}
	onDisk, err := os.ReadFile(filepath.Join(home, "config", "crons.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != "jobs: []\n" {
		t.Errorf("the save must land in the config/ file: %q", onDisk)
	}
}
