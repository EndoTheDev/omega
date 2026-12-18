package store

// records_test.go: the chat records file - the one-way format, the part sequence, the old
// session file as the fallback, and the delete that takes the records with the chat.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// recordsDirFor names the records directory of a store opened at dsn: beside sessionsDir,
// which sits beside the index file.
func recordsDirFor(dsn string) string {
	return filepath.Join(filepath.Dir(dsn), recordsDirName)
}

func openRecordsTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "data", "index.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dsn
}

func TestRecordsLandInTheChatsOwnFile(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-1", "", "records"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.SetSessionProvider(ctx, "chat-1", "work"); err != nil {
		t.Fatalf("pin provider: %v", err)
	}
	capture := core.ModelCapture{
		ID:      "cap-1",
		Session: "chat-1",
		At:      "2099-01-01T00:00:00Z",
		Turn:    1,
		Model:   "m",
		Sections: []core.CaptureSection{{
			Name: "history", Text: strings.Repeat("h", 4096), Bytes: 4096,
		}},
		Bytes:  4096,
		Status: "ok",
		Answer: "the answer",
	}
	if err := s.AppendCapture(ctx, "chat-1", capture); err != nil {
		t.Fatalf("append capture: %v", err)
	}

	recordPath := filepath.Join(recordsDirFor(dsn), "chat-1.jsonl")
	raw, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatalf("read records file %s: %v", recordPath, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("records lines = %d, want 1: %s", len(lines), raw)
	}
	var line recordLine
	if err := json.Unmarshal([]byte(lines[0]), &line); err != nil {
		t.Fatalf("decode record line: %v", err)
	}
	if line.Kind != kindRecord || line.Session != "chat-1" || line.At != capture.At {
		t.Fatalf("record envelope = %+v", line)
	}
	if line.Provider != "work" {
		t.Fatalf("record provider = %q, want the chat's pinned instance", line.Provider)
	}
	if line.RequestBytes != 4096 || line.AnswerBytes != len(capture.Answer) || line.Partial {
		t.Fatalf("record sizes/partial = %d/%d/%v", line.RequestBytes, line.AnswerBytes, line.Partial)
	}
	if line.Capture.ID != "cap-1" || line.Capture.Answer != "the answer" {
		t.Fatalf("record capture = %+v", line.Capture)
	}

	// The session file holds the conversation only.
	sessionRaw, err := os.ReadFile(filepath.Join(filepath.Dir(dsn), sessionsDirName, "chat-1.jsonl"))
	if err != nil {
		t.Fatalf("read session file: %v", err)
	}
	if strings.Contains(string(sessionRaw), `"kind":"capture"`) {
		t.Fatalf("the session file still carries a capture line: %s", sessionRaw)
	}
	if strings.Contains(string(sessionRaw), "the answer") {
		t.Fatalf("the answer leaked into the session file: %s", sessionRaw)
	}

	back, err := s.Captures(ctx, "chat-1", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || back[0].ID != "cap-1" || len(back[0].Sections) != 1 {
		t.Fatalf("captures = %+v", back)
	}
	if got := len(back[0].Sections[0].Text); got != 4096 {
		t.Fatalf("whole section = %d bytes, want 4096", got)
	}
}

func TestRecordOfAFailedStreamKeepsItsPartialAnswer(t *testing.T) {
	ctx := context.Background()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-fail", "", "failed call"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	capture := core.ModelCapture{
		ID:      "cap-partial",
		Session: "chat-fail",
		At:      core.NowISO(),
		Status:  "error",
		Error:   "stream closed early",
		Answer:  "what arrived before the cut",
	}
	if err := s.AppendCapture(ctx, "chat-fail", capture); err != nil {
		t.Fatalf("append capture: %v", err)
	}
	parts, err := s.recordParts("chat-fail")
	if err != nil || len(parts) != 1 {
		t.Fatalf("parts = %v (%v), want one", parts, err)
	}
	raw, err := os.ReadFile(parts[0].path)
	if err != nil {
		t.Fatalf("read part: %v", err)
	}
	var line recordLine
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &line); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !line.Partial {
		t.Fatal("a call whose stream failed must be marked partial")
	}
	back, err := s.Captures(ctx, "chat-fail", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || back[0].Answer != capture.Answer || back[0].Error != capture.Error {
		t.Fatalf("the partial record lost its text or its error: %+v", back)
	}
}

func TestRecordPartsKeepEveryCallAndReadNewestFirst(t *testing.T) {
	ctx := context.Background()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-parts", "", "parts"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	// A tiny part so a handful of calls rolls the sequence over.
	old := recordPartBytes
	recordPartBytes = 700
	defer func() { recordPartBytes = old }()

	for i := 0; i < 6; i++ {
		at := core.NowISO()
		capture := core.ModelCapture{
			ID:      "cap-" + string(rune('a'+i)),
			Session: "chat-parts",
			At:      at,
			Bytes:   400,
			Status:  "ok",
			Sections: []core.CaptureSection{{
				Name: "history", Text: strings.Repeat("x", 400), Bytes: 400,
			}},
		}
		if err := s.AppendCapture(ctx, "chat-parts", capture); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	parts, err := s.recordParts("chat-parts")
	if err != nil {
		t.Fatalf("parts: %v", err)
	}
	if len(parts) < 2 {
		t.Fatalf("parts = %d, want a rolled-over sequence", len(parts))
	}
	if parts[0].seq != 1 || parts[1].seq != 2 {
		t.Fatalf("part sequence = %d,%d, want 1,2", parts[0].seq, parts[1].seq)
	}

	all, err := s.Captures(ctx, "chat-parts", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(all) != 6 {
		t.Fatalf("captures = %d, want all 6 across the parts (nothing is deleted)", len(all))
	}
	for i, c := range all {
		want := "cap-" + string(rune('a'+i))
		if c.ID != want {
			t.Fatalf("capture %d = %q, want %q (oldest first)", i, c.ID, want)
		}
	}
	newest, err := s.Captures(ctx, "chat-parts", 2)
	if err != nil {
		t.Fatalf("captures limited: %v", err)
	}
	if len(newest) != 2 || newest[0].ID != "cap-e" || newest[1].ID != "cap-f" {
		t.Fatalf("newest 2 = %+v", newest)
	}
}

func TestCapturesFallBackToAnOldSessionFile(t *testing.T) {
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "data", "index.db")
	sessions := filepath.Join(filepath.Dir(dsn), sessionsDirName)
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	listed := true
	header := fileLine{
		V: jsonlVersion, Kind: kindSession, Session: "old-chat",
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
		Agent: "default", Listed: &listed, LastReadAt: "2026-01-01T00:00:00Z",
	}
	legacy := core.ModelCapture{
		ID: "cap-legacy", Session: "old-chat", At: "2026-01-01T00:00:01Z",
		Status: "ok", Answer: "from the session file",
	}
	lines := fileLine{
		V: jsonlVersion, Kind: kindCapture, Session: "old-chat", At: legacy.At, Capture: &legacy,
	}
	var raw strings.Builder
	for _, line := range []fileLine{header, lines} {
		b, err := encodeLine(&line)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		raw.Write(b)
	}
	if err := os.WriteFile(filepath.Join(sessions, "old-chat.jsonl"), []byte(raw.String()), 0o600); err != nil {
		t.Fatalf("write old session file: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(recordsDirFor(dsn), "old-chat.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("a records file exists before any call: %v", err)
	}
	back, err := s.Captures(ctx, "old-chat", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || back[0].ID != "cap-legacy" {
		t.Fatalf("fallback captures = %+v, want the session file's capture line", back)
	}
}

// TestACrashResidueAtTheTailDoesNotHideTheRecords pins the crash case: a process death
// between a write and its newline leaves a fragment in the part, and the next append must
// not land on it. The fragment is cut, so every whole record stays readable.
func TestACrashResidueAtTheTailDoesNotHideTheRecords(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-crash", "", "crash"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	part := filepath.Join(recordsDirFor(dsn), "chat-crash.jsonl")
	appendCall := func(id string) {
		t.Helper()
		capture := core.ModelCapture{
			ID: id, Session: "chat-crash", At: core.NowISO(), Bytes: 2048, Status: "ok",
			Sections: []core.CaptureSection{{Name: "history", Text: strings.Repeat("c", 2048), Bytes: 2048}},
		}
		if err := s.AppendCapture(ctx, "chat-crash", capture); err != nil {
			t.Fatalf("append %s: %v", id, err)
		}
	}
	appendCall("cap-1")
	writeCrashResidue(t, part, `{"v":1,"kind":"record","session":"chat-crash","at":"2099-`)
	appendCall("cap-2")

	back, err := s.Captures(ctx, "chat-crash", 0)
	if err != nil {
		t.Fatalf("captures after a crash residue: %v", err)
	}
	if len(back) != 2 || back[0].ID != "cap-1" || back[1].ID != "cap-2" {
		t.Fatalf("captures after a crash residue = %+v, want both whole records", back)
	}
	raw, err := os.ReadFile(part)
	if err != nil {
		t.Fatalf("read part: %v", err)
	}
	if got := strings.Count(string(raw), "\n"); got != 2 {
		t.Fatalf("record lines = %d, want 2 (the fragment is cut, not merged): %s", got, raw)
	}
}

// TestACrashResidueOnTheFirstCallLeavesThePartUsable covers the part that holds nothing
// but a fragment: the whole file is residue, so the first real append starts from empty.
func TestACrashResidueOnTheFirstCallLeavesThePartUsable(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-crash-first", "", "crash on the first call"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	writeCrashResidue(t, filepath.Join(recordsDirFor(dsn), "chat-crash-first.jsonl"),
		`{"v":1,"kind":"record","session":"chat-crash-first","cap`)
	capture := core.ModelCapture{ID: "cap-first", Session: "chat-crash-first", At: core.NowISO(), Status: "ok"}
	if err := s.AppendCapture(ctx, "chat-crash-first", capture); err != nil {
		t.Fatalf("append after a fragment-only part: %v", err)
	}
	back, err := s.Captures(ctx, "chat-crash-first", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 1 || back[0].ID != "cap-first" {
		t.Fatalf("captures = %+v, want the one whole record", back)
	}
}

// writeCrashResidue leaves an unterminated line in path, the way a process death between a
// write and its close does.
func writeCrashResidue(t *testing.T, path, fragment string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir records dir: %v", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open part: %v", err)
	}
	if _, err := f.WriteString(fragment); err != nil {
		t.Fatalf("write residue: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close part: %v", err)
	}
}

// TestRenamingAChatCarriesItsRecords: the record file carries the chat id in its name, so a
// rename has to take it along - otherwise the new id has no records and the old file
// outlives the chat no delete can reach.
func TestRenamingAChatCarriesItsRecords(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-old", "", "rename"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	capture := core.ModelCapture{ID: "cap-renamed", Session: "chat-old", At: core.NowISO(), Status: "ok"}
	if err := s.AppendCapture(ctx, "chat-old", capture); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := s.renameSession(ctx, "chat-old", "chat-new"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(recordsDirFor(dsn), "chat-old.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("the old id's records file survived the rename: %v", err)
	}
	back, err := s.Captures(ctx, "chat-new", 0)
	if err != nil {
		t.Fatalf("captures under the new id: %v", err)
	}
	if len(back) != 1 || back[0].ID != "cap-renamed" {
		t.Fatalf("captures under the new id = %+v, want the renamed chat's record", back)
	}
	if err := s.DeleteSession(ctx, "chat-new"); err != nil {
		t.Fatalf("delete renamed chat: %v", err)
	}
	if _, err := os.Stat(filepath.Join(recordsDirFor(dsn), "chat-new.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("the renamed chat's delete left its records behind: %v", err)
	}
}

func TestDeleteSessionRemovesItsRecords(t *testing.T) {
	ctx := context.Background()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-del", "", "delete"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	old := recordPartBytes
	recordPartBytes = 300
	defer func() { recordPartBytes = old }()
	for i := 0; i < 3; i++ {
		capture := core.ModelCapture{
			ID: "cap-del-" + string(rune('a'+i)), Session: "chat-del", At: core.NowISO(),
			Bytes: 200, Status: "ok",
			Sections: []core.CaptureSection{{Name: "history", Text: strings.Repeat("y", 200), Bytes: 200}},
		}
		if err := s.AppendCapture(ctx, "chat-del", capture); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	parts, err := s.recordParts("chat-del")
	if err != nil || len(parts) < 2 {
		t.Fatalf("parts = %v (%v), want a multi-part sequence", parts, err)
	}
	if err := s.DeleteSession(ctx, "chat-del"); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	for _, part := range parts {
		if _, err := os.Stat(part.path); !os.IsNotExist(err) {
			t.Fatalf("records part survived the chat's deletion: %s (%v)", part.path, err)
		}
	}
	if _, err := s.Captures(ctx, "chat-del", 0); err == nil {
		t.Fatal("captures answered for a deleted chat")
	}
}

func TestAppendCaptureRefusesADeletedSessionWithoutLeavingRecords(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.AppendCapture(ctx, "never-existed", core.ModelCapture{ID: "cap-x", At: core.NowISO()}); err == nil {
		t.Fatal("append to a missing session succeeded; it must be refused")
	}
	if _, err := os.Stat(filepath.Join(recordsDirFor(dsn), "never-existed.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("a refused append left a records file behind: %v", err)
	}
}

// TestRepeatedSectionTextIsStoredOncePerChat: three calls with the same instructions and
// tools, then one call with a changed skill text. The full text lands in the records file
// only when it changes - the skill text twice, the instructions and tools once - and every
// call reads back with the parts and texts it was written with.
func TestRepeatedSectionTextIsStoredOncePerChat(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-repeat", "", "repeat"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	const instructions = "same instructions for every call"
	const tools = "same tools for every call"
	skill := func(version string) string { return "changed skill text " + version }
	versions := []string{"v1", "v1", "v1", "v2"}
	want := make([]core.ModelCapture, 0, len(versions))
	for i, v := range versions {
		capture := core.ModelCapture{
			ID:      "cap-" + string(rune('a'+i)),
			Session: "chat-repeat",
			At:      core.NowISO(),
			Bytes:   len(instructions) + len(tools) + len(skill(v)),
			Status:  "ok",
			Sections: []core.CaptureSection{
				{Name: "basic instructions", Order: 1, Tokens: 5, Bytes: len(instructions), Text: instructions},
				{Name: "tools", Order: 100, Tokens: 5, Bytes: len(tools), Text: tools},
				{Name: "skill", Order: 20, Tokens: 5, Bytes: len(skill(v)), Text: skill(v)},
			},
		}
		want = append(want, capture)
		if err := s.AppendCapture(ctx, "chat-repeat", capture); err != nil {
			t.Fatalf("append %s: %v", capture.ID, err)
		}
	}

	raw, err := os.ReadFile(filepath.Join(recordsDirFor(dsn), "chat-repeat.jsonl"))
	if err != nil {
		t.Fatalf("read records file: %v", err)
	}
	file := string(raw)
	for label, text := range map[string]string{
		"instructions": instructions,
		"tools":        tools,
		"skill v1":     skill("v1"),
		"skill v2":     skill("v2"),
	} {
		if got := strings.Count(file, text); got != 1 {
			t.Fatalf("%s stored %d times, want 1: %s", label, got, file)
		}
	}
	// Calls 2 and 3 repeat all three parts; call 4 repeats the instructions and tools only.
	if got := strings.Count(file, `"text_same_as_previous":true`); got != 8 {
		t.Fatalf("marked parts = %d, want 8: %s", got, file)
	}
	if got := strings.Count(file, `"name":"basic instructions"`); got != 4 {
		t.Fatalf("instructions seats = %d, want 4 (the envelope stays in every record)", got)
	}

	back, err := s.Captures(ctx, "chat-repeat", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != len(want) {
		t.Fatalf("captures = %d, want %d", len(back), len(want))
	}
	for i, w := range want {
		g := back[i]
		if g.ID != w.ID {
			t.Fatalf("capture %d = %q, want %q", i, g.ID, w.ID)
		}
		if len(g.Sections) != len(w.Sections) {
			t.Fatalf("capture %s sections = %d, want %d", g.ID, len(g.Sections), len(w.Sections))
		}
		for j, ws := range w.Sections {
			gs := g.Sections[j]
			if gs.Name != ws.Name || gs.Order != ws.Order || gs.Tokens != ws.Tokens || gs.Bytes != ws.Bytes || gs.Text != ws.Text {
				t.Fatalf("capture %s section %d = %+v, want %+v", g.ID, j, gs, ws)
			}
		}
	}
	// Call 2 holds the marks; the text it repeats is the resolved earlier text, never empty.
	for j, ws := range want[0].Sections {
		if !back[1].Sections[j].TextSameAsPrevious {
			t.Fatalf("call 2 section %d is not marked", j)
		}
		if back[1].Sections[j].Text != ws.Text {
			t.Fatalf("call 2 section %d text = %q, want %q", j, back[1].Sections[j].Text, ws.Text)
		}
	}
	if back[3].Sections[2].TextSameAsPrevious || back[3].Sections[2].Text != skill("v2") {
		t.Fatalf("changed skill text = %+v, want the full new text unmarked", back[3].Sections[2])
	}
}

// TestTheMarkNeverReachesTheCallersSections: the live ring and the store writer share the
// capture's sections slice. The store marks a copy, so the caller's live copy keeps its
// text and stays unmarked.
func TestTheMarkNeverReachesTheCallersSections(t *testing.T) {
	ctx := context.Background()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-copy", "", "copy"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	live := []core.CaptureSection{{Name: "tools", Order: 100, Tokens: 5, Bytes: 11, Text: "shared text"}}
	for i := 0; i < 2; i++ {
		capture := core.ModelCapture{
			ID:       "cap-" + string(rune('a'+i)),
			Session:  "chat-copy",
			At:       core.NowISO(),
			Status:   "ok",
			Sections: live,
		}
		if err := s.AppendCapture(ctx, "chat-copy", capture); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if live[0].Text != "shared text" || live[0].TextSameAsPrevious {
		t.Fatalf("the mark reached the caller's sections: %+v", live[0])
	}
}

// TestRepeatedSectionsShrinkTheRecordFile pins the size win: three identical calls carry
// the section text once instead of three times.
func TestRepeatedSectionsShrinkTheRecordFile(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-size", "", "size"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	text := strings.Repeat("the same instructions every call ", 60)
	var oldBytes int
	for i := 0; i < 3; i++ {
		capture := core.ModelCapture{
			ID:       "cap-" + string(rune('a'+i)),
			Session:  "chat-size",
			At:       core.NowISO(),
			Status:   "ok",
			Sections: []core.CaptureSection{{Name: "basic instructions", Order: 1, Tokens: 100, Bytes: len(text), Text: text}},
		}
		line := recordLine{
			V: jsonlVersion, Kind: kindRecord, Session: "chat-size", At: capture.At,
			RequestBytes: len(text), Capture: capture,
		}
		old, err := encodeRecord(&line)
		if err != nil {
			t.Fatalf("encode old line: %v", err)
		}
		oldBytes += len(old)
		if err := s.AppendCapture(ctx, "chat-size", capture); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(recordsDirFor(dsn), "chat-size.jsonl"))
	if err != nil {
		t.Fatalf("read records file: %v", err)
	}
	t.Logf("three same calls: old storage %d bytes, new storage %d bytes", oldBytes, len(raw))
	if len(raw)*2 >= oldBytes {
		t.Fatalf("new storage %d bytes is not at least half of old %d bytes", len(raw), oldBytes)
	}
}

// TestTheComparisonReadsOnlyTheTrailingRecord: the comparison reads the newest record of the
// newest part, not the part whole. A 4 MB part whose head holds a damaged complete line still
// compares against its last record; a whole-file read would refuse the line, and the write.
func TestTheComparisonReadsOnlyTheTrailingRecord(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-far", "", "damaged head line"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	dir := recordsDirFor(dsn)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir records dir: %v", err)
	}
	part := filepath.Join(dir, "chat-far.jsonl")
	const shared = "the stable part text"
	history := strings.Repeat("h", 5000)
	records := 800
	var raw strings.Builder
	raw.WriteString(`{"v":1,"kind":"record","session":"chat-far","capture":{` + "\n")
	for i := 0; i < records; i++ {
		capture := core.ModelCapture{
			ID:      "cap-" + strconv.Itoa(i),
			Session: "chat-far",
			At:      core.NowISO(),
			Status:  "ok",
			Bytes:   len(shared) + len(history),
			Sections: []core.CaptureSection{
				{Name: "basic instructions", Order: 1, Tokens: 5, Bytes: len(shared), Text: shared},
				{Name: "history", Order: 110, Tokens: 5, Bytes: len(history), Text: history},
			},
		}
		line := recordLine{
			V: jsonlVersion, Kind: kindRecord, Session: "chat-far", At: capture.At,
			RequestBytes: capture.Bytes, Capture: capture,
		}
		data, err := encodeRecord(&line)
		if err != nil {
			t.Fatalf("encode record %d: %v", i, err)
		}
		raw.Write(data)
	}
	if err := os.WriteFile(part, []byte(raw.String()), 0o600); err != nil {
		t.Fatalf("write part: %v", err)
	}
	info, err := os.Stat(part)
	if err != nil {
		t.Fatalf("stat part: %v", err)
	}
	if _, err := s.Captures(ctx, "chat-far", 0); err == nil || !strings.Contains(err.Error(), "corrupt jsonl line") {
		t.Fatalf("panel read of the part = %v, want the damaged line reported", err)
	}
	capture := core.ModelCapture{
		ID: "cap-next", Session: "chat-far", At: core.NowISO(), Status: "ok", Bytes: len(shared),
		Sections: []core.CaptureSection{
			{Name: "basic instructions", Order: 1, Tokens: 5, Bytes: len(shared), Text: shared},
		},
	}
	start := time.Now()
	if err := s.AppendCapture(ctx, "chat-far", capture); err != nil {
		t.Fatalf("append over a %d-byte part with a damaged head line: %v", info.Size(), err)
	}
	t.Logf("%d-byte part (%d records): one AppendCapture took %s", info.Size(), records+1, time.Since(start))

	raw2, err := os.ReadFile(part)
	if err != nil {
		t.Fatalf("read part: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw2), "\n"), "\n")
	if len(lines) != records+2 {
		t.Fatalf("part lines = %d, want %d", len(lines), records+2)
	}
	var last recordLine
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("decode last record: %v", err)
	}
	if last.Capture.ID != "cap-next" || len(last.Capture.Sections) != 1 {
		t.Fatalf("last record = %+v, want cap-next", last.Capture)
	}
	if got := last.Capture.Sections[0]; !got.TextSameAsPrevious || got.Text != "" {
		t.Fatalf("last record section = %+v, want the mark (the comparison read the last record only)", got)
	}
}

// TestADamagedCompleteLineDoesNotStopNewRecords: a damaged complete line stops the panel
// read, never the next record. The comparison cannot resolve a mark through the damaged
// line, so the new record stores its full text; the panel read still reports the file.
func TestADamagedCompleteLineDoesNotStopNewRecords(t *testing.T) {
	ctx := context.Background()
	s, dsn := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-damaged", "", "damaged line"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	const shared = "the repeated instructions"
	capture := func(id string) core.ModelCapture {
		return core.ModelCapture{
			ID: id, Session: "chat-damaged", At: core.NowISO(), Status: "ok", Bytes: len(shared),
			Sections: []core.CaptureSection{
				{Name: "basic instructions", Order: 1, Tokens: 5, Bytes: len(shared), Text: shared},
			},
		}
	}
	for _, id := range []string{"cap-a", "cap-b", "cap-c"} {
		if err := s.AppendCapture(ctx, "chat-damaged", capture(id)); err != nil {
			t.Fatalf("append %s: %v", id, err)
		}
	}
	part := filepath.Join(recordsDirFor(dsn), "chat-damaged.jsonl")
	raw, err := os.ReadFile(part)
	if err != nil {
		t.Fatalf("read part: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("part lines = %d, want 3", len(lines))
	}
	if !strings.Contains(lines[2], `"text_same_as_previous":true`) {
		t.Fatalf("third record = %s, want the repeat marked", lines[2])
	}
	lines[1] = `{"v":1,"kind":"record","session":"chat-damaged","capture":{`
	if err := os.WriteFile(part, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("rewrite part with a damaged middle line: %v", err)
	}
	if _, err := s.Captures(ctx, "chat-damaged", 0); err == nil || !strings.Contains(err.Error(), "corrupt jsonl line") {
		t.Fatalf("panel read = %v, want the damaged file reported", err)
	}

	if err := s.AppendCapture(ctx, "chat-damaged", capture("cap-d")); err != nil {
		t.Fatalf("append after a damaged complete line: %v", err)
	}
	raw, err = os.ReadFile(part)
	if err != nil {
		t.Fatalf("read part after append: %v", err)
	}
	lines = strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("part lines after the append = %d, want 4", len(lines))
	}
	var last recordLine
	if err := json.Unmarshal([]byte(lines[3]), &last); err != nil {
		t.Fatalf("decode the appended record: %v", err)
	}
	if last.Capture.ID != "cap-d" || len(last.Capture.Sections) != 1 {
		t.Fatalf("appended record = %+v, want cap-d", last.Capture)
	}
	if got := last.Capture.Sections[0]; got.TextSameAsPrevious || got.Text != shared {
		t.Fatalf("appended section = %+v, want the full text (the comparison is skipped)", got)
	}
	if _, err := s.Captures(ctx, "chat-damaged", 0); err == nil || !strings.Contains(err.Error(), "corrupt jsonl line") {
		t.Fatalf("panel read after the append = %v, want the damaged file still reported", err)
	}
}

// TestAFirstRecordOfAPartIsNotComparedAcrossTheBoundary: the first record of a part file can
// be marked with no text of its own. The comparison reads that part only - the reader
// resolves a mark inside one file - so the next call stores its full text and the panel
// shows it.
func TestAFirstRecordOfAPartIsNotComparedAcrossTheBoundary(t *testing.T) {
	ctx := context.Background()
	old := recordPartBytes
	recordPartBytes = 300
	defer func() { recordPartBytes = old }()
	s, _ := openRecordsTestStore(t)
	if err := s.CreateSession(ctx, "chat-boundary", "", "boundary"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	shared := strings.Repeat("the same section text ", 10)
	capture := func(id string) core.ModelCapture {
		return core.ModelCapture{
			ID: id, Session: "chat-boundary", At: core.NowISO(), Status: "ok", Bytes: len(shared),
			Sections: []core.CaptureSection{
				{Name: "basic instructions", Order: 1, Tokens: 5, Bytes: len(shared), Text: shared},
			},
		}
	}
	for _, id := range []string{"cap-a", "cap-b", "cap-c"} {
		if err := s.AppendCapture(ctx, "chat-boundary", capture(id)); err != nil {
			t.Fatalf("append %s: %v", id, err)
		}
	}
	parts, err := s.recordParts("chat-boundary")
	if err != nil {
		t.Fatalf("record parts: %v", err)
	}
	if len(parts) < 2 {
		t.Fatalf("parts = %d, want at least 2 (the part boundary did not land)", len(parts))
	}
	byID := map[string]struct {
		part int
		line recordLine
	}{}
	for i, p := range parts {
		raw, err := os.ReadFile(p.path)
		if err != nil {
			t.Fatalf("read part %d: %v", i, err)
		}
		for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
			var rec recordLine
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				t.Fatalf("decode part %d line: %v", i, err)
			}
			byID[rec.Capture.ID] = struct {
				part int
				line recordLine
			}{i, rec}
		}
	}
	b, ok := byID["cap-b"]
	if !ok {
		t.Fatal("cap-b not found in the parts")
	}
	if got := b.line.Capture.Sections[0]; !got.TextSameAsPrevious || got.Text != "" {
		t.Fatalf("cap-b section = %+v, want the mark with no text of its own", got)
	}
	// The probe shape only bites when cap-b is the first record of its part.
	rawB, err := os.ReadFile(parts[b.part].path)
	if err != nil {
		t.Fatalf("read cap-b part: %v", err)
	}
	if first := strings.SplitN(string(rawB), "\n", 2)[0]; !strings.Contains(first, `"cap-b"`) {
		t.Fatalf("cap-b is not the first record of part %d: %s", b.part+1, first)
	}
	c, ok := byID["cap-c"]
	if !ok {
		t.Fatal("cap-c not found in the parts")
	}
	if got := c.line.Capture.Sections[0]; got.TextSameAsPrevious || got.Text != shared {
		t.Fatalf("cap-c section = %+v, want the full text", got)
	}
	back, err := s.Captures(ctx, "chat-boundary", 0)
	if err != nil {
		t.Fatalf("captures: %v", err)
	}
	if len(back) != 3 {
		t.Fatalf("captures = %d, want 3", len(back))
	}
	panelC := back[2]
	if panelC.ID != "cap-c" || len(panelC.Sections) != 1 || panelC.Sections[0].Text != shared {
		t.Fatalf("panel record = %+v, want cap-c with its full text", panelC)
	}
}
