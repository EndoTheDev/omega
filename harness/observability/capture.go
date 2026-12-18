package observability

// capture.go: the always-on durable copy of each model call. The loop hands one
// core.ModelCapture to the spine before every provider call; this recorder matches the
// response to its request and appends the whole copy to the chat's records file
// (data/records/<chat>.jsonl, the store's own layout). It is ALWAYS ON: the panel that
// reads the live ring is a separate, toggleable capsule, so a model call is on record
// whether or not that panel is mounted. With the store capsule off nothing is written, and
// that includes the records.
//
// Only the writer needs Start (it owns a goroutine; the goroutine fence forbids starting
// one at mount).

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/EndoTheDev/omega/core"
)

// captureTrackCap bounds the in-flight request/response table. One live run per session,
// a handful of sessions: a table that outgrows this is dropping records for a process
// that lost its stream ends, not serving a real fleet.
const captureTrackCap = 128

// CaptureRecorder subscribes to the spine as a session-attributed observer: requests are
// remembered whole for the session-file write, responses complete them.
type CaptureRecorder struct {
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

func NewCaptureRecorder(ctx *core.Context) *CaptureRecorder {
	c := &CaptureRecorder{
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
		c.remember(capture)
	case core.ModelResponseEvent:
		capture, ok := c.take(e.CaptureID)
		if !ok {
			return
		}
		applyResponse(&capture, e)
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
// drops the file copy; the run is never slowed down for it.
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
// model-call record to the chat's records file. No core-named seam type exists for it.
type captureStore interface {
	AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error
}

func (c *CaptureRecorder) write(capture core.ModelCapture) {
	if c.ctx == nil || capture.Session == "" {
		return
	}
	st, ok := c.ctx.Services().Resolve("store").(captureStore)
	if !ok {
		return
	}
	// A failed write costs the durable copy, never the run.
	_ = st.AppendCapture(context.Background(), capture.Session, capture)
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
