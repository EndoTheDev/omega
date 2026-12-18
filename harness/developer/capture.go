package developer

// capture.go: the panel's read source. The spine's model-call events land in a bounded
// ring the panel's "received" and "request log" views read; the durable copy is the
// observability capsule's, always on whether this module is mounted or not, and it now
// lives in the chat's own records file. Opening a chat seeds the ring from that file, so a
// restart does not empty the panel (Warm).

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/EndoTheDev/omega/core"
)

const (
	// CaptureRingCap is the live capture ring size (the ruled bound).
	CaptureRingCap = 64
	// CaptureLiveMax is the live text ceiling per capture (the ruled bound).
	CaptureLiveMax = 256 << 10
)

const captureTruncationMarker = "\n... [truncated: kept the first %d bytes of %d - the live copy is bounded at 256 KB; the session file keeps the full text]"

// CaptureRing is the bounded live capture buffer. One producer (the run's forward
// goroutine), many readers (the REST routes), hence the mutex.
type CaptureRing struct {
	mu   sync.Mutex
	buf  []core.ModelCapture
	next int
	seq  uint64
}

func NewCaptureRing(capacity int) *CaptureRing {
	if capacity <= 0 {
		capacity = CaptureRingCap
	}
	return &CaptureRing{buf: make([]core.ModelCapture, capacity)}
}

func (r *CaptureRing) Capacity() int { return len(r.buf) }

func (r *CaptureRing) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return int(min(r.seq, uint64(len(r.buf))))
}

// appendLocked stores one bounded copy. Callers hold the mutex.
func (r *CaptureRing) appendLocked(c core.ModelCapture) {
	r.seq++
	r.buf[r.next] = c
	r.next = (r.next + 1) % len(r.buf)
}

// Append stores one capture, bounding its live text first. A full ring overwrites the
// oldest slot: the newest calls always win.
func (r *CaptureRing) Append(c core.ModelCapture) {
	// Deep-copy the sections first: the session-file writer holds the same slice, and the
	// live cut must not reach the persisted copy.
	c.Sections = append([]core.CaptureSection(nil), c.Sections...)
	boundCapture(&c)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(c)
}

// Warm seeds a chat's persisted records into the ring when the chat is opened. The ring
// starts empty at boot, so without a seed the panel's ring-backed views would answer
// nothing until the next call. A session already in the ring is left alone: those copies
// are live and NEWER than any record on disk, so re-seeding would put old calls after new
// ones. Seeded copies obey the live ceiling - the records file keeps the whole text.
func (r *CaptureRing) Warm(session string, captures []core.ModelCapture) {
	if session == "" || len(captures) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.holdsLocked(session) {
		return
	}
	if len(captures) > len(r.buf) {
		captures = captures[len(captures)-len(r.buf):]
	}
	for _, c := range captures {
		c.Sections = append([]core.CaptureSection(nil), c.Sections...)
		boundCapture(&c)
		r.appendLocked(c)
	}
}

// Holds reports whether the ring already carries a copy of the session. A periodic warm
// checks it first, so a chat already in memory costs no disk read.
func (r *CaptureRing) Holds(session string) bool {
	if session == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.holdsLocked(session)
}

// holdsLocked reports whether any buffered copy names the session. Callers hold the mutex.
func (r *CaptureRing) holdsLocked(session string) bool {
	n := int(min(r.seq, uint64(len(r.buf))))
	start := (r.next - n + len(r.buf)) % len(r.buf)
	for i := 0; i < n; i++ {
		if r.buf[(start+i)%len(r.buf)].Session == session {
			return true
		}
	}
	return false
}

// Apply fills the response half of the capture with the given id. A miss is a stream that
// outlived its ring slot; nothing to update.
func (r *CaptureRing) Apply(ev core.ModelResponseEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int(min(r.seq, uint64(len(r.buf))))
	start := (r.next - n + len(r.buf)) % len(r.buf)
	for i := 0; i < n; i++ {
		idx := (start + i) % len(r.buf)
		if r.buf[idx].ID != ev.CaptureID {
			continue
		}
		applyResponse(&r.buf[idx], ev)
		// The live answer obeys the same ceiling as the sections: a reader must never read
		// a cut answer without its marker. The persisted copy keeps the whole text.
		boundAnswer(&r.buf[idx])
		return
	}
}

// Page returns up to limit captures matching the session, oldest first. An empty session
// matches every capture.
func (r *CaptureRing) Page(session string, limit int) []core.ModelCapture {
	if limit <= 0 || limit > len(r.buf) {
		limit = len(r.buf)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int(min(r.seq, uint64(len(r.buf))))
	out := make([]core.ModelCapture, 0, min(limit, n))
	start := (r.next - n + len(r.buf)) % len(r.buf)
	for i := n - 1; i >= 0 && len(out) < limit; i-- {
		c := r.buf[(start+i)%len(r.buf)]
		if session != "" && c.Session != session {
			continue
		}
		out = append(out, c)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func applyResponse(c *core.ModelCapture, ev core.ModelResponseEvent) {
	c.Status = ev.Status
	c.FinishReason = ev.FinishReason
	c.Error = ev.Error
	c.DurationMs = ev.DurationMs
	c.Usage.PromptTokens = ev.PromptTokens
	c.Usage.CompletionTokens = ev.CompletionTokens
	if ev.CachedTokens != nil {
		cached := *ev.CachedTokens
		c.Usage.CachedTokens = &cached
	}
	c.Answer = ev.Answer
}

// boundAnswer cuts a live answer to the ceiling, marker included: the same discipline the
// sections follow, so a reader always sees that text was dropped.
func boundAnswer(c *core.ModelCapture) {
	total := len(c.Answer)
	if total <= CaptureLiveMax {
		return
	}
	keep := CaptureLiveMax
	for keep > 0 && !utf8.RuneStart(c.Answer[keep]) {
		keep--
	}
	c.Answer = c.Answer[:keep] + fmt.Sprintf(captureTruncationMarker, keep, total)
	c.AnswerTruncated = true
}

// boundCapture cuts a capture's section text to the live ceiling. Sections are walked in
// order; the first one that cannot fit is cut with a marker and the rest are emptied to
// markers, so the reader always sees that SOMETHING was dropped and where.
func boundCapture(c *core.ModelCapture) {
	budget := CaptureLiveMax
	used := 0
	for i := range c.Sections {
		s := &c.Sections[i]
		total := len(s.Text)
		if used+total <= budget {
			used += total
			continue
		}
		keep := budget - used
		for keep > 0 && !utf8.RuneStart(s.Text[keep]) {
			keep--
		}
		s.Text = s.Text[:keep] + fmt.Sprintf(captureTruncationMarker, keep, total)
		s.Truncated = true
		s.Bytes = len(s.Text)
		c.Truncated = true
		used = CaptureLiveMax
	}
}

// captureObserver fills the ring from the session-attributed spine. It is armed at
// construction so a host that never runs the lifecycle handles still gets a dump, and the
// lifecycle disarms it: the Context spine carries no undo, so a dismounted module's
// leftover closure must not keep writing a ring nobody reads.
type captureObserver struct {
	ring   *CaptureRing
	active atomic.Bool
}

func newCaptureObserver(ring *CaptureRing) *captureObserver {
	o := &captureObserver{ring: ring}
	o.active.Store(true)
	return o
}

func (o *captureObserver) Arm()    { o.active.Store(true) }
func (o *captureObserver) Disarm() { o.active.Store(false) }

// Observe implements core.SessionEventObserver.
func (o *captureObserver) Observe(session, origin string, ev core.Event) {
	if !o.active.Load() {
		return
	}
	switch e := ev.(type) {
	case core.ModelRequestEvent:
		capture := e.Capture
		if capture.Session == "" {
			capture.Session = session
		}
		if capture.Origin == "" {
			capture.Origin = origin
		}
		if capture.At == "" {
			capture.At = core.NowISO()
		}
		o.ring.Append(capture)
	case core.ModelResponseEvent:
		o.ring.Apply(e)
	}
}
