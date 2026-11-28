package main

// desktop_notify_test.go: the tray's ws client contract. The sink is scripted everywhere;
// no native toast is ever raised by a test.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/EndoTheDev/omega/core"
)

// fakeToastSink records the toasts the consumer raised.
type fakeToastSink struct {
	mu     sync.Mutex
	toasts [][3]string
}

func (f *fakeToastSink) SendToast(id, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toasts = append(f.toasts, [3]string{id, title, body})
	return nil
}

func (f *fakeToastSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.toasts)
}

func (f *fakeToastSink) at(i int) (string, string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toasts[i][0], f.toasts[i][1], f.toasts[i][2]
}

func TestNoticeToastMapping(t *testing.T) {
	cases := []struct {
		name      string
		notice    core.Notice
		wantTitle string
		wantBody  string
	}{
		{
			name:      "ok task",
			notice:    core.Notice{Kind: "task", Title: "omega: tray card landed", Verdict: "ok"},
			wantTitle: "omega: tray card landed",
			wantBody:  "task - ok",
		},
		{
			name:      "ok cron",
			notice:    core.Notice{Kind: "cron", Title: "nightly", Verdict: "ok"},
			wantTitle: "nightly",
			wantBody:  "cron - ok",
		},
		{
			name:      "failed chat",
			notice:    core.Notice{Kind: "chat", Title: "chat 12", Verdict: "failed"},
			wantTitle: "chat 12",
			wantBody:  "failed: chat",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title, body := noticeToast(tc.notice)
			if title != tc.wantTitle {
				t.Fatalf("title = %q, want %q (the record's title rides verbatim)", title, tc.wantTitle)
			}
			if body != tc.wantBody {
				t.Fatalf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestNoticeSocketURL(t *testing.T) {
	cases := []struct{ origin, want string }{
		{"http://pibtw:8099", "ws://pibtw:8099/ws"},
		{"https://omega.example.com", "wss://omega.example.com/ws"},
		{"http://127.0.0.1:8098/", "ws://127.0.0.1:8098/ws"},
		{"http://host:8099/omega", "ws://host:8099/omega/ws"},
		{"ws://host:8099", "ws://host:8099/ws"},
		{"", ""},
		{"host:8099", ""},
		{"ftp://host:21", ""},
	}
	for _, tc := range cases {
		if got := noticeSocketURL(tc.origin); got != tc.want {
			t.Fatalf("noticeSocketURL(%q) = %q, want %q", tc.origin, got, tc.want)
		}
	}
}

// noticeServer is a push channel stand-in: it upgrades /ws, records the subscription, and
// hands each connection to the test so the test decides what the wire carries.
type noticeServer struct {
	*httptest.Server
	conns  chan *websocket.Conn
	topics chan []string
	mu     sync.Mutex
	open   []*websocket.Conn
}

func newNoticeServer(t *testing.T) *noticeServer {
	t.Helper()
	ns := &noticeServer{conns: make(chan *websocket.Conn, 16), topics: make(chan []string, 16)}
	upgrader := websocket.Upgrader{}
	ns.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != noticeSocketPath {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		ns.mu.Lock()
		ns.open = append(ns.open, conn)
		ns.mu.Unlock()
		go func() {
			_, raw, rerr := conn.ReadMessage()
			if rerr != nil {
				return
			}
			var msg struct {
				Type   string   `json:"type"`
				Topics []string `json:"topics"`
			}
			if json.Unmarshal(raw, &msg) == nil && msg.Type == "subscribe" {
				select {
				case ns.topics <- msg.Topics:
				default:
				}
			}
		}()
		select {
		case ns.conns <- conn:
		default:
			_ = conn.Close()
		}
	}))
	t.Cleanup(func() {
		ns.Close()
		ns.mu.Lock()
		defer ns.mu.Unlock()
		for _, conn := range ns.open {
			_ = conn.Close()
		}
	})
	return ns
}

// awaitConn blocks until one client connected.
func (ns *noticeServer) awaitConn(t *testing.T) *websocket.Conn {
	t.Helper()
	select {
	case conn := <-ns.conns:
		return conn
	case <-time.After(testWaitTimeout):
		t.Fatal("the consumer never dialed the push channel")
		return nil
	}
}

// awaitTopics blocks until one subscribe frame arrived.
func (ns *noticeServer) awaitTopics(t *testing.T) []string {
	t.Helper()
	select {
	case topics := <-ns.topics:
		return topics
	case <-time.After(testWaitTimeout):
		t.Fatal("the consumer never sent its subscription")
		return nil
	}
}

// toastFrame is one canvas view-model delta carrying a toast panel, the way the
// notifications capsule pushes one over the hub.
func toastFrame(t *testing.T, n core.Notice) []byte {
	t.Helper()
	payload, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("marshal notice: %v", err)
	}
	frame := map[string]any{
		"topic": "canvas",
		"data": map[string]any{
			"type": "view_model_delta",
			"panel": map[string]any{
				"id":      "toast",
				"title":   "Toast",
				"kind":    "toast",
				"payload": json.RawMessage(payload),
			},
		},
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		t.Fatalf("marshal frame: %v", err)
	}
	return raw
}

// waitToasts blocks until the sink holds n toasts, then settles: a duplicate for one frame
// would surface just after.
func waitToasts(t *testing.T, sink *fakeToastSink, n int) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for sink.count() < n {
		if time.Now().After(deadline) {
			t.Fatalf("toast count = %d, want %d", sink.count(), n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
}

func runConsumer(t *testing.T, origin func() string, sink *fakeToastSink) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		newNoticeConsumer(origin, sink).Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(testWaitTimeout):
			t.Fatal("the consumer never stopped with its context")
		}
	})
}

func TestNoticeConsumerToastsCanvasToast(t *testing.T) {
	sink := &fakeToastSink{}
	srv := newNoticeServer(t)
	runConsumer(t, func() string { return srv.URL }, sink)

	conn := srv.awaitConn(t)
	topics := srv.awaitTopics(t)
	joined := strings.Join(topics, ",")
	if !strings.Contains(joined, noticeCanvasTopic) || !strings.Contains(joined, "health") {
		t.Fatalf("subscribe topics = %v, want the canvas funnel and the health beat", topics)
	}

	notice := core.Notice{ID: 7, Kind: "task", Title: "omega: a card landed", Verdict: "ok"}
	if err := conn.WriteMessage(websocket.TextMessage, toastFrame(t, notice)); err != nil {
		t.Fatalf("write toast frame: %v", err)
	}

	waitToasts(t, sink, 1)
	if got := sink.count(); got != 1 {
		t.Fatalf("toast count = %d, want exactly 1", got)
	}
	id, title, body := sink.at(0)
	if title != notice.Title || body != "task - ok" {
		t.Fatalf("toast = %q / %q, want the pushed record", title, body)
	}
	if id != noticeToastID(notice) {
		t.Fatalf("toast id = %q, want the record's own id %q", id, noticeToastID(notice))
	}
}

// TestNoticeConsumerIgnoresOtherFrames: other topics, the list panel, an empty payload and
// an undecodable frame never raise a toast - and the toast that follows still lands.
func TestNoticeConsumerIgnoresOtherFrames(t *testing.T) {
	sink := &fakeToastSink{}
	srv := newNoticeServer(t)
	runConsumer(t, func() string { return srv.URL }, sink)
	conn := srv.awaitConn(t)

	frames := [][]byte{
		[]byte(`{"topic":"chat","session":"s1","event":"turn_end","data":{}}`),
		[]byte(`{"topic":"canvas","data":{"type":"view_model_delta","panel":{"id":"notifications","kind":"list","payload":{"unread":1,"rows":[]}}}}`),
		[]byte(`{"topic":"canvas","data":{"type":"view_model_delta","panel":{"kind":"toast"}}}`),
		[]byte(`{"topic":"canvas","data":{"type":"view_model_delta","panel":{"kind":"toast","payload":{"id":0,"title":"ghost"}}}}`),
		[]byte(`not json at all`),
	}
	for _, frame := range frames {
		if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
			t.Fatalf("write frame: %v", err)
		}
	}
	if got := sink.count(); got != 0 {
		t.Fatalf("toast count = %d, want 0 before a real toast panel", got)
	}
	notice := core.Notice{ID: 11, Kind: "cron", Title: "nightly", Verdict: "failed"}
	if err := conn.WriteMessage(websocket.TextMessage, toastFrame(t, notice)); err != nil {
		t.Fatalf("write toast frame: %v", err)
	}
	waitToasts(t, sink, 1)
	if id, title, body := sink.at(0); id != "notice-11" || title != "nightly" || body != "failed: cron" {
		t.Fatalf("toast = %q / %q / %q, want the failed cron record", id, title, body)
	}
}

// TestNoticeConsumerDeduplicatesOneNotice: a republished toast panel toasts once.
func TestNoticeConsumerDeduplicatesOneNotice(t *testing.T) {
	sink := &fakeToastSink{}
	srv := newNoticeServer(t)
	runConsumer(t, func() string { return srv.URL }, sink)
	conn := srv.awaitConn(t)

	notice := core.Notice{ID: 3, Kind: "task", Title: "same card", Verdict: "ok"}
	frame := toastFrame(t, notice)
	for i := 0; i < 2; i++ {
		if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
			t.Fatalf("write toast frame: %v", err)
		}
	}
	waitToasts(t, sink, 1)
	if got := sink.count(); got != 1 {
		t.Fatalf("toast count = %d, want 1 (one record, one toast)", got)
	}
}

// TestNoticeConsumerReconnectsAfterDrop: a wire cut by the remote comes back on its own and
// the next notice still lands - no restart, one toast.
func TestNoticeConsumerReconnectsAfterDrop(t *testing.T) {
	sink := &fakeToastSink{}
	srv := newNoticeServer(t)
	runConsumer(t, func() string { return srv.URL }, sink)

	first := srv.awaitConn(t)
	srv.awaitTopics(t)
	if err := first.Close(); err != nil {
		t.Fatalf("cut the first wire: %v", err)
	}

	second := srv.awaitConn(t)
	srv.awaitTopics(t)
	notice := core.Notice{ID: 5, Kind: "chat", Title: "chat 12", Verdict: "ok"}
	if err := second.WriteMessage(websocket.TextMessage, toastFrame(t, notice)); err != nil {
		t.Fatalf("write toast frame: %v", err)
	}
	waitToasts(t, sink, 1)
	if got := sink.count(); got != 1 {
		t.Fatalf("toast count = %d, want exactly 1 across the reconnect", got)
	}
	if id, title, _ := sink.at(0); id != "notice-5" || title != "chat 12" {
		t.Fatalf("toast = %q / %q, want the record pushed after the reconnect", id, title)
	}
}

// TestNoticeConsumerFollowsActiveOrigin: a switch re-dials the instance the window now
// shows, without waiting for the old wire (its health beat would keep it alive).
func TestNoticeConsumerFollowsActiveOrigin(t *testing.T) {
	sink := &fakeToastSink{}
	home := newNoticeServer(t)
	remote := newNoticeServer(t)

	var mu sync.Mutex
	active := home.URL
	origin := func() string {
		mu.Lock()
		defer mu.Unlock()
		return active
	}
	runConsumer(t, origin, sink)

	homeConn := home.awaitConn(t)
	home.awaitTopics(t)
	first := core.Notice{ID: 21, Kind: "task", Title: "home card", Verdict: "ok"}
	if err := homeConn.WriteMessage(websocket.TextMessage, toastFrame(t, first)); err != nil {
		t.Fatalf("write home toast: %v", err)
	}
	waitToasts(t, sink, 1)

	mu.Lock()
	active = remote.URL
	mu.Unlock()

	remoteConn := remote.awaitConn(t)
	remote.awaitTopics(t)
	second := core.Notice{ID: 22, Kind: "task", Title: "remote card", Verdict: "ok"}
	if err := remoteConn.WriteMessage(websocket.TextMessage, toastFrame(t, second)); err != nil {
		t.Fatalf("write remote toast: %v", err)
	}
	waitToasts(t, sink, 2)
	if id, title, _ := sink.at(1); id != "notice-22" || title != "remote card" {
		t.Fatalf("second toast = %q / %q, want the remote instance's record", id, title)
	}
}

// TestNoticeConsumerWithoutAnOrigin: no active origin names no instance, so nothing is
// dialed and the consumer still stops with its context.
func TestNoticeConsumerWithoutAnOrigin(t *testing.T) {
	sink := &fakeToastSink{}
	srv := newNoticeServer(t)
	runConsumer(t, func() string { return "" }, sink)
	select {
	case conn := <-srv.conns:
		t.Fatalf("dialed a push channel with no active origin (conn %v)", conn != nil)
	case <-time.After(2 * noticeBackoffMin):
	}
	if got := sink.count(); got != 0 {
		t.Fatalf("toast count = %d, want 0", got)
	}
}

// noticeEmitter is the notifications service's consumer face: the seam the capsule offers.
type noticeEmitter interface {
	Emit(core.Notice) (core.Notice, error)
}

// TestNoticeConsumerToastsARealInstanceNotice is the whole arc in one run: a real omega
// instance (the mock provider, a temp home, a real port) emits a notice through the
// notifications capsule, and the tray's consumer toasts it off that instance's push
// channel. The emit repeats on a bounded deadline because the consumer's subscription
// lands asynchronously - the assertion is the toast, not a sleep.
func TestNoticeConsumerToastsARealInstanceNotice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	port := freeDesktopPort(t)
	cfgPath := desktopTestConfig(t, port)
	cfg, _, err := desktopConfig(cfgPath)
	if err != nil {
		t.Fatalf("desktopConfig: %v", err)
	}
	rt, err := startRuntime(cfg, cfgPath, nil, trustFlags{})
	if err != nil {
		t.Fatalf("startRuntime: %v", err)
	}
	defer rt.shutdown()
	emitter, ok := rt.pctx.Services().Resolve("notifications").(noticeEmitter)
	if !ok {
		t.Fatalf("notifications service = %T, want an Emit face", rt.pctx.Services().Resolve("notifications"))
	}

	sink := &fakeToastSink{}
	runConsumer(t, func() string { return rt.URL }, sink)

	deadline := time.Now().Add(testWaitTimeout)
	for sink.count() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the tray never toasted a notice the instance emitted")
		}
		if _, err := emitter.Emit(core.Notice{Kind: "task", SourceID: "t_tray", Title: "omega: a card landed"}); err != nil {
			t.Fatalf("emit: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	id, title, body := sink.at(0)
	if title != "omega: a card landed" || body != "task - ok" {
		t.Fatalf("toast = %q / %q, want the emitted record", title, body)
	}
	if !strings.HasPrefix(id, "notice-") {
		t.Fatalf("toast id = %q, want the record's own notice- id", id)
	}
}

