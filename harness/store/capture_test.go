package store

// capture_test.go: the records' one-way format. The receipt this test owes the
// store-format door: a home holding records boots, folds and reads them back with the
// conversation intact, and the record copies come back whole - the session file itself
// never carries one.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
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

// TestAMarkedFirstRecordInAFileShowsNoText: a marked record with no earlier record in its
// file has nothing to resolve from; the reader returns the mark and no text, never a
// guessed text.
func TestAMarkedFirstRecordInAFileShowsNoText(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-marked-first", "", "marked first"); err != nil {
		t.Fatalf("create: %v", err)
	}
	dir := recordsDirFor(dsn)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir records dir: %v", err)
	}
	capture := core.ModelCapture{
		ID:      "cap-marked",
		Session: "chat-marked-first",
		At:      "2099-01-01T00:00:00Z",
		Status:  "ok",
		Bytes:   20,
		Sections: []core.CaptureSection{{
			Name: "tools", Order: 100, Tokens: 5, Bytes: 20, TextSameAsPrevious: true,
		}},
	}
	line := recordLine{
		V: jsonlVersion, Kind: kindRecord, Session: "chat-marked-first", At: capture.At,
		RequestBytes: capture.Bytes, Capture: capture,
	}
	data, err := encodeRecord(&line)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chat-marked-first.jsonl"), data, 0o600); err != nil {
		t.Fatalf("write part: %v", err)
	}
	back, err := s.Captures(ctx, "chat-marked-first", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || len(back[0].Sections) != 1 {
		t.Fatalf("captures = %+v, want one marked section", back)
	}
	got := back[0].Sections[0]
	if !got.TextSameAsPrevious || got.Text != "" {
		t.Fatalf("marked first record section = %+v, want the mark and no text", got)
	}
}

// TestAMarkedSectionResolvesBeyondTheReadWindow: after a restart only the newest 64
// records come back, and the oldest one in that window may be marked against a record
// outside it. The reader resolves it from the file, not from the returned window.
func TestAMarkedSectionResolvesBeyondTheReadWindow(t *testing.T) {
	ctx := context.Background()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-window", "", "window"); err != nil {
		t.Fatalf("create: %v", err)
	}
	const shared = "the shared instruction text that repeats on every call"
	for i := 0; i < 70; i++ {
		capture := core.ModelCapture{
			ID:      "cap-" + strconv.Itoa(i),
			Session: "chat-window",
			At:      core.NowISO(),
			Status:  "ok",
			Bytes:   len(shared),
			Sections: []core.CaptureSection{{
				Name: "basic instructions", Order: 1, Tokens: 10, Bytes: len(shared), Text: shared,
			}},
		}
		if err := s.AppendCapture(ctx, "chat-window", capture); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	window, err := s.Captures(ctx, "chat-window", 64)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(window) != 64 || window[0].ID != "cap-6" {
		t.Fatalf("window = %d records starting %q, want 64 starting at cap-6", len(window), window[0].ID)
	}
	for _, c := range window {
		if len(c.Sections) != 1 || c.Sections[0].Text != shared {
			t.Fatalf("record %s section = %+v, want the earlier text resolved from the file", c.ID, c.Sections)
		}
		if !c.Sections[0].TextSameAsPrevious {
			t.Fatalf("record %s is not marked; the repeat was stored whole", c.ID)
		}
	}
}

// TestAnOldRecordFileWithoutTheMarkStillReadsItsText: a record written before the mark
// existed loads with its text exactly as before; the key is absent, not false.
func TestAnOldRecordFileWithoutTheMarkStillReadsItsText(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-old-records", "", "old records"); err != nil {
		t.Fatalf("create: %v", err)
	}
	dir := recordsDirFor(dsn)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir records dir: %v", err)
	}
	capture := core.ModelCapture{
		ID:      "cap-old",
		Session: "chat-old-records",
		At:      "2026-01-01T00:00:00Z",
		Status:  "ok",
		Bytes:   13,
		Sections: []core.CaptureSection{{
			Name: "tools", Order: 100, Tokens: 5, Bytes: 13, Text: "the old text",
		}},
	}
	line := recordLine{
		V: jsonlVersion, Kind: kindRecord, Session: "chat-old-records", At: capture.At,
		RequestBytes: capture.Bytes, Capture: capture,
	}
	data, err := encodeRecord(&line)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if strings.Contains(string(data), "text_same_as_previous") {
		t.Fatalf("the old record carries the new mark: %s", data)
	}
	if err := os.WriteFile(filepath.Join(dir, "chat-old-records.jsonl"), data, 0o600); err != nil {
		t.Fatalf("write part: %v", err)
	}
	back, err := s.Captures(ctx, "chat-old-records", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || len(back[0].Sections) != 1 {
		t.Fatalf("captures = %+v, want one record", back)
	}
	got := back[0].Sections[0]
	if got.Text != "the old text" || got.TextSameAsPrevious {
		t.Fatalf("old record section = %+v, want the text unmarked", got)
	}
}
