package developer

// capture_test.go: the panel's live ring and its spine observer.

import (
	"encoding/json"
	"fmt"
	"strings"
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

func TestCaptureRingWarmSeedsAReopenedChatOnce(t *testing.T) {
	ring := NewCaptureRing(0)
	seeded := make([]core.ModelCapture, 0, 3)
	for i := 0; i < 3; i++ {
		seeded = append(seeded, sampleCapture(fmt.Sprintf("old-%d", i), "chat-a", 8))
	}
	ring.Warm("chat-a", seeded)
	if got := ring.Len(); got != 3 {
		t.Fatalf("len = %d after a warm read, want the 3 persisted records", got)
	}
	page := ring.Page("chat-a", 0)
	if page[0].ID != "old-0" || page[2].ID != "old-2" {
		t.Fatalf("warm page = %s..%s, want the records oldest first", page[0].ID, page[2].ID)
	}

	// A call already in the ring is newer than anything on disk: re-seeding would put old
	// calls after new ones, so the second read adds nothing.
	ring.Append(sampleCapture("live-1", "chat-a", 8))
	ring.Warm("chat-a", seeded)
	if got := ring.Len(); got != 4 {
		t.Fatalf("len = %d after a second warm, want 4 (the seed must not repeat)", got)
	}
	if last := ring.Page("chat-a", 0); last[len(last)-1].ID != "live-1" {
		t.Fatalf("newest = %q, want the live call to stay newest", last[len(last)-1].ID)
	}

	// Another chat's records seed the ring too - the panel shows whichever chat is open.
	other := []core.ModelCapture{sampleCapture("b-1", "chat-b", 8), sampleCapture("b-2", "chat-b", 8)}
	ring.Warm("chat-b", other)
	if got := ring.Page("chat-b", 0); len(got) != 2 {
		t.Fatalf("chat-b warm = %d, want 2", len(got))
	}
}

func TestCaptureRingHoldsSeesTheChatInMemory(t *testing.T) {
	ring := NewCaptureRing(0)
	if ring.Holds("s1") {
		t.Fatal("an empty ring holds a chat")
	}
	if ring.Holds("") {
		t.Fatal("an empty session id names no chat")
	}
	ring.Append(sampleCapture("live-1", "s1", 8))
	if !ring.Holds("s1") {
		t.Fatal("the ring does not report the chat it just buffered")
	}
	if ring.Holds("s2") {
		t.Fatal("the ring reports a chat it never buffered")
	}
}

func TestCaptureRingWarmKeepsTheLiveCeiling(t *testing.T) {
	ring := NewCaptureRing(0)
	big := core.ModelCapture{
		ID: "cap-old-big", Session: "chat-big", Model: "m",
		Sections: []core.CaptureSection{{Name: "system", Text: strings.Repeat("z", 400<<10), Bytes: 400 << 10}},
		Bytes:    400 << 10,
	}
	ring.Warm("chat-big", []core.ModelCapture{big})
	page := ring.Page("chat-big", 0)
	if len(page) != 1 {
		t.Fatalf("warm page = %d, want 1", len(page))
	}
	if !page[0].Truncated {
		t.Fatal("a seeded copy over the live ceiling is not marked truncated")
	}
	if page[0].Bytes != 400<<10 {
		t.Fatalf("bytes = %d, want the record's own wire size", page[0].Bytes)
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

// TestCaptureObserverFillsTheRingBeforeTheLifecycle pins the armed-at-construction law:
// the ring fills before any Start, so a host that never arms the handles still has a dump.
func TestCaptureObserverFillsTheRingBeforeTheLifecycle(t *testing.T) {
	ring := NewCaptureRing(0)
	obs := newCaptureObserver(ring)
	obs.Observe("s1", "gateway", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	obs.Observe("s1", "gateway", core.ModelResponseEvent{
		Type: "model_response", CaptureID: "cap-1", Status: "ok", Answer: "the answer",
	})
	page := ring.Page("", 0)
	if len(page) != 1 {
		t.Fatalf("ring = %d before Start, want 1", len(page))
	}
	if page[0].Status != "ok" || page[0].Answer != "the answer" {
		t.Fatalf("response half = %+v, want the reported status and answer", page[0])
	}
	if page[0].Session != "s1" || page[0].Origin != "gateway" {
		t.Fatalf("labels = %+v, want the spine's session and origin", page[0])
	}
}

// TestCaptureRingKeepsTheCacheFigure pins the response half's cache carry: a response with
// a figure puts it on the ring's record, and a response without one leaves the JSON key
// absent - never a zero standing in for a missing figure.
func TestCaptureRingKeepsTheCacheFigure(t *testing.T) {
	ring := NewCaptureRing(0)
	ring.Append(sampleCapture("cap-1", "s1", 8))
	ring.Append(sampleCapture("cap-2", "s1", 8))

	cached := 600
	ring.Apply(core.ModelResponseEvent{CaptureID: "cap-1", Status: "ok", PromptTokens: 1000, CompletionTokens: 20, CachedTokens: &cached})
	ring.Apply(core.ModelResponseEvent{CaptureID: "cap-2", Status: "ok", PromptTokens: 1000, CompletionTokens: 20})

	page := ring.Page("", 0)
	if got := page[0].Usage.CachedTokens; got == nil || *got != 600 {
		t.Fatalf("cached tokens = %v, want 600 on the record", got)
	}
	if page[1].Usage.CachedTokens != nil {
		t.Fatalf("cached tokens = %d, want nil when the response carried no figure", *page[1].Usage.CachedTokens)
	}
	data, err := json.Marshal(page[1])
	if err != nil {
		t.Fatalf("marshal record: %v", err)
	}
	if strings.Contains(string(data), "cached_tokens") {
		t.Fatalf("a record without a figure carries the key: %s", data)
	}
}

// TestDisarmStopsTheFill: the lifecycle disarms a dismounted module's leftover observer.
func TestDisarmStopsTheFill(t *testing.T) {
	ring := NewCaptureRing(0)
	obs := newCaptureObserver(ring)
	obs.Disarm()
	obs.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-1", "s1", 8)})
	if got := ring.Len(); got != 0 {
		t.Fatalf("disarmed observer wrote %d captures, want 0", got)
	}
	obs.Arm()
	obs.Observe("s1", "", core.ModelRequestEvent{Type: "model_request", Capture: sampleCapture("cap-2", "s1", 8)})
	if got := ring.Len(); got != 1 {
		t.Fatalf("re-armed observer wrote %d captures, want 1", got)
	}
}
