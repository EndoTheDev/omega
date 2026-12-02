package api

// The tray's source contract: a notice the notifications capsule emits reaches a /ws
// subscriber as a canvas toast panel, decoded back into the record. cmd/omega's tray client
// reads exactly this frame (desktop_notify.go), so the shape is pinned here.

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	agentapi "github.com/EndoTheDev/omega/agent/api"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/notifications"
)

// noticeEmitter is the notifications service's consumer face: the seam the capsule offers.
type noticeEmitter interface {
	Emit(core.Notice) (core.Notice, error)
}

func TestNoticeReachesSocketAsCanvasToast(t *testing.T) {
	s := newTestServer()
	pctx := &core.Context{Configs: map[string]any{
		"notifications": notifications.Config{DBPath: ":memory:"},
	}}
	plugin := notifications.NewPlugin()
	if _, err := agent.MountAllAPI([]agent.Plugin{plugin}, pctx, nil, nil); err != nil {
		t.Fatalf("mount notifications: %v", err)
	}
	// The serving shell's canvas: the capsule's panel sink is installed on it, and its
	// deltas are what the hub publishes.
	if _, err := agent.NewCanvas(pctx, s.CanvasEmit); err != nil {
		t.Fatalf("canvas: %v", err)
	}
	emitter, ok := pctx.Services().Resolve("notifications").(noticeEmitter)
	if !ok {
		t.Fatalf("notifications service = %T, want an Emit face", pctx.Services().Resolve("notifications"))
	}

	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	conn := dialSocket(t, ts)
	// Dial returns on the upgrade's 101, before the handler attaches its subscriber; the
	// hub never buffers for an absent subscriber, so the emit must not run until attached.
	if !waitSubscribers(t, s, 1) {
		t.Fatal("connection never attached to the hub")
	}
	if err := conn.WriteJSON(map[string]any{"type": "subscribe", "topics": []string{agentapi.TopicCanvas}}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	emitted, err := emitter.Emit(core.Notice{Kind: "task", SourceID: "t_tray", Title: "omega: a card landed"})
	if err != nil {
		t.Fatalf("emit: %v", err)
	}

	msg := readFrame(t, conn, agentapi.TopicCanvas, "view_model_delta")
	if msg.Topic != agentapi.TopicCanvas || msg.Event != "view_model_delta" {
		t.Fatalf("frame = %s/%s, want canvas/view_model_delta", msg.Topic, msg.Event)
	}
	var delta struct {
		Type  string `json:"type"`
		Panel struct {
			Kind    string          `json:"kind"`
			Payload json.RawMessage `json:"payload"`
		} `json:"panel"`
	}
	if err := json.Unmarshal(msg.Data, &delta); err != nil {
		t.Fatalf("decode delta: %v", err)
	}
	if delta.Type != "view_model_delta" || delta.Panel.Kind != "toast" {
		t.Fatalf("delta = %s panel kind %q, want the toast panel", delta.Type, delta.Panel.Kind)
	}
	// The panel's payload is the record verbatim - the tray decodes it into core.Notice and
	// never reads the view model around it.
	var got core.Notice
	if err := json.Unmarshal(delta.Panel.Payload, &got); err != nil {
		t.Fatalf("decode notice payload: %v", err)
	}
	if got.ID != emitted.ID || got.Kind != "task" || got.Title != "omega: a card landed" || got.Verdict != "ok" {
		t.Fatalf("payload notice = %+v, want the emitted record %+v", got, emitted)
	}
}
