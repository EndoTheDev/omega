package observability

// developer_routes.go: the developer panel's three read-only reads.
//
//	GET /observability/captures?session=&limit=   the received view + the request log source
//	GET /observability/requests?session=&limit=   the last model calls, summarized
//	GET /observability/env                        the environment check
//
// All three answer from what the always-on recorder already holds: the capture ring, the
// event ring, and the live Context. Nothing here starts a run, writes config or touches a
// session. The environment check reports secret KINDS and counts only; a value never
// leaves the process through this route.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

const (
	captureLimitDefault = 20
	captureLimitMax     = CaptureRingCap
)

type capturesResponse struct {
	// Source says where the copies came from: "session" is the whole persisted copy,
	// "live" is the bounded in-memory ring.
	Source   string              `json:"source"`
	Captures []core.ModelCapture `json:"captures"`
	Returned int                 `json:"returned"`
	Buffered int                 `json:"buffered,omitempty"`
	Capacity int                 `json:"capacity,omitempty"`
	// CapacityBytes is the live per-capture text ceiling (the ruled 256 KB).
	CapacityBytes int `json:"capacity_bytes,omitempty"`
}

// handleCaptures serves GET /observability/captures. A session parameter reads the
// untruncated session-file copies; without one the live ring answers.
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
				persisted, err := st.Captures(context.Background(), session, limit)
				if err == nil {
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
	captures := rt.captures.Page(strings.TrimSpace(q.Get("session")), limit)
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
