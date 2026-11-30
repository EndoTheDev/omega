package mcp

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// yamlMasked is the mask as the document renders it: `*` opens a YAML alias, so the
// encoder quotes the value.
const yamlMasked = "'" + maskedValue + "'"

// serveRaw sends one whole-document request at the registered route.
func serveRaw(t *testing.T, ctx *core.Context, pattern, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	for _, rt := range ctx.ModuleRoutes {
		if rt.Pattern != pattern {
			continue
		}
		req := httptest.NewRequest(method, "/mcp/yaml", strings.NewReader(body))
		req.Header.Set("Content-Type", "text/yaml")
		w := httptest.NewRecorder()
		rt.Handler(w, req)
		return w
	}
	t.Fatalf("%s not registered on the mount", pattern)
	return nil
}

func decodeRawDocument(t *testing.T, w *httptest.ResponseRecorder) RawDocument {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("GET /mcp/yaml: %d %s", w.Code, w.Body.String())
	}
	var doc RawDocument
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	return doc
}

// TestRawDocumentRoundTrip is the settings tab's whole loop: read the file masked, edit
// the text (add an entry, keep the mask on the untouched secret), save, and read back
// what actually landed.
func TestRawDocumentRoundTrip(t *testing.T) {
	home := crudHome(t)
	srv := mockMCPServer(t, "raw-session")
	path := filepath.Join(home, "mcp.yaml")
	original := "# operator note: keep this comment\nservers:\n  - name: mock\n    url: " + srv.URL + "\n    env:\n      TOKEN: s3cret\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := mountReloadPlugin(t, NewPlugin(nil))
	doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	if !doc.Writable || doc.Path != path || doc.Source != "mcp.yaml" {
		t.Fatalf("document meta: %+v", doc)
	}
	if strings.Contains(doc.Text, "s3cret") {
		t.Fatalf("the read wire carries the secret:\n%s", doc.Text)
	}
	if !strings.Contains(doc.Text, "# operator note: keep this comment") {
		t.Fatalf("the read wire dropped the operator's comment:\n%s", doc.Text)
	}
	if !strings.Contains(doc.Text, "TOKEN: "+yamlMasked) {
		t.Fatalf("the env value is not masked:\n%s", doc.Text)
	}

	submitted := "# operator note: keep this comment\nservers:\n  - name: mock\n    url: " + srv.URL + "\n    env:\n      TOKEN: " + yamlMasked + "\n  - name: second\n    url: " + srv.URL + "\n"
	saved := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", submitted)
	if saved.Code != 200 {
		t.Fatalf("PUT /mcp/yaml: %d %s", saved.Code, saved.Body.String())
	}
	landed := readFileString(t, path)
	for _, want := range []string{"# operator note: keep this comment", "name: mock", "name: second", "TOKEN: s3cret"} {
		if !strings.Contains(landed, want) {
			t.Fatalf("the file misses %q:\n%s", want, landed)
		}
	}
	if strings.Contains(landed, yamlMasked) {
		t.Fatalf("the mask was written as the credential:\n%s", landed)
	}

	after := decodeRawDocument(t, saved)
	if strings.Contains(after.Text, "s3cret") || !strings.Contains(after.Text, "TOKEN: "+yamlMasked) {
		t.Fatalf("the save response leaks the value it kept:\n%s", after.Text)
	}

	live := decodeReport(t, serveRoute(t, ctx, "GET /mcp/servers", "GET", "/mcp/servers"))
	if len(live.Servers) != 2 {
		t.Fatalf("the reload did not pick both entries up: %+v", live.Servers)
	}
	for _, s := range live.Servers {
		if !s.Connected {
			t.Fatalf("server %s did not connect after the document save: %+v", s.Name, s)
		}
	}
}

// TestRawDocumentFirstSaveCreatesTheFile: a home with no mcp.yaml answers the empty
// document and the first save bootstraps config/mcp.yaml - the same file `omega mcp add`
// would create. The read itself writes nothing.
func TestRawDocumentFirstSaveCreatesTheFile(t *testing.T) {
	home := crudHome(t)
	srv := mockMCPServer(t, "raw-new-session")
	ctx := mountReloadPlugin(t, NewPlugin(nil))

	doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	if doc.Text != emptyServersDocument || !doc.Writable {
		t.Fatalf("an empty home answers the empty document: %+v", doc)
	}
	if want := filepath.Join(home, "config", "mcp.yaml"); doc.Path != want {
		t.Fatalf("path: got %q, want %q", doc.Path, want)
	}
	if _, err := os.Stat(doc.Path); !os.IsNotExist(err) {
		t.Fatalf("the read must not create the file: %v", err)
	}
	submitted := "servers:\n  - name: fresh\n    url: " + srv.URL + "\n"
	if w := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", submitted); w.Code != 200 {
		t.Fatalf("PUT on an empty home: %d %s", w.Code, w.Body.String())
	}
	if landed := readFileString(t, doc.Path); !strings.Contains(landed, "name: fresh") {
		t.Fatalf("the first save did not create the file:\n%s", landed)
	}
}

// TestRawSaveRefusesWhatTheLoaderCannotRead: the loader's own parse is the check, and a
// refused document leaves the file byte-identical.
func TestRawSaveRefusesWhatTheLoaderCannotRead(t *testing.T) {
	home := crudHome(t)
	path := filepath.Join(home, "mcp.yaml")
	original := "servers:\n  - name: keep\n    command: /bin/true\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := mountReloadPlugin(t, NewPlugin(nil))

	for name, body := range map[string]string{
		"servers is a scalar": "servers: 5\n",
		"not a mapping":       "- name: x\n",
		"unparseable":         "servers: [\n",
	} {
		w := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", body)
		if w.Code != 400 {
			t.Fatalf("%s: got %d %s, want 400", name, w.Code, w.Body.String())
		}
		if got := readFileString(t, path); got != original {
			t.Fatalf("%s: the refused document touched the file:\n%s", name, got)
		}
	}

	empty := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", " \n")
	if empty.Code != 400 {
		t.Fatalf("an empty document: got %d, want 400", empty.Code)
	}
}

// TestRawSaveRefusesAMaskWithNothingToKeep: a mask stands for a value on disk. When the
// file holds none, the write is refused instead of persisting the mask as the token.
func TestRawSaveRefusesAMaskWithNothingToKeep(t *testing.T) {
	home := crudHome(t)
	path := filepath.Join(home, "mcp.yaml")
	if err := os.WriteFile(path, []byte("servers: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := mountReloadPlugin(t, NewPlugin(nil))
	body := "servers:\n  - name: fresh\n    command: /bin/true\n    env:\n      TOKEN: " + yamlMasked + "\n"
	w := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", body)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "no value to keep") {
		t.Fatalf("got %d %s, want a 400 naming the unkeepable mask", w.Code, w.Body.String())
	}
	if got := readFileString(t, path); strings.Contains(got, "fresh") {
		t.Fatalf("the refused document touched the file:\n%s", got)
	}
}

// TestRawDocumentRefusesAnUnwritableSource: the env var and mcp.json are not files this
// door may write, and the read says so instead of pretending an empty file.
func TestRawDocumentRefusesAnUnwritableSource(t *testing.T) {
	home := crudHome(t)
	t.Setenv("MCP_SERVERS", `{"servers":[]}`)
	ctx := mountReloadPlugin(t, NewPlugin(nil))

	doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	if doc.Writable || !strings.Contains(doc.Reason, "MCP_SERVERS") {
		t.Fatalf("an env-sourced config must be read-only with a reason: %+v", doc)
	}
	if w := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", "servers: []\n"); w.Code != 400 {
		t.Fatalf("PUT over an env-sourced config: got %d, want 400", w.Code)
	}

	t.Setenv("MCP_SERVERS", "")
	jsonPath := filepath.Join(home, "mcp.json")
	if err := os.WriteFile(jsonPath, []byte(`{"servers":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	doc = decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	if doc.Writable || !strings.Contains(doc.Reason, "mcp.json") {
		t.Fatalf("an mcp.json config must be read-only with a reason: %+v", doc)
	}
}

// TestRawDocumentRefusesAnUnparseableFile: an unmaskable document is not returned - the
// read answers the reason and no text, so a token cannot ride out inside a broken file.
func TestRawDocumentRefusesAnUnparseableFile(t *testing.T) {
	home := crudHome(t)
	path := filepath.Join(home, "mcp.yaml")
	if err := os.WriteFile(path, []byte("servers: [\n  - name: half"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := mountReloadPlugin(t, NewPlugin(nil))
	doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	if doc.Writable || doc.Text != "" || doc.Reason == "" {
		t.Fatalf("a broken file must answer a reason and no text: %+v", doc)
	}
}

// TestRawDocumentRefusesAnUnmaskableFile: `env`/`headers` must be maps of plain values.
// Any other shape is a credential this door cannot hide, so the read answers the reason
// and no text.
func TestRawDocumentRefusesAnUnmaskableFile(t *testing.T) {
	ctx := mountReloadPlugin(t, NewPlugin(nil))
	for name, body := range map[string]string{
		"nested env value": "servers:\n  - name: a\n    command: x\n    env:\n      TOKEN:\n        deep: s3cret\n",
		"env is a string":  "servers:\n  - name: a\n    command: x\n    env: TOKEN=s3cret\n",
		"headers is a list": "servers:\n  - name: a\n    url: http://127.0.0.1:1/mcp\n    headers:\n      - Authorization: Bearer s3cret\n",
	} {
		home := crudHome(t)
		if err := os.WriteFile(filepath.Join(home, "mcp.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
		if doc.Writable || doc.Text != "" || doc.Reason == "" {
			t.Fatalf("%s: want a reason and no text, got %+v", name, doc)
		}
		if strings.Contains(doc.Reason, "s3cret") {
			t.Fatalf("%s: the reason carries the value", name)
		}
	}
}

// TestRawDocumentMasksEveryEnvAndHeaderValue pins the mask to BOTH secret maps.
func TestRawDocumentMasksEveryEnvAndHeaderValue(t *testing.T) {
	home := crudHome(t)
	path := filepath.Join(home, "mcp.yaml")
	body := "servers:\n  - name: both\n    command: /bin/true\n    env:\n      A: env-token-value\n  - name: http-one\n    url: http://127.0.0.1:1/mcp\n    headers:\n      Authorization: Bearer seam-token\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := mountReloadPlugin(t, NewPlugin(nil))
	doc := decodeRawDocument(t, serveRoute(t, ctx, "GET /mcp/yaml", "GET", "/mcp/yaml"))
	for _, secret := range []string{"env-token-value", "seam-token"} {
		if strings.Contains(doc.Text, secret) {
			t.Fatalf("the read wire carries %q:\n%s", secret, doc.Text)
		}
	}
	if strings.Count(doc.Text, maskedValue) != 2 {
		t.Fatalf("both values must stand masked:\n%s", doc.Text)
	}
}

// TestRawSaveRefusesDuplicateNames: the loader's duplicate-name law rides the PUT door -
// a submitted document with two same-name entries is 400 and the file stays identical.
func TestRawSaveRefusesDuplicateNames(t *testing.T) {
	home := crudHome(t)
	path := filepath.Join(home, "mcp.yaml")
	original := "servers:\n  - name: keep\n    command: /bin/true\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := mountReloadPlugin(t, NewPlugin(nil))
	body := "servers:\n  - name: twin\n    command: /bin/true\n  - name: twin\n    command: /bin/true\n"
	w := serveRaw(t, ctx, "PUT /mcp/yaml", "PUT", body)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "duplicate server name") {
		t.Fatalf("got %d %s, want a 400 naming the duplicate", w.Code, w.Body.String())
	}
	if got := readFileString(t, path); got != original {
		t.Fatalf("a refused document touched the file:\n%s", got)
	}
}
