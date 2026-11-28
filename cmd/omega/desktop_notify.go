package main

// The tray's notification source: the ACTIVE instance's push channel. The desktop is a
// client of whichever instance the window shows (docs/adr/0010), so notices ride the same
// wire the dock's tab uses - the canvas topic's toast funnel - whether that instance is the
// local home or a saved remote. The tray never subscribes in process and never polls.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/EndoTheDev/omega/core"
)

// toastSink is the native surface. Tests script it; the Windows shell wraps the Wails
// notifications service. A refused toast is dropped - the record is already stored.
type toastSink interface {
	SendToast(id, title, body string) error
}

// The wire names the tray consumes: the push channel's path, the frame vocabulary, and the
// canvas panel kind the notifications capsule ships its toasts on (the same funnel the
// SPA's notification feed reads).
const (
	noticeSocketPath  = "/ws"
	noticeCanvasTopic = "canvas"
	noticeDeltaType   = "view_model_delta"
	noticeToastPanel  = "toast"
)

// noticeSubscribe is the one client message: the tray holds the canvas funnel and the
// health beat, whose 5s cadence is the liveness signal the read deadline leans on.
const noticeSubscribe = `{"type":"subscribe","topics":["canvas","health"]}`

// noticeBackoffMin/Max bound the reconnect ladder: one dial per drop, never a poll. A
// healthy open resets it, so a restarted instance reconnects at once.
const (
	noticeBackoffMin = 500 * time.Millisecond
	noticeBackoffMax = 15 * time.Second
)

// noticeReadBudget is the quiet-wire budget. A half-open TCP (a wifi flap, a suspended
// laptop, a lane killed without a FIN) never errors on its own, so a wire silent past this
// budget is cut and the ladder dials again. It sits above the health topic's 5s beat, so a
// healthy wire never trips it.
const noticeReadBudget = 20 * time.Second

// noticeWriteTimeout bounds one frame write.
const noticeWriteTimeout = 10 * time.Second

// noticeOriginCheck is how often a live session re-reads the active origin. It reads the
// host's own value - no network - so a switch is noticed within the second instead of
// waiting for the old instance to go quiet (it never does while its health beat runs).
const noticeOriginCheck = time.Second

// noticeSeenCap bounds the toast dedupe ring: the hub pushes the toast panel and the list
// panel per emit, and a republished panel must not toast twice.
const noticeSeenCap = 64

// noticeConsumer streams the active instance's canvas toasts into native toasts. It
// reconnects on a dropped wire with a bounded backoff and re-dials when the window moves to
// another saved instance; the only requests it makes are the dials themselves.
type noticeConsumer struct {
	// origin is the window's active origin, read at every dial and once a second while
	// connected: the window may switch under a healthy socket.
	origin func() string
	sink   toastSink
	dialer *websocket.Dialer

	mu   sync.Mutex
	seen map[int64]bool
	ring []int64
}

func newNoticeConsumer(origin func() string, sink toastSink) *noticeConsumer {
	return &noticeConsumer{
		origin: origin,
		sink:   sink,
		dialer: &websocket.Dialer{HandshakeTimeout: 10 * time.Second},
		seen:   map[int64]bool{},
	}
}

// Run consumes notices until ctx is cancelled.
func (c *noticeConsumer) Run(ctx context.Context) {
	backoff := noticeBackoffMin
	for {
		opened := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if opened {
			backoff = noticeBackoffMin
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if !opened && backoff < noticeBackoffMax {
			if backoff *= 2; backoff > noticeBackoffMax {
				backoff = noticeBackoffMax
			}
		}
	}
}

// session is one connection's lifetime: true when the socket opened, which is what resets
// the ladder - a dial that never answered climbs it instead.
func (c *noticeConsumer) session(ctx context.Context) bool {
	origin := activeOrigin(c.origin)
	target := noticeSocketURL(origin)
	if target == "" {
		return false
	}
	conn, _, err := c.dialer.DialContext(ctx, target, nil)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(noticeWriteTimeout))
	if err := conn.WriteMessage(websocket.TextMessage, []byte(noticeSubscribe)); err != nil {
		return true
	}
	// A switch must not wait for the old wire to die: its health beat keeps it alive
	// forever, so the watcher closes the socket and unblocks the read.
	done := make(chan struct{})
	defer close(done)
	go watchOrigin(ctx, done, conn, origin, c.origin)
	c.read(conn)
	return true
}

// watchOrigin closes conn once ctx ends or the window leaves the origin this session
// dialed.
func watchOrigin(ctx context.Context, done <-chan struct{}, conn *websocket.Conn, dialed string, origin func() string) {
	ticker := time.NewTicker(noticeOriginCheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = conn.Close()
			return
		case <-done:
			return
		case <-ticker.C:
			if activeOrigin(origin) != dialed {
				_ = conn.Close()
				return
			}
		}
	}
}

// read decodes pushed frames until the wire ends or the read deadline cuts it. A frame
// that does not decode is skipped: one bad frame never takes the stream down.
func (c *noticeConsumer) read(conn *websocket.Conn) {
	for {
		_ = conn.SetReadDeadline(time.Now().Add(noticeReadBudget))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		c.handleFrame(raw)
	}
}

// noticeFrame is one pushed envelope, narrowed to what the tray reads.
type noticeFrame struct {
	Topic string          `json:"topic"`
	Data  json.RawMessage `json:"data"`
}

// noticeDelta is the canvas payload: one view-model delta carrying a panel descriptor.
type noticeDelta struct {
	Type  string `json:"type"`
	Panel struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	} `json:"panel"`
}

// handleFrame toasts a canvas toast panel and ignores everything else. The toast payload is
// the notify record verbatim (the panel's row is core.Notice's own JSON shape), so the tray
// reads the record, never the view model around it.
func (c *noticeConsumer) handleFrame(raw []byte) {
	var frame noticeFrame
	if err := json.Unmarshal(raw, &frame); err != nil {
		return
	}
	if frame.Topic != noticeCanvasTopic {
		return
	}
	var delta noticeDelta
	if err := json.Unmarshal(frame.Data, &delta); err != nil {
		return
	}
	if delta.Type != noticeDeltaType || delta.Panel.Kind != noticeToastPanel {
		return
	}
	var n core.Notice
	if err := json.Unmarshal(delta.Panel.Payload, &n); err != nil || n.ID <= 0 {
		return
	}
	if !c.markSeen(n.ID) {
		return
	}
	title, text := noticeToast(n)
	_ = c.sink.SendToast(noticeToastID(n), title, text)
}

// markSeen records one record id and reports whether it is new. The ring bounds the map.
func (c *noticeConsumer) markSeen(id int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen[id] {
		return false
	}
	c.seen[id] = true
	c.ring = append(c.ring, id)
	if len(c.ring) > noticeSeenCap {
		delete(c.seen, c.ring[0])
		c.ring = c.ring[1:]
	}
	return true
}

// activeOrigin reads the origin reader, normalized: the value is a window origin, never a
// request. A nil reader names no instance.
func activeOrigin(read func() string) string {
	if read == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(read()), "/")
}

// noticeSocketURL turns an instance origin into its push channel's address: http -> ws,
// https -> wss, a saved row's path prefix kept. An origin that does not parse is no address
// at all, so the ladder waits instead of dialing nonsense.
func noticeSocketURL(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss":
	default:
		return ""
	}
	if u.Scheme == "https" || u.Scheme == "wss" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + noticeSocketPath
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// noticeToast maps one record to native toast text. The title rides verbatim: the record
// is metadata, and the shell invents nothing.
func noticeToast(n core.Notice) (string, string) {
	if n.Verdict == "failed" {
		return n.Title, fmt.Sprintf("failed: %s", n.Kind)
	}
	return n.Title, fmt.Sprintf("%s - %s", n.Kind, n.Verdict)
}

// noticeToastID is the native notification's identity, derived from the record's own id
// so two notices never collapse into one toast. The native surface refuses an empty one.
func noticeToastID(n core.Notice) string {
	return fmt.Sprintf("notice-%d", n.ID)
}
