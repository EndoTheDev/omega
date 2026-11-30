package mcp

// rawdoc.go: the whole-document door beside the entry CRUD. GET/PUT /mcp/yaml reads and
// writes the same mcp.yaml `omega mcp add` writes, so a tab can edit the file as text
// without a form standing between the operator and the fields.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// maxRawDocumentBytes caps the PUT body. Over the cap the request is REFUSED, never
// truncated: a YAML document cut at a key boundary still parses.
const maxRawDocumentBytes = 1 << 20

// emptyServersDocument is what a missing mcp.yaml reads as: the loader treats a missing
// file as an empty server list, so the tab starts from the same truth the bridge holds.
const emptyServersDocument = "servers: []\n"

// RawDocument is the GET/PUT /mcp/yaml body. Text is the file with every env/header
// value standing as the mask; Writable false carries the reason the door is shut
// (MCP_SERVERS, mcp.json, an unparseable file).
type RawDocument struct {
	Path     string `json:"path"`
	Source   string `json:"source"`
	Writable bool   `json:"writable"`
	Reason   string `json:"reason,omitempty"`
	Text     string `json:"text"`
}

// configSource names where the live server list comes from - the tab's caption.
func configSource() string {
	if os.Getenv("MCP_SERVERS") != "" {
		return "env"
	}
	if _, name, ok := configFile(); ok {
		return name
	}
	return "none"
}

// readRawDocument assembles the tab's view: the writable path, the source, and the
// document with its secrets masked. A locked source answers why instead of a path.
func readRawDocument() (RawDocument, error) {
	out := RawDocument{Source: configSource()}
	path, err := writableConfigFile()
	if err != nil {
		out.Reason = err.Error()
		return out, nil
	}
	out.Path = path
	out.Writable = true
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			out.Text = emptyServersDocument
			return out, nil
		}
		return out, fmt.Errorf("read %s: %w", path, err)
	}
	text, err := maskedDocument(data)
	if err != nil {
		out.Writable = false
		out.Reason = fmt.Sprintf("%s will not parse (%v) - fix it in an editor first", filepath.Base(path), err)
		return out, nil
	}
	out.Text = text
	return out, nil
}

// maskedDocument renders the file's nodes back as text - comments and key order survive -
// with every env/header value under servers replaced by the mask. An unparseable
// document, or one whose env/headers hold something this door cannot mask, is refused
// rather than returned: an unmaskable file is a leak, not a read.
func maskedDocument(data []byte) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", err
	}
	if len(doc.Content) == 0 {
		return "", fmt.Errorf("empty document")
	}
	if err := maskEntryValues(doc.Content[0]); err != nil {
		return "", err
	}
	return encodeYAML(doc.Content[0])
}

// maskEntryValues masks every non-empty env/header value in the servers list under root.
// A value that is not a scalar cannot be masked in place, so it is a refusal: the loader
// reads these maps as plain strings, and anything else is a shape this door does not
// know how to hide.
func maskEntryValues(root *yaml.Node) error {
	seq := serversSequence(root)
	if seq == nil {
		return nil
	}
	for _, item := range seq.Content {
		var refusal error
		eachEntryValue(item, func(field, key string, val *yaml.Node) {
			if refusal != nil {
				return
			}
			if val.Kind != yaml.ScalarNode {
				refusal = fmt.Errorf("%s %s is not a plain value - this door cannot mask it", field, key)
				return
			}
			if val.Value == "" {
				return
			}
			val.Value, val.Tag, val.Style = maskedValue, "!!str", 0
		})
		if refusal != nil {
			return refusal
		}
		if err := unmaskableField(item); err != nil {
			return err
		}
	}
	return nil
}

// unmaskableField refuses an env/headers key that is not a map of scalars: `env: K=V`
// carries a credential this door would otherwise ship in clear.
func unmaskableField(item *yaml.Node) error {
	if item == nil || item.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		field, body := item.Content[i], item.Content[i+1]
		if field.Kind != yaml.ScalarNode || (field.Value != "env" && field.Value != "headers") {
			continue
		}
		empty := body.Kind == yaml.ScalarNode && body.Value == ""
		if body.Kind != yaml.MappingNode && !empty {
			return fmt.Errorf("%s is not a map of values - this door cannot mask it", field.Value)
		}
	}
	return nil
}

// eachEntryValue visits every env/header value of one servers entry, scalar or not - the
// callbacks decide what a shape means.
func eachEntryValue(item *yaml.Node, visit func(field, key string, val *yaml.Node)) {
	if item == nil || item.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		field, body := item.Content[i], item.Content[i+1]
		if field.Kind != yaml.ScalarNode || (field.Value != "env" && field.Value != "headers") {
			continue
		}
		if body.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(body.Content); j += 2 {
			visit(field.Value, body.Content[j].Value, body.Content[j+1])
		}
	}
}

// settleMaskedEntryValues swaps each submitted mask back for the value the file holds
// now. A mask with nothing to keep is a refusal: the mask must never be written as the
// credential (the law POST /mcp/save and /settings/raw already hold).
func settleMaskedEntryValues(submitted, stored *yaml.Node) error {
	seq := serversSequence(submitted)
	if seq == nil {
		return nil
	}
	storedSeq := serversSequence(stored)
	for _, item := range seq.Content {
		name := entryName(item)
		var keep *yaml.Node
		if name != "" && storedSeq != nil {
			for _, old := range storedSeq.Content {
				if entryName(old) == name {
					keep = old
					break
				}
			}
		}
		var refusal error
		eachEntryValue(item, func(field, key string, val *yaml.Node) {
			if refusal != nil || val.Value != maskedValue {
				return
			}
			onDisk, ok := entryValue(keep, field, key)
			if !ok || onDisk == "" {
				refusal = fmt.Errorf("server %q: %s %s carries the read mask but the file holds no value to keep - type the real one", name, field, key)
				return
			}
			val.Value = onDisk
			val.Style = 0
		})
		if refusal != nil {
			return refusal
		}
	}
	return nil
}

func entryName(item *yaml.Node) string {
	if name, ok := entryValue(item, "", "name"); ok {
		return name
	}
	return ""
}

// entryValue reads one scalar from an entry node; field "" reads the entry's own keys.
func entryValue(item *yaml.Node, field, key string) (string, bool) {
	if item == nil || item.Kind != yaml.MappingNode {
		return "", false
	}
	if field != "" {
		for i := 0; i+1 < len(item.Content); i += 2 {
			if item.Content[i].Value != field || item.Content[i+1].Kind != yaml.MappingNode {
				continue
			}
			return entryValue(item.Content[i+1], "", key)
		}
		return "", false
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		if item.Content[i].Value != key {
			continue
		}
		val := item.Content[i+1]
		if val.Kind != yaml.ScalarNode {
			return "", false
		}
		return val.Value, true
	}
	return "", false
}

// serversSequence is the document's servers list, or nil when the key is absent or not a
// list (the loader's own parse rejects the second shape).
func serversSequence(root *yaml.Node) *yaml.Node {
	if root == nil || root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, val := root.Content[i], root.Content[i+1]
		if key.Kind == yaml.ScalarNode && key.Value == "servers" && val.Kind == yaml.SequenceNode {
			return val
		}
	}
	return nil
}

// saveRawDocument writes a submitted document whole: the loader's own parse decides
// whether it may land, masks are settled against the file on disk, and the write lands
// the canonical layout (block style, fixed field order, comments only at the header).
func saveRawDocument(path, text string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return fmt.Errorf("parse document: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("the document must be a mapping")
	}
	if _, err := parseConfig([]byte(text)); err != nil {
		return err
	}
	stored, err := storedDocument(path)
	if err != nil {
		return err
	}
	if err := settleMaskedEntryValues(doc.Content[0], stored); err != nil {
		return err
	}
	out, err := encodeYAML(doc.Content[0])
	if err != nil {
		return err
	}
	return writeDocument(path, out)
}

// storedDocument parses the file as it is now; a missing file is no stored values.
func storedDocument(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	return doc.Content[0], nil
}

// mcpFieldOrder is the fixed field order every servers entry lands in. Unknown keys
// keep their relative order behind the known ones.
var mcpFieldOrder = []string{"name", "enabled", "command", "url", "args", "env", "headers"}

// canonicalServersDocument is the one layout law every mcp.yaml write lands: block
// style, one entry per line, the fixed field order, and no comments inside an entry.
// A flow-styled or drift-ordered file self-heals on the first write.
func canonicalServersDocument(root *yaml.Node) {
	if root == nil || root.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, val := root.Content[i], root.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.Value != "servers" || val.Kind != yaml.SequenceNode {
			continue
		}
		forceBlockStyle(val)
		stripComments(val)
		for _, item := range val.Content {
			if item.Kind == yaml.MappingNode {
				orderFields(item, mcpFieldOrder)
			}
		}
	}
}

// forceBlockStyle clears the flow style from every collection in the subtree, so a
// flow-styled list re-emits as one item (and one field) per line.
func forceBlockStyle(node *yaml.Node) {
	if node == nil {
		return
	}
	if node.Kind == yaml.MappingNode || node.Kind == yaml.SequenceNode {
		node.Style = 0
	}
	for _, child := range node.Content {
		forceBlockStyle(child)
	}
}

// stripComments removes comment nodes from the subtree: in mcp.yaml comments live above
// the file's top-level keys, never inside an entry body.
func stripComments(node *yaml.Node) {
	if node == nil {
		return
	}
	node.HeadComment, node.LineComment, node.FootComment = "", "", ""
	for _, child := range node.Content {
		stripComments(child)
	}
}

// orderFields sorts one entry's key/value pairs into the canonical order.
func orderFields(entry *yaml.Node, order []string) {
	rank := make(map[string]int, len(order))
	for i, name := range order {
		rank[name] = i
	}
	type pair struct{ key, value *yaml.Node }
	pairs := make([]pair, 0, len(entry.Content)/2)
	for i := 0; i+1 < len(entry.Content); i += 2 {
		pairs = append(pairs, pair{entry.Content[i], entry.Content[i+1]})
	}
	sort.SliceStable(pairs, func(a, b int) bool {
		return fieldRank(pairs[a].key, rank) < fieldRank(pairs[b].key, rank)
	})
	entry.Content = entry.Content[:0]
	for _, p := range pairs {
		entry.Content = append(entry.Content, p.key, p.value)
	}
}

func fieldRank(key *yaml.Node, rank map[string]int) int {
	if key.Kind == yaml.ScalarNode {
		if r, ok := rank[key.Value]; ok {
			return r
		}
	}
	return len(rank)
}

// marshalServersDocument is the structured writer's marshal: the layout law runs first,
// then the document lands as YAML.
func marshalServersDocument(doc *yaml.Node) ([]byte, error) {
	canonicalServersDocument(documentBody(doc))
	return yaml.Marshal(doc)
}

func documentBody(doc *yaml.Node) *yaml.Node {
	if doc != nil && doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
		return doc.Content[0]
	}
	return doc
}

// encodeYAML renders a document node at the file's own two-space nesting.
func encodeYAML(root *yaml.Node) (string, error) {
	canonicalServersDocument(root)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", fmt.Errorf("encode document: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("encode document: %w", err)
	}
	return buf.String(), nil
}

// writeDocument replaces the file atomically: a crash mid-write never truncates the live
// mcp.yaml. The mode is preserved so a tight file stays tight.
func writeDocument(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode()
	}
	tmp := path + ".omega-raw.tmp"
	if err := os.WriteFile(tmp, []byte(text), mode); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// handleRawDocument serves GET /mcp/yaml.
func (p *Plugin) handleRawDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := readRawDocument()
	if err != nil {
		http.Error(w, "mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeRawDocument(w, doc)
}

// handleRawSave serves PUT /mcp/yaml: parse-check, mask settle, atomic write, bridge
// swap - then the document as the file now reads (masked), so the editor adopts what
// actually landed.
func (p *Plugin) handleRawSave(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRawDocumentBytes+1))
	if err != nil {
		http.Error(w, "mcp config: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(body) > maxRawDocumentBytes {
		http.Error(w, fmt.Sprintf("mcp config: document exceeds %d bytes", maxRawDocumentBytes), http.StatusRequestEntityTooLarge)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		http.Error(w, "mcp config: the document is empty", http.StatusBadRequest)
		return
	}
	p.reloadMu.Lock()
	defer p.reloadMu.Unlock()
	path, err := writableConfigFile()
	if err != nil {
		http.Error(w, "mcp config: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := saveRawDocument(path, string(body)); err != nil {
		http.Error(w, "mcp config: "+err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := p.reloadLocked(); err != nil {
		http.Error(w, "mcp config: reload: "+err.Error(), http.StatusInternalServerError)
		return
	}
	doc, err := readRawDocument()
	if err != nil {
		http.Error(w, "mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeRawDocument(w, doc)
}

func writeRawDocument(w http.ResponseWriter, doc RawDocument) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(doc)
}
