package store

// capture_test.go: the records' one-way format. The receipt this test owes the
// store-format door: a home holding records boots, folds and reads them back with the
// conversation intact, and the record copies come back whole - the session file itself
// never carries one.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

func TestRecordsSurviveBootAndLeaveTheConversationAlone(t *testing.T) {
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "captures.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := s.CreateSession(ctx, "s1", "", "capture test"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("first")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	const big = 300 << 10
	capture := core.ModelCapture{
		ID:      "cap-1",
		Session: "s1",
		At:      "2099-01-01T00:00:00Z",
		Turn:    1,
		Model:   "m",
		Sections: []core.CaptureSection{{
			Name: "system", Text: strings.Repeat("q", big), Bytes: big, Tokens: big / 4,
		}},
		Bytes:  big,
		Status: "ok",
		Usage:  core.CaptureUsage{PromptTokens: 11, CompletionTokens: 3},
	}
	if err := s.AppendCapture(ctx, "s1", capture); err != nil {
		t.Fatalf("append capture: %v", err)
	}
	if raw, rerr := os.ReadFile(filepath.Join(s.sessionsDir, "s1.jsonl")); rerr != nil {
		t.Fatalf("read session file: %v", rerr)
	} else if strings.Contains(string(raw), `"kind":"capture"`) {
		t.Fatalf("the call still lands in the session file: %s", raw)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewAssistant("second")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Boot: a fresh index folds the file back from scratch, capture line included.
	s2, err := Open(dsn)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()

	msgs, err := s2.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want the 2 conversation rows (the capture is not one)", len(msgs))
	}
	view, err := s2.GetActiveView(ctx, "s1")
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if len(view.Path) != 2 {
		t.Fatalf("active path = %d rows, want 2", len(view.Path))
	}

	captures, err := s2.Captures(ctx, "s1", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(captures) != 1 {
		t.Fatalf("captures = %d, want 1", len(captures))
	}
	if got := len(captures[0].Sections[0].Text); got != big {
		t.Fatalf("persisted section = %d bytes, want the whole %d", got, big)
	}
	if captures[0].Status != "ok" || captures[0].Usage.PromptTokens != 11 {
		t.Fatalf("persisted envelope = %+v", captures[0])
	}

	// The capture line is observability data: it never moves the session's updated_at.
	sess, err := s2.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if sess.UpdatedAt == "2099-01-01T00:00:00Z" {
		t.Fatal("the capture line moved the session's updated_at")
	}
}

func TestAppendCaptureRefusesADeletedSession(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "gone.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	if err := s.AppendCapture(ctx, "missing", core.ModelCapture{ID: "cap-x", At: core.NowISO()}); err == nil {
		t.Fatal("append to a missing session succeeded; it must be refused, never resurrect the file")
	}
}
