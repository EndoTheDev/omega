package api

// The shell-ring census.

import (
	"os"
	"strings"
	"testing"
)

// the census pin: production file -> its verdict.
var censusPin = map[string]string{
	"chat_panel.go":         "chat - the composer panel + the /chat turn handling",
	"runs.go":               "chat - the live run: the RunHub, detached runs, the SSE run frames + the store floor guards",
	"server.go":             "chat - the chat floor: /models, /chat, the session-existence floor (POST /sessions, /sessions/{id}), /tools, the command palette, canvas wiring",
	"server_agentrun.go":    "chat - the per-agent run config: a session owned by an agent home runs on THAT home's provider, model, system prompt and max_turns (card t_a7fab745)",
	"server_atmention.go":   "chat - the @-mention expansion on the submit path (the browser never expands; /chat does)",
	"server_attachments.go": "chat - the composer attach surface for non-image files: /attach-file writes into the session upload dir and /chat carries the typed reference (kind, name, size, path)",
	"server_canvas.go":      "canvas - the transport: GET /ui/canvas snapshot + POST /ui/actions, deltas fan out on the run streams",
	"server_commands.go":    "chat - the command palette's server surface (GET /commands + POST /commands/dispatch, the composer's slash-command face over the universal registration seam)",
	"server_context.go":     "chat - the model-switch probe (GET /sessions/{id}/context): the live context estimate of the session's active path and the context window of the model a pick would switch to",
	"server_ephemeral.go":   "chat - ephemeral sessions: the no-persist chat mode of /chat (in-memory, eph- ids, gone at restart)",
	"server_images.go":      "chat - image serving + /attach-image (chat renders images)",
	"server_instances.go":   "settings - the connection switcher's list (GET/PUT /instances): saved instances live in config.yaml, the route is the browser-safe door",
	"server_settings.go":    "settings - the third shell-ring face (GET/PUT /settings)",
	"resolved.go":           "settings - the resolved-state surface (GET /config/resolved): the effective config truth, read-only (the post-normalize pick, the masked stack, the seats, the two hashes)",
	"server_transcript.go":  "chat - the transcript serving (live + store-backed restore)",
	"sockets.go":            "chat - the push channel's fan-out (the /ws hub, the typed topic set and the broadcast hooks at the run/wake/canvas seams; card t_7624bab1) - the chat floor's live transport, retired polling",
	"server_variants.go":    "chat - message variants on the live run (regenerate/branch selection)",
	"steer.go":              "chat - the steer queue: the live turn's mid-turn input (session-held rows, the boundary drain, the 202 queue surfaces and the delete-before-delivery route)",
	"wakes.go":              "chat - the yield harness's wake path (async agent loop t_f3f953d0): settled re-entry launches through the home input path, the per-home FIFO drain, the runaway guard and boot recovery",
	"resume.go":             "chat - the restart lane: a question and an unfinished run survive a restart (the boot sweep over the durable cards + the pending-calls ledger, the resume launch from the saved wire, and the answer that runs the command the human was shown)",
}

// the cross-cutting test files. Anything else must ride a pinned production file's name
// (subject_test.go).
var censusCrossTests = map[string]string{
	"api_census_test.go":    "this census pin",
	"dep_law_test.go":       "the importability law (t_905fa502)",
	"http_helpers_test.go":  "the package's HTTP helper faces",
	"server_pure_test.go":   "pure-logic tests (the http_channel law)",
	"server_retry_test.go":  "the stream retry surfaces",
	"server_test.go":        "the handler tests (the http_channel law)",
	"server_timing_test.go": "the timing-sensitive stream tests",
	"test_helpers_test.go":  "shared test fixtures",
}

// the capsule nouns (the webui noun check's list, verdict-era).
var censusNouns = []string{
	"browser", "terminal", "notifications", "kanban",
	"cron", "skills", "mcp", "files", "memory", "trust", "verdicts",
	"store", "sessions", "agents", "insights", "provider", "compactor",
	"prompt", "delegate", "process", "datadir",
	// "observability" is the merged logging+observability capsule's name.
	"observability",
	// "developer" is the panel capsule's name.
	"developer",
}

func TestAPICensus(t *testing.T) {
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read agent/api: %v", err)
	}
	prod, tests := map[string]bool{}, map[string]bool{}
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			tests[name] = true
		} else {
			prod[name] = true
		}
	}
	if len(prod) == 0 {
		t.Fatal("agent/api walked empty - the census walk is broken")
	}

	for p := range prod {
		_, ok := censusPin[p]
		if !ok {
			t.Errorf("unpinned production file %s - agent/api is the chat/canvas/settings base: get a census verdict (docs/architecture.md) or move the file to its capsule", p)
		}
	}
	for p := range censusPin {
		if !prod[p] {
			t.Errorf("census pin names %s but the file is gone - drop the pin or restore the file", p)
		}
	}

	for tp := range tests {
		if _, ok := censusCrossTests[tp]; ok {
			continue
		}
		stem := strings.TrimSuffix(tp, "_test.go") // e.g. server_canvas
		rides := false
		for p := range prod {
			ps := strings.TrimSuffix(p, ".go")
			if stem == ps || (strings.HasPrefix(stem, ps) && len(stem) > len(ps) && stem[len(ps)] == '_') {
				rides = true
				break
			}
		}
		if !rides {
			t.Errorf("orphan test file %s - a test file in agent/api rides its production subject's name (subject_test.go); the subject moved, the test moves with it", tp)
		}
	}
	for tp := range censusCrossTests {
		if !tests[tp] {
			t.Errorf("cross-cutting census pin names %s but the file is gone", tp)
		}
	}

	for p := range prod {
		lower := strings.ToLower(p)
		for _, n := range censusNouns {
			if strings.Contains(lower, n) {
				t.Errorf("%s carries the %q noun - capsule-owned opinion files do not live here (the wave-3 census); move it to harness/<capsule>/routes.go", p, n)
			}
		}
	}
}

// The removal proof at unit level. This test checks the pin's own hygiene: no pin entry
// names a capsule noun (a moved file's verdict must leave with the file).
func TestAPICensusPinHygiene(t *testing.T) {
	for p := range censusPin {
		lower := strings.ToLower(p)
		for _, n := range censusNouns {
			if strings.Contains(lower, n) {
				t.Errorf("census pin entry %s carries the %q noun - it is a mover, not base", p, n)
			}
		}
	}
}

// harnessCapsuleGone names every production file the census says MUST NOT exist.
func TestAPICensusTombstones(t *testing.T) {
	tombstones := map[string]string{
		"server_files.go":       "t_48eeb015 - the file domain rides harness/files",
		"server_sessions.go":    "t_490fed88 - the session MANAGEMENT surface rides harness/store",
		"server_insights.go":    "t_490fed88 - GET /insights rides the store capsule",
		"server_agents.go":      "t_490fed88 - the roster rides harness/agents",
		"server_workspaces.go":  "t_b75df168 - the workspaces picker rides harness/files",
		"server_verdicts.go":    "t_b75df168 - the verdict answer surface rides harness/trust/verdict",
		"server_notify.go":      "t_b75df168 - the finished-things face rides harness/notifications",
		"server_notify_test.go": "t_b75df168 - rides its capsule",
		"server_skills.go":      "t_b75df168 - the skills content view rides harness/skills",
		"server_skills_test.go": "t_b75df168 - rides its capsule",
		"server_branch.go":      "t_490fed88 - /sessions/{id}/branch rides the store capsule",
	}
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read agent/api: %v", err)
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if why, ok := tombstones[e.Name()]; ok {
			t.Errorf("%s came back - %s", e.Name(), why)
		}
	}
}
