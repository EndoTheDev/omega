package observability

// capture_test.go: the always-on capture store's bounds and its session-file handoff.

import (
	"context"
	"fmt"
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

func TestCaptureRingKeepsTheNewestSixtyFour(t *testing.T) {
	ring := NewCaptureRing(0)
	if ring.Capacity() != CaptureRingCap {
		t.Fatalf("capacity = %d, want %d", ring.Capacity(), CaptureRingCap)
	}
	for i := 0; i < CaptureRingCap+8; i++ {
		ring.Append(sampleCapture(fmt.Sprintf("cap-%03d", i), "s1", 8))
	}
	if got := ring.Len(); got != CaptureRingCap {
		t.Fatalf("len = %d, want %d", got, CaptureRingCap)
	}
	page := ring.Page("", 0)
	if len(page) != CaptureRingCap {
		t.Fatalf("page = %d, want %d", len(page), CaptureRingCap)
	}
	if page[0].ID != "cap-008" || page[len(page)-1].ID != fmt.Sprintf("cap-%03d", CaptureRingCap+7) {
		t.Fatalf("page spans %s..%s, want the newest %d", page[0].ID, page[len(page)-1].ID, CaptureRingCap)
	}
}

func TestCaptureRingBoundsTheLiveCopyAndMarksIt(t *testing.T) {
	ring := NewCaptureRing(0)
	const size = 200 << 10
	c := core.ModelCapture{
		ID: "cap-big", Session: "s1", Model: "m",
		Sections: []core.CaptureSection{
			{Name: "system", Text: strings.Repeat("a", size), Bytes: size},
			{Name: "history", Text: strings.Repeat("b", size), Bytes: size},
		},
		Bytes: 2 * size,
	}
	ring.Append(c)
	page := ring.Page("", 0)
	if len(page) != 1 {
		t.Fatalf("page = %d, want 1", len(page))
	}
	got := page[0]
	if !got.Truncated {
		t.Fatal("the live copy over the ceiling is not marked truncated")
	}
	if got.Bytes != 2*size {
		t.Fatalf("bytes = %d, want the original wire size %d", got.Bytes, 2*size)
	}
	total := 0
	for _, s := range got.Sections {
		total += len(s.Text)
		if strings.Contains(s.Text, "truncated: kept the first") && !s.Truncated {
			t.Fatalf("section %q carries the marker without the flag", s.Name)
		}
	}
	if total > CaptureLiveMax+4096 {
		t.Fatalf("live text = %d bytes, over the %d ceiling", total, CaptureLiveMax)
	}
	if !strings.Contains(got.Sections[1].Text, "truncated: kept the first") {
		t.Fatalf("the cut section has no visible marker: %q", got.Sections[1].Text[len(got.Sections[1].Text)-120:])
	}
	if got.Sections[0].Text != strings.Repeat("a", size) {
		t.Fatal("the section that fits was altered")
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

func (f *fakeCaptureStore) Captures(_ context.Context, sessionID string, limit int) ([]core.ModelCapture, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []core.ModelCapture
	for _, c := range f.got {
		if sessionID == "" || c.Session == sessionID {
			out = append(out, c)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func TestCaptureRecorderFillsResponseAndPersistsTheWholeCopy(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)

	ring := NewCaptureRing(0)
	rec := NewCaptureRecorder(ctx, ring)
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

	live := ring.Page("", 0)
	if len(live) != 1 {
		t.Fatalf("live ring = %d, want 1", len(live))
	}
	if live[0].Status != "ok" || live[0].Usage.PromptTokens != 100 || live[0].DurationMs != 42 {
		t.Fatalf("live response half = %+v, want the reported status and usage", live[0])
	}
	if live[0].Answer != "the answer of this call" {
		t.Fatalf("live answer = %q, want the text the response event carried", live[0].Answer)
	}
	if !live[0].Truncated {
		t.Fatal("the live copy over 256 KB is not marked truncated")
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.got) != 1 {
		t.Fatalf("session-file writes = %d, want 1", len(store.got))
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

// TestCaptureRingBoundsTheLiveAnswerAndMarksIt: the answer obeys the sections' ceiling.
// A live copy never cuts text without the marker, and the request half stays untouched.
func TestCaptureRingBoundsTheLiveAnswerAndMarksIt(t *testing.T) {
	ring := NewCaptureRing(0)
	ring.Append(sampleCapture("cap-1", "s1", 8))
	request := ring.Page("", 0)[0]

	long := strings.Repeat("a", CaptureLiveMax+4096)
	ring.Apply(core.ModelResponseEvent{CaptureID: "cap-1", Status: "ok", Answer: long})

	got := ring.Page("", 0)[0]
	if !got.AnswerTruncated {
		t.Fatal("the answer over the ceiling is not marked truncated")
	}
	if len(got.Answer) > CaptureLiveMax+4096 {
		t.Fatalf("live answer = %d bytes, over the %d ceiling", len(got.Answer), CaptureLiveMax)
	}
	if !strings.Contains(got.Answer, "truncated: kept the first") {
		t.Fatalf("the cut answer has no visible marker: %q", got.Answer[max(0, len(got.Answer)-120):])
	}
	// The request half is the wire: recording the answer changes no byte of it.
	if got.Bytes != request.Bytes || len(got.Sections) != len(request.Sections) {
		t.Fatalf("the answer changed the request half: bytes %d -> %d, sections %d -> %d",
			request.Bytes, got.Bytes, len(request.Sections), len(got.Sections))
	}
	for i := range got.Sections {
		if got.Sections[i].Text != request.Sections[i].Text {
			t.Fatalf("section %q changed when the answer landed", got.Sections[i].Name)
		}
	}
}

// TestCaptureRecorderRecordsWithoutTheLifecycle pins the always-on law: the ring fills
// before any Start, so a host that never arms the handles still has a dump.
func TestCaptureRecorderRecordsWithoutTheLifecycle(t *testing.T) {
	ring := NewCaptureRing(0)
	rec := NewCaptureRecorder(nil, ring)
	rec.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	if got := ring.Len(); got != 1 {
		t.Fatalf("ring = %d before Start, want 1", got)
	}
}
