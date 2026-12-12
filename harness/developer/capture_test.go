package developer

// capture_test.go: the panel's live ring and its spine observer.

import (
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
