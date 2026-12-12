package observability

// capture.go: the always-on model-call capture store. Two readers hang off it (the
// developer panel's "received" and "request log" views), one writer feeds it (the loop's
// two spine events), and the session file keeps the untruncated copy.
//
// Recording is ON at construction, like the event recorder: a host that never arms the
// lifecycle handles still gets the live ring. Only the session-file writer needs Start
// (it owns a goroutine; the goroutine fence forbids starting one at mount).
//
// Live bounds, by ruling: 64 captures, 256 KB of section text each. An over-budget copy is
// cut at a rune boundary and carries a visible marker; the persisted copy is whole.

import (
	"context"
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
	// captureTrackCap bounds the in-flight request/response table. One live run per
	// session, a handful of sessions: a table that outgrows this is dropping records for
	// a process that lost its stream ends, not serving a real fleet.
	captureTrackCap = 128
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

// Append stores one capture, bounding its live text first. A full ring overwrites the
// oldest slot: the newest calls always win.
func (r *CaptureRing) Append(c core.ModelCapture) {
	// Deep-copy the sections first: the pending table hands the same slice to the
	// session-file writer, and the live cut must not reach the persisted copy.
	c.Sections = append([]core.CaptureSection(nil), c.Sections...)
	boundCapture(&c)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	r.buf[r.next] = c
	r.next = (r.next + 1) % len(r.buf)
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

// CaptureRecorder subscribes to the spine as a session-attributed observer: requests are
// remembered whole for the session-file write, responses complete them, the ring holds the
// bounded live copy.
type CaptureRecorder struct {
	ring   *CaptureRing
	active atomic.Bool

	mu      sync.Mutex
	pending map[string]core.ModelCapture
	order   []string

	ctx     *core.Context
	out     chan core.ModelCapture
	quit    chan struct{}
	done    sync.WaitGroup
	started bool
}

func NewCaptureRecorder(ctx *core.Context, ring *CaptureRing) *CaptureRecorder {
	c := &CaptureRecorder{
		ring:    ring,
		pending: map[string]core.ModelCapture{},
		ctx:     ctx,
		out:     make(chan core.ModelCapture, 32),
	}
	c.active.Store(true)
	return c
}

// Start arms the session-file writer (the lifecycle Start; one goroutine, fenced here).
func (c *CaptureRecorder) Start() {
	c.mu.Lock()
	if !c.started {
		c.started = true
		c.quit = make(chan struct{})
		c.done.Add(1)
		go c.writeLoop(c.quit)
	}
	c.mu.Unlock()
	c.active.Store(true)
}

// Stop disarms recording and drains the writer. It is safe to call twice and safe to
// Start again after: each Start owns its own quit channel.
func (c *CaptureRecorder) Stop() {
	c.active.Store(false)
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	c.started = false
	quit := c.quit
	c.mu.Unlock()
	close(quit)
	c.done.Wait()
}

// Observe implements core.SessionEventObserver.
func (c *CaptureRecorder) Observe(session, origin string, ev core.Event) {
	if !c.active.Load() {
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
		c.ring.Append(capture)
		c.remember(capture)
	case core.ModelResponseEvent:
		capture, ok := c.take(e.CaptureID)
		if !ok {
			return
		}
		applyResponse(&capture, e)
		c.ring.Apply(e)
		c.persist(capture)
	}
}

func (c *CaptureRecorder) remember(capture core.ModelCapture) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.pending[capture.ID]; !exists {
		c.order = append(c.order, capture.ID)
	}
	c.pending[capture.ID] = capture
	for len(c.order) > captureTrackCap {
		drop := c.order[0]
		c.order = c.order[1:]
		delete(c.pending, drop)
	}
}

func (c *CaptureRecorder) take(id string) (core.ModelCapture, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	capture, ok := c.pending[id]
	if !ok {
		return core.ModelCapture{}, false
	}
	delete(c.pending, id)
	for i, v := range c.order {
		if v == id {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	return capture, true
}

// persist hands the whole copy to the writer without blocking the spine. A full queue
// drops the file copy; the live ring still holds the record.
func (c *CaptureRecorder) persist(capture core.ModelCapture) {
	select {
	case c.out <- capture:
	default:
	}
}

func (c *CaptureRecorder) writeLoop(quit <-chan struct{}) {
	defer c.done.Done()
	for {
		select {
		case <-quit:
			for {
				select {
				case capture := <-c.out:
					c.write(capture)
				default:
					return
				}
			}
		case capture := <-c.out:
			c.write(capture)
		}
	}
}

// captureStore is this capsule's own consumer face for the "store" offer: append one
// capture line, read them back. No core-named seam type exists for it.
type captureStore interface {
	AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error
	Captures(ctx context.Context, sessionID string, limit int) ([]core.ModelCapture, error)
}

func (c *CaptureRecorder) write(capture core.ModelCapture) {
	if c.ctx == nil || capture.Session == "" {
		return
	}
	st, ok := c.ctx.Services().Resolve("store").(captureStore)
	if !ok {
		return
	}
	// A failed write costs the durable copy, never the run; the live ring still holds it.
	_ = st.AppendCapture(context.Background(), capture.Session, capture)
}
