package verdict

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// testWaitTimeout bounds every poll-until-true wait in this package's tests. It exists
// to catch a HANG, not to time correctness: a healthy condition can take seconds when
// the full suite runs packages in parallel and starves the goroutine under test.
const testWaitTimeout = 30 * time.Second

// The verdict REST face's self-check: pin the answering wire contract directly.

// vo already exists in hub_test.go - the routes tests reuse it.
func routesServer(t *testing.T) (*httptest.Server, *Hub) {
	t.Helper()
	rt := newRoutes(NewHub(nil, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("/verdicts", rt.handleVerdicts)
	mux.HandleFunc("/sessions/{id}/verdicts", rt.handleVerdicts)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, rt.hub
}

func verdictGet(t *testing.T, ts *httptest.Server, path string) map[string]any {
	t.Helper()
	r, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	if r.StatusCode >= 400 {
		t.Fatalf("GET %s status %d: %s", path, r.StatusCode, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("GET %s decode: %v (body %s)", path, err, body)
	}
	return out
}

func issueCard(t *testing.T, h *Hub, session, id string) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		_, _ = h.Ask(context.Background(), core.QuestionPrompt{
			ID: id, SessionID: session, Title: "Approve?", Options: vo("yes", "no"),
		})
		close(done)
	}()
	// wait for the card to register before the caller inspects it.
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if len(h.Pending(session)) > 0 {
			return done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("card %s did not register in session %s", id, session)
	return done
}

func TestVerdictsListEmpty(t *testing.T) {
	ts, _ := routesServer(t)
	out := verdictGet(t, ts, "/verdicts")
	if out["count"] != float64(0) {
		t.Fatalf("count = %v, want 0", out["count"])
	}
}

func TestVerdictsListPendingAndAnswer(t *testing.T) {
	ts, h := routesServer(t)
	done := issueCard(t, h, "s1", "c1")
	t.Cleanup(func() { <-done })

	one := verdictGet(t, ts, "/sessions/s1/verdicts")
	if one["count"] != float64(1) {
		t.Fatalf("per-session count = %v, want 1", one["count"])
	}
	all := verdictGet(t, ts, "/verdicts")
	if all["count"] != float64(1) {
		t.Fatalf("cross-session count = %v, want 1", all["count"])
	}

	r, err := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"option_index":1}`))
	if err != nil {
		t.Fatalf("POST answer: %v", err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("answer status = %d, want 200: %s", r.StatusCode, body)
	}
	var ans map[string]any
	if err := json.Unmarshal(body, &ans); err != nil {
		t.Fatalf("answer decode: %v", err)
	}
	if ans["verdict"] != "answer" || ans["option"] != "yes" || ans["card_id"] != "c1" {
		t.Fatalf("answer body = %v, want verdict=answer option=yes card_id=c1", ans)
	}
}

func TestVerdictsSecondAnswerReturns409(t *testing.T) {
	ts, h := routesServer(t)
	done := issueCard(t, h, "s1", "c1")
	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json", strings.NewReader(`{"option_index":1}`))
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("first answer = %d, want 200", r.StatusCode)
	}
	<-done
	// the race loser names the SAME card: settled -> 409 with the reason, never.
	r, _ = http.Post(ts.URL+"/sessions/s1/verdicts", "application/json", strings.NewReader(`{"card_id":"c1","option_index":2}`))
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("second answer = %d, want 409: %s", r.StatusCode, body)
	}
	var e map[string]any
	_ = json.Unmarshal(body, &e)
	if !strings.Contains(e["error"].(string), "already answered") {
		t.Fatalf("409 error = %v, want containing 'already answered'", e["error"])
	}
}

func TestVerdictsMultiAnswerEchoesIndexes(t *testing.T) {
	ts, h := routesServer(t)
	done := make(chan struct{})
	go func() {
		_, _ = h.Ask(context.Background(), core.QuestionPrompt{
			ID: "cm", SessionID: "s1", Title: "Pick lanes", Multi: true,
			Options: []core.QuestionOption{{Label: "Ship", Description: "merge now"}, {Label: "Hold"}, {Label: "Stop"}},
		})
		close(done)
	}()
	// wait for the card; the pending list must carry the described options and the multi.
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if len(h.Pending("s1")) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	list := verdictGet(t, ts, "/sessions/s1/verdicts")
	rows, _ := list["cards"].([]any)
	if len(rows) != 1 {
		t.Fatalf("pending cards = %v, want one", list["cards"])
	}
	card, _ := rows[0].(map[string]any)
	if card["multi"] != true {
		t.Fatalf("pending card multi = %v, want true", card["multi"])
	}
	opts, _ := card["options"].([]any)
	first, _ := opts[0].(map[string]any)
	if first["label"] != "Ship" || first["description"] != "merge now" {
		t.Fatalf("pending option 0 = %v, want label Ship description merge-now", first)
	}

	r, err := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"card_id":"cm","option_indexes":[1,3]}`))
	if err != nil {
		t.Fatalf("POST answer: %v", err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("multi answer status = %d, want 200: %s", r.StatusCode, body)
	}
	var ans map[string]any
	if err := json.Unmarshal(body, &ans); err != nil {
		t.Fatalf("answer decode: %v", err)
	}
	ixs, _ := ans["option_indexes"].([]any)
	if len(ixs) != 2 || ixs[0] != float64(1) || ixs[1] != float64(3) {
		t.Fatalf("answer indexes = %v, want [1 3]", ans["option_indexes"])
	}
	labels, _ := ans["options"].([]any)
	if len(labels) != 2 || labels[0] != "Ship" || labels[1] != "Stop" {
		t.Fatalf("answer labels = %v, want [Ship Stop]", ans["options"])
	}
	<-done
}

func TestVerdictsAnswerUnknownCard404(t *testing.T) {
	ts, h := routesServer(t)
	// no pending card in s1 at all -> answering by a ghost card id 404s
	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"card_id":"ghost","option_index":1}`))
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown card = %d, want 404: %s", r.StatusCode, body)
	}
	_ = h // hub unused beyond mount
}

func TestVerdictsInvalidBody400(t *testing.T) {
	ts, _ := routesServer(t)
	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{not json`))
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid body = %d, want 400", r.StatusCode)
	}
}

func TestVerdictsPostWithoutSession400(t *testing.T) {
	ts, _ := routesServer(t)
	r, _ := http.Post(ts.URL+"/verdicts", "application/json", strings.NewReader(`{"option_index":1}`))
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /verdicts = %d, want 400 (answering needs a session)", r.StatusCode)
	}
}

func TestVerdictsMethodNotAllowed(t *testing.T) {
	ts, _ := routesServer(t)
	r, err := http.NewRequest(http.MethodDelete, ts.URL+"/verdicts", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /verdicts = %d, want 405", resp.StatusCode)
	}
}

func gateHubCard(t *testing.T, h *Hub, session, id string) <-chan struct{} {
	t.Helper()
	return issueCardShaped(t, h, session, id, core.QuestionPrompt{
		ID: id, SessionID: session, Title: "rm -rf /tmp/scratch", Options: vo("approve", "deny"), AllowText: true,
	})
}

func issueCardShaped(t *testing.T, h *Hub, session, id string, card core.QuestionPrompt) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		_, _ = h.Ask(context.Background(), card)
		close(done)
	}()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if len(h.Pending(session)) > 0 {
			return done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("card %s did not register in session %s", id, session)
	return done
}

func TestVerdictsMessageCarriesToTheVerdict(t *testing.T) {
	ts, h := routesServer(t)
	done := gateHubCard(t, h, "s1", "c1")
	t.Cleanup(func() { <-done })

	r, err := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"card_id":"c1","option_index":2,"message":"use cp instead"}`))
	if err != nil {
		t.Fatalf("POST answer: %v", err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("message answer = %d, want 200: %s", r.StatusCode, body)
	}
	var ans map[string]any
	if err := json.Unmarshal(body, &ans); err != nil {
		t.Fatalf("answer decode: %v", err)
	}
	if ans["verdict"] != "answer" || ans["option"] != "deny" || ans["text"] != "use cp instead" {
		t.Fatalf("answer body = %v, want answer/deny with the message as text", ans)
	}
	<-done
}

func TestVerdictsEmptyMessageIsThePlainDeny(t *testing.T) {
	ts, h := routesServer(t)
	done := gateHubCard(t, h, "s1", "c1")
	t.Cleanup(func() { <-done })

	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"card_id":"c1","option_index":2}`))
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("plain deny = %d, want 200: %s", r.StatusCode, body)
	}
	var ans map[string]any
	_ = json.Unmarshal(body, &ans)
	if _, has := ans["text"]; has {
		t.Fatalf("no message in, no text out: %v", ans)
	}
	if ans["option"] != "deny" {
		t.Fatalf("plain pick = %v, want deny", ans["option"])
	}
	<-done
}

func TestVerdictsMessageCap(t *testing.T) {
	ts, h := routesServer(t)
	done := gateHubCard(t, h, "s1", "c1")
	t.Cleanup(func() { <-done })

	over := `{"card_id":"c1","message":"` + strings.Repeat("y", 2001) + `"}`
	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json", strings.NewReader(over))
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("over-cap message = %d, want 400: %s", r.StatusCode, body)
	}
	// the card is untouched - the POST died before any resolution
	if len(h.Pending("s1")) != 1 {
		t.Fatalf("a capped POST must not settle the card: %d pending", len(h.Pending("s1")))
	}
	// settle the card so the background Ask returns (a plain deny is
	// fine here - the over-cap POST never resolved anything)
	settle, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json",
		strings.NewReader(`{"card_id":"c1","option_index":2}`))
	settle.Body.Close()
	if settle.StatusCode != http.StatusOK {
		t.Fatalf("late settle = %d, want 200", settle.StatusCode)
	}
	<-done
}

// TestVerdictsListCarriesIntentFactsAndCommand: the pending card wire carries the agent's
// intent line, the command and the checked facts, so the chat card shows them.
func TestVerdictsListCarriesIntentFactsAndCommand(t *testing.T) {
	ts, h := routesServer(t)
	done := issueCardShaped(t, h, "s1", "c1", core.QuestionPrompt{
		ID: "c1", SessionID: "s1", CallID: "call-1",
		Title:   "Remove the generated build folder",
		Intent:  "Remove the generated build folder",
		Command: "rm -rf build",
		Facts:   "write - runs in /repo (inside the workspace)",
		Options: vo("approve", "deny"), AllowText: true,
	})
	t.Cleanup(func() { <-done })

	one := verdictGet(t, ts, "/sessions/s1/verdicts")
	cards, _ := one["cards"].([]any)
	if len(cards) != 1 {
		t.Fatalf("cards = %v, want one", one["cards"])
	}
	card, _ := cards[0].(map[string]any)
	for key, want := range map[string]string{
		"intent":  "Remove the generated build folder",
		"command": "rm -rf build",
		"facts":   "write - runs in /repo (inside the workspace)",
		"call_id": "call-1",
	} {
		if card[key] != want {
			t.Fatalf("wire %s = %v, want %q", key, card[key], want)
		}
	}
	r, _ := http.Post(ts.URL+"/sessions/s1/verdicts", "application/json", strings.NewReader(`{"option_index":1}`))
	r.Body.Close()
}

// TestDurableCardKeepsIntentFactsAndCommand: the hub writes the intent line, the command
// and the facts onto the durable QuestionCard row, so a card that survives a restart still
// has them (the restart lane rejoins that row).
func TestDurableCardKeepsIntentFactsAndCommand(t *testing.T) {
	st := newFakeStore()
	h := NewHub(st, nil)
	done := issueCardShaped(t, h, "s1", "c1", core.QuestionPrompt{
		ID: "c1", SessionID: "s1", CallID: "call-1",
		Title:   "Remove the generated build folder",
		Intent:  "Remove the generated build folder",
		Command: "rm -rf build",
		Facts:   "write - runs in /repo (inside the workspace)",
		Options: vo("approve", "deny"), AllowText: true,
	})
	if _, err := h.Answer("s1", "c1", core.QuestionAnswer{OptionIndex: 1, Option: "approve"}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	<-done

	var row core.QuestionCard
	for _, rec := range st.snapshot() {
		if rec.role != "verdict_card" {
			continue
		}
		msg, err := core.DecodeMessage(rec.role, rec.payload)
		if err != nil {
			t.Fatalf("decode card row: %v", err)
		}
		card, ok := msg.(core.QuestionCard)
		if !ok {
			t.Fatalf("verdict_card decoded as %T", msg)
		}
		row = card
	}
	if row.Intent != "Remove the generated build folder" || row.Command != "rm -rf build" || row.Facts != "write - runs in /repo (inside the workspace)" {
		t.Fatalf("durable row = %+v, want intent, command and facts stored", row)
	}
}
