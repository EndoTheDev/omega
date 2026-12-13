package developer

// routes.go: the developer panel's read-only reads.
//
//	GET /developer/captures?session=&limit=   the received view + the request log source
//	GET /developer/requests?session=&limit=   the last model calls, summarized
//	GET /developer/approvals?session=&limit=  the verdict trail of one chat
//	GET /developer/env                        the environment check
//
// The captures and requests reads answer from the live ring this capsule owns; the
// approvals read answers from the verdict trail in the omega home, which the host hands
// this capsule at construction (the trust capsule owns that file, and no module imports
// another - the route reads the record by its path). Nothing here starts a run, writes
// config or touches a session. The environment check reports secret KINDS and counts only,
// and the approvals read carries no command text: a value never leaves the process through
// these routes.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

const (
	captureLimitDefault  = 20
	captureLimitMax      = CaptureRingCap
	approvalLimitDefault = 50
	approvalLimitMax     = 200
	// approvalReadWindow bounds the trail bytes one read walks (the newest window).
	approvalReadWindow = 1 << 20
)

type Routes struct {
	ctx      *core.Context
	captures *CaptureRing
	home     string
}

func newRoutes(ctx *core.Context, captures *CaptureRing, home string) *Routes {
	return &Routes{ctx: ctx, captures: captures, home: home}
}

type capturesResponse struct {
	// Source says where the copies came from: "session" is the chat's durable copy (its
	// records file, or an old session file standing in as the fallback), "live" is the
	// bounded in-memory ring.
	Source   string              `json:"source"`
	Captures []core.ModelCapture `json:"captures"`
	Returned int                 `json:"returned"`
	Buffered int                 `json:"buffered,omitempty"`
	Capacity int                 `json:"capacity,omitempty"`
	// CapacityBytes is the live per-capture text ceiling (the ruled 256 KB).
	CapacityBytes int `json:"capacity_bytes,omitempty"`
}

// handleCaptures serves GET /developer/captures. A session parameter reads the chat's
// durable records (its records file, or an old session file as the fallback) and seeds the
// ring from them - that read is the "chat opened" moment, and after a restart it is what
// puts the newest calls back in memory; without a session the live ring answers.
func (rt *Routes) handleCaptures(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	if rt.captures == nil {
		writeJSON(w, http.StatusOK, capturesResponse{Source: "live", Captures: []core.ModelCapture{}})
		return
	}
	q := r.URL.Query()
	limit := parseBounded(q.Get("limit"), captureLimitDefault, captureLimitMax)
	session := strings.TrimSpace(q.Get("session"))
	if session != "" {
		if rt.ctx != nil {
			if st, ok := rt.ctx.Services().Resolve("store").(captureStore); ok {
				// One read answers both jobs: the page (limit) and the ring seed (the whole
				// window the ring can hold).
				persisted, err := st.Captures(context.Background(), session, CaptureRingCap)
				if err == nil {
					rt.captures.Warm(session, persisted)
					persisted = newest(persisted, limit)
					if persisted == nil {
						persisted = []core.ModelCapture{}
					}
					writeJSON(w, http.StatusOK, capturesResponse{
						Source:   "session",
						Captures: persisted,
						Returned: len(persisted),
					})
					return
				}
			}
		}
		// No durable copy (no store, a deleted session): the live ring still answers.
	}
	captures := rt.captures.Page(session, limit)
	if captures == nil {
		captures = []core.ModelCapture{}
	}
	writeJSON(w, http.StatusOK, capturesResponse{
		Source:        "live",
		Captures:      captures,
		Returned:      len(captures),
		Buffered:      rt.captures.Len(),
		Capacity:      rt.captures.Capacity(),
		CapacityBytes: CaptureLiveMax,
	})
}

// warm seeds the ring from the chat's durable records before a ring-backed read, so the
// request log keeps answering after a restart instead of starting from an empty ring.
func (rt *Routes) warm(session string) {
	if session == "" || rt.captures == nil || rt.ctx == nil || rt.captures.Holds(session) {
		return
	}
	st, ok := rt.ctx.Services().Resolve("store").(captureStore)
	if !ok {
		return
	}
	records, err := st.Captures(context.Background(), session, CaptureRingCap)
	if err != nil {
		return
	}
	rt.captures.Warm(session, records)
}

// newest keeps the last limit copies of an oldest-first list.
func newest(captures []core.ModelCapture, limit int) []core.ModelCapture {
	if limit > 0 && len(captures) > limit {
		return captures[len(captures)-limit:]
	}
	return captures
}

// requestRow is one model call's request log line: what was sent, what came back, and how
// big it was. The section text is deliberately absent - the wire can be megabytes, and the
// log exists to find the call, not to read it.
type requestRow struct {
	ID           string            `json:"id"`
	At           string            `json:"at"`
	Session      string            `json:"session,omitempty"`
	Origin       string            `json:"origin,omitempty"`
	Turn         int               `json:"turn"`
	Model        string            `json:"model"`
	Status       string            `json:"status,omitempty"`
	FinishReason string            `json:"finish_reason,omitempty"`
	Error        string            `json:"error,omitempty"`
	Sections     int               `json:"sections"`
	Tools        int               `json:"tools"`
	Bytes        int               `json:"bytes"`
	DurationMs   int64             `json:"duration_ms,omitempty"`
	Usage        core.CaptureUsage `json:"usage"`
	Truncated    bool              `json:"truncated,omitempty"`
}

type requestsResponse struct {
	Requests []requestRow `json:"requests"`
	Returned int          `json:"returned"`
}

func (rt *Routes) handleRequests(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	if rt.captures == nil {
		writeJSON(w, http.StatusOK, requestsResponse{Requests: []requestRow{}})
		return
	}
	q := r.URL.Query()
	limit := parseBounded(q.Get("limit"), captureLimitDefault, captureLimitMax)
	rows := make([]requestRow, 0, limit)
	scoped := strings.TrimSpace(q.Get("session"))
	rt.warm(scoped)
	captures := rt.captures.Page(scoped, limit)
	// The log reads newest first: the last call is the one a reader wants.
	for i := len(captures) - 1; i >= 0; i-- {
		c := captures[i]
		rows = append(rows, requestRow{
			ID:           c.ID,
			At:           c.At,
			Session:      c.Session,
			Origin:       c.Origin,
			Turn:         c.Turn,
			Model:        c.Model,
			Status:       c.Status,
			FinishReason: c.FinishReason,
			Error:        c.Error,
			Sections:     len(c.Sections),
			Tools:        len(c.Tools),
			Bytes:        c.Bytes,
			DurationMs:   c.DurationMs,
			Usage:        c.Usage,
			Truncated:    c.Truncated,
		})
	}
	writeJSON(w, http.StatusOK, requestsResponse{Requests: rows, Returned: len(rows)})
}

// approvalAuditFile is the trust capsule's verdict trail in the omega home. The file is the
// boundary between the two capsules: no module imports another, so this route reads the
// record by its path.
const approvalAuditFile = "approval-decisions.jsonl"

// approvalRow is one verdict as the panel shows it: what was decided about which tool,
// by which CLASS of decider, and when. The command text is deliberately absent - the
// record can hold a secret, and the panel needs the pause, never the string.
type approvalRow struct {
	TS        string `json:"ts"`
	Mode      string `json:"mode,omitempty"`
	Origin    string `json:"origin,omitempty"`
	Session   string `json:"session,omitempty"`
	Tool      string `json:"tool"`
	Verdict   string `json:"verdict"`
	Step      string `json:"step,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
	Executed  bool   `json:"executed"`
}

type approvalsResponse struct {
	Approvals []approvalRow `json:"approvals"`
	Returned  int           `json:"returned"`
}

// approvalPath is the trail the host named at construction: the omega home.
func (rt *Routes) approvalPath() string {
	if rt.home == "" {
		return ""
	}
	return filepath.Join(rt.home, approvalAuditFile)
}

// handleApprovals serves GET /developer/approvals: the audit rows for one chat, newest
// first. The panel shows one chat, so a read with no session answers an empty trail rather
// than every chat's verdicts into whichever call is shown. A home that never gated a tool
// has no trail, which is an empty list, not an error.
func (rt *Routes) handleApprovals(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	q := r.URL.Query()
	session := strings.TrimSpace(q.Get("session"))
	if session == "" {
		writeJSON(w, http.StatusOK, approvalsResponse{Approvals: []approvalRow{}})
		return
	}
	limit := parseBounded(q.Get("limit"), approvalLimitDefault, approvalLimitMax)
	rows, err := readApprovals(rt.approvalPath(), session, limit)
	if err != nil {
		http.Error(w, "read approvals: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, approvalsResponse{Approvals: rows, Returned: len(rows)})
}

// readApprovals walks the JSONL trail backwards, keeping the newest rows that name the
// session. A torn line at the tail is skipped, never fatal: the trail is append-only and a
// killed process can leave half a record. Only the newest window is read - the record
// rotates at 4 MB and the panel wants the pauses of the chat it shows, not the archive.
func readApprovals(path, session string, limit int) ([]approvalRow, error) {
	out := []approvalRow{}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	start := int64(0)
	if info.Size() > approvalReadWindow {
		start = info.Size() - approvalReadWindow
	}
	data := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(data, start); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var row approvalRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		if row.Session != session {
			continue
		}
		if row.Tool == "" && row.Verdict == "" {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

// envModuleRow is one mounted capsule in the check: its name, its tool count and its
// commands. The module's description is not repeated here (the Modules section owns it).
type envModuleRow struct {
	Name     string   `json:"name"`
	Tools    int      `json:"tools"`
	Commands []string `json:"commands,omitempty"`
}

// envSecretRow names a secret KIND the shell can reach, and how many of it exist. A value
// never enters this struct, and the test pins the body against a planted value.
type envSecretRow struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

type envResponse struct {
	// Boundary is the directory a command of this session runs in, and BoundarySource
	// names how it was resolved ("session workspace" or "process cwd").
	Boundary       string         `json:"boundary"`
	BoundarySource string         `json:"boundary_source"`
	WorkspaceRoot  string         `json:"workspace_root"`
	Trust          string         `json:"trust,omitempty"`
	Secrets        []envSecretRow `json:"secrets"`
	Modules        []envModuleRow `json:"modules"`
	Commands       []string       `json:"commands"`
}

// trustStater is this capsule's own consumer face for the "trust" offer.
type trustStater interface {
	State(cwd string, approve, noApprove bool) string
}

// sessionWorkspaceStore is this capsule's own consumer face for the "store" offer's
// session row read: the workspace pin a run roots its tools at.
type sessionWorkspaceStore interface {
	GetSession(ctx context.Context, id string) (core.Session, error)
}

// boundaryDir resolves the directory a command of the given session runs in. A run
// roots its tools at the session's pinned workspace; a session with no pin falls through
// to a construction default this capsule cannot read, so the process cwd answers and
// BoundarySource says which one did.
func (rt *Routes) boundaryDir(ctx context.Context, session string) (dir, source string) {
	if session != "" && rt.ctx != nil {
		if st, ok := rt.ctx.Services().Resolve("store").(sessionWorkspaceStore); ok {
			if sess, err := st.GetSession(ctx, session); err == nil {
				if ws := strings.TrimSpace(sess.Workspace); ws != "" {
					return ws, "session workspace"
				}
			}
		}
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		return cwd, "process cwd"
	}
	return "", "unknown"
}

func (rt *Routes) handleEnv(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	dir, source := rt.boundaryDir(r.Context(), strings.TrimSpace(r.URL.Query().Get("session")))
	resp := envResponse{
		Boundary:       dir,
		BoundarySource: source,
		Secrets:        secretKinds(dir),
		Modules:        []envModuleRow{},
		Commands:       []string{},
	}
	if dir != "" {
		resp.WorkspaceRoot = workspaceRoot(dir)
		if rt.ctx != nil {
			if ts, ok := rt.ctx.Services().Resolve("trust").(trustStater); ok {
				resp.Trust = ts.State(dir, false, false)
			}
		}
	}
	if rt.ctx != nil {
		for _, info := range rt.ctx.Inventory() {
			row := envModuleRow{Name: info.Name, Tools: info.Tools}
			for _, name := range info.CommandNames {
				if !strings.HasPrefix(name, "/") {
					name = "/" + name
				}
				row.Commands = append(row.Commands, name)
				resp.Commands = append(resp.Commands, name)
			}
			resp.Modules = append(resp.Modules, row)
		}
	}
	sort.Slice(resp.Modules, func(i, j int) bool { return resp.Modules[i].Name < resp.Modules[j].Name })
	sort.Strings(resp.Commands)
	writeJSON(w, http.StatusOK, resp)
}

// secretKinds classifies what a spawned command would inherit: environment variable KINDS
// (by name only, never a value) and dotenv files present in the workspace. The rule is
// kinds only: the check exists so a reader knows a secret COULD leak, not to reveal it.
func secretKinds(cwd string) []envSecretRow {
	counts := map[string]int{}
	for _, kv := range os.Environ() {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		switch up := strings.ToUpper(name); {
		case strings.Contains(up, "API_KEY"), strings.Contains(up, "APIKEY"):
			counts["api key"]++
		case strings.Contains(up, "ACCESS_TOKEN"), strings.Contains(up, "AUTH_TOKEN"), strings.HasSuffix(up, "_TOKEN"):
			counts["token"]++
		case strings.Contains(up, "SECRET"):
			counts["secret"]++
		case strings.Contains(up, "PASSWORD"), strings.HasSuffix(up, "_PASS"):
			counts["password"]++
		}
	}
	if cwd != "" {
		for _, name := range []string{".env", ".env.local"} {
			if _, err := os.Stat(filepath.Join(cwd, name)); err == nil {
				counts["dotenv file"]++
			}
		}
	}
	out := make([]envSecretRow, 0, len(counts))
	for kind, n := range counts {
		out = append(out, envSecretRow{Kind: kind, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

// workspaceRoot walks up from cwd to the nearest directory holding an AGENTS.md - the
// trust unit's own boundary, computed locally so this capsule imports no other module.
func workspaceRoot(cwd string) string {
	dir := cwd
	for {
		if st, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil && !st.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// captureStore is this capsule's own consumer face for the "store" offer's capture read.
type captureStore interface {
	Captures(ctx context.Context, sessionID string, limit int) ([]core.ModelCapture, error)
}

func parseBounded(raw string, def, max int) int {
	n := def
	if raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			n = v
		}
	}
	if n < 1 {
		n = 1
	}
	if n > max {
		n = max
	}
	return n
}

func getOnly(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
