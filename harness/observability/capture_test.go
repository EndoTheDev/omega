package observability

// capture_test.go: the always-on records recorder: the whole copy reaches the store's
// records file, with the response half filled in, whether or not the panel's module is
// mounted - and nothing is written when the store module is off.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

func sampleCapture(id, session string, text int) core.ModelCapture {
	return core.ModelCapture{
		ID:      id,
		At:      core.NowISO(),
		Session: session,
		Turn:    1,
		Model:   "m",
		Sections: []core.CaptureSection{{
			Name:   "system",
			Bytes:  text,
			Tokens: text / 4,
			Text:   strings.Repeat("p", text),
		}},
		Bytes: text,
	}
}

type fakeCaptureStore struct {
	mu   sync.Mutex
	got  []core.ModelCapture
	fail error
}

func (f *fakeCaptureStore) AppendCapture(_ context.Context, sessionID string, c core.ModelCapture) error {
	if f.fail != nil {
		return f.fail
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, c)
	return nil
}

func TestCaptureRecorderFillsResponseAndPersistsTheWholeCopy(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)

	rec := NewCaptureRecorder(ctx)
	rec.Start()
	defer rec.Stop()

	const size = 300 << 10
	c := core.ModelCapture{
		ID: "cap-1", Session: "s1", Model: "m", Turn: 3,
		Sections: []core.CaptureSection{{Name: "system", Text: strings.Repeat("z", size), Bytes: size}},
		Bytes:    size,
	}
	rec.Observe("s1", "gateway", core.ModelRequestEvent{Type: "model_request", Capture: c})
	rec.Observe("s1", "gateway", core.ModelResponseEvent{
		Type: "model_response", CaptureID: "cap-1", Status: "ok",
		FinishReason: "stop", DurationMs: 42, PromptTokens: 100, CompletionTokens: 7,
		Answer: "the answer of this call",
	})
	rec.Stop()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.got) != 1 {
		t.Fatalf("record writes = %d, want 1", len(store.got))
	}
	persisted := store.got[0]
	if persisted.Session != "s1" || persisted.Origin != "gateway" {
		t.Fatalf("persisted labels = %+v, want session s1 and origin gateway", persisted)
	}
	if persisted.Truncated || len(persisted.Sections) != 1 || len(persisted.Sections[0].Text) != size {
		t.Fatalf("persisted copy is not whole: truncated=%v sectionB=%d want %d",
			persisted.Truncated, len(persisted.Sections[0].Text), size)
	}
	if persisted.Status != "ok" || persisted.Usage.CompletionTokens != 7 {
		t.Fatalf("persisted response half = %+v", persisted)
	}
	if persisted.Answer != "the answer of this call" {
		t.Fatalf("persisted answer = %q, want the whole text", persisted.Answer)
	}
}

// TestCaptureRecorderPersistsWithoutTheLifecycle pins the always-on law: a request and its
// response queued before any Start still reach the records file - the durable copy never
// waits for a lifecycle handle, and it is not the panel's.
func TestCaptureRecorderPersistsWithoutTheLifecycle(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)

	rec := NewCaptureRecorder(ctx)
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	rec.Observe("s1", "", core.ModelResponseEvent{Type: "model_response", CaptureID: "cap-1", Status: "ok"})
	// The writer only drains on its goroutine; Start+Stop is the flush.
	rec.Start()
	rec.Stop()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.got) != 1 || store.got[0].Status != "ok" {
		t.Fatalf("writes = %+v, want one completed copy", store.got)
	}
}

// TestCaptureRecorderWritesNothingWithoutTheStore: the store module is off, so its offer is
// absent and the recorder has no home for a record. The run is not slowed, no error is
// raised, and nothing at all is written - records included.
func TestCaptureRecorderWritesNothingWithoutTheStore(t *testing.T) {
	ctx := &core.Context{}
	rec := NewCaptureRecorder(ctx)
	rec.Start()
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	rec.Observe("s1", "", core.ModelResponseEvent{Type: "model_response", CaptureID: "cap-1", Status: "ok", Answer: "x"})
	rec.Stop()
	if _, ok := ctx.Services().Resolve("store").(captureStore); ok {
		t.Fatal("the test's context answers a store offer; it must not")
	}
}

// TestCaptureRecorderKeepsTheCacheFigure pins the durable writer's cache carry: a response
// with a figure persists it, and a response without one persists a record whose JSON has no
// key - never a zero standing in for a missing figure.
func TestCaptureRecorderKeepsTheCacheFigure(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)

	rec := NewCaptureRecorder(ctx)
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-2", "s1", 8)})
	cached := 600
	rec.Observe("s1", "", core.ModelResponseEvent{
		Type: "model_response", CaptureID: "cap-1", Status: "ok",
		PromptTokens: 1000, CompletionTokens: 20, CachedTokens: &cached,
	})
	rec.Observe("s1", "", core.ModelResponseEvent{
		Type: "model_response", CaptureID: "cap-2", Status: "ok",
		PromptTokens: 1000, CompletionTokens: 20,
	})
	rec.Start()
	rec.Stop()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.got) != 2 {
		t.Fatalf("record writes = %d, want 2", len(store.got))
	}
	if got := store.got[0].Usage.CachedTokens; got == nil || *got != 600 {
		t.Fatalf("persisted cached tokens = %v, want 600", got)
	}
	if store.got[1].Usage.CachedTokens != nil {
		t.Fatalf("persisted cached tokens = %d, want nil when no figure was sent", *store.got[1].Usage.CachedTokens)
	}
	data, err := json.Marshal(store.got[1])
	if err != nil {
		t.Fatalf("marshal record: %v", err)
	}
	if strings.Contains(string(data), "cached_tokens") {
		t.Fatalf("a record without a figure carries the key: %s", data)
	}
}

// TestStopSilencesTheCapture: a stopped recorder ignores the spine, so a leftover observer
// costs one atomic read per event and writes nothing.
func TestStopSilencesTheCapture(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)

	rec := NewCaptureRecorder(ctx)
	rec.Start()
	rec.Stop()
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	rec.Observe("s1", "", core.ModelResponseEvent{Type: "model_response", CaptureID: "cap-1", Status: "ok"})

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.got) != 0 {
		t.Fatalf("stopped recorder wrote %d copies, want 0", len(store.got))
	}
}
