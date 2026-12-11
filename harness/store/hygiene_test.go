package store

// hygiene_test.go: the pass's behaviour proofs. The summarizer writes to the row AND
// the FTS index; prune deletes ONLY past-retention sessions (pinned exempt); vacuum
// leaves a zero-byte WAL on disk; a legacy two-column index rebuilds at open.

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// fakeSummary answers every consult with one fixed paragraph.
func fakeSummary(text string) *testutil.Fake[agent.Provider] {
	return testutil.New[agent.Provider]("test-model",
		core.ResponseChunk{Type: "response.chunk", Content: text},
		core.StreamEnd{Type: "stream.end", FinishReason: "stop"})
}

// newFileStore opens a store on a real file (the WAL proofs need one).
func newFileStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir() + "/hygiene.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// ageSession backdates a session's activity. It writes a meta line, so the file - not
// just the derived row - carries the backdate.
func ageSession(t *testing.T, s *Store, id string, daysAgo int) {
	t.Helper()
	stamp := timeAgo(daysAgo)
	if err := s.appendMeta(context.Background(), id, &changes{UpdatedAt: &stamp}); err != nil {
		t.Fatalf("backdate %s: %v", id, err)
	}
}

// timeAgo renders an RFC3339 stamp `days` in the past.
func timeAgo(days int) string {
	return time.Now().AddDate(0, 0, -days).Format(time.RFC3339)
}

func TestSummarizerWritesRowAndFTS(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", "the fibonacci task"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("compute the first ten fibonacci numbers")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "s1", core.Assistant{Content: "1, 1, 2, 3, 5, 8, 13, 21, 34, 55"}); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "s1", 2) // two days idle: past the 24h floor
	// The baseline is the stamp AS WRITTEN, read back once. Recomputing the backdate at
	// compare time reds on a wall-clock second boundary inside this test: RFC3339
	// truncates to seconds, so the recomputed stamp drifts a second while the row never
	// moved.
	base, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.RunSummarizer(ctx, fakeSummary("The user asked for fibonacci numbers and got 1..55."), "", 24)
	if err != nil {
		t.Fatalf("RunSummarizer: %v", err)
	}
	if rep.Summarized != 1 || rep.Pending != 0 {
		t.Fatalf("summarized %d pending %d, want 1/0 (skipped: %v)", rep.Summarized, rep.Pending, rep.Skipped)
	}

	sess, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sess.Summary, "fibonacci") {
		t.Errorf("row summary: %q", sess.Summary)
	}
	// A summary is not activity: updated_at stayed backdated.
	if sess.UpdatedAt != base.UpdatedAt {
		t.Errorf("updated_at %q moved by the summary write (was %q)", sess.UpdatedAt, base.UpdatedAt)
	}

	// .and the FTS index answers for the SUMMARY text.
	res, err := s.SearchSessions(ctx, "asked for fibonacci")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].SessionID != "s1" || !res[0].Summary {
		t.Fatalf("summary search: %+v", res)
	}

	// A young unsammarized session stays pending; a nil provider skips loudly.
	if err := s.CreateSession(ctx, "s2", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "s2", core.NewUser("hi")); err != nil {
		t.Fatal(err)
	}
	rep2, err := s.RunSummarizer(ctx, nil, "", 24)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Summarized != 0 || rep2.Pending != 0 || len(rep2.Skipped) == 0 {
		t.Errorf("nil provider pass: %+v (a skip must be reported)", rep2)
	}

	// An empty session never queues: nothing to summarize.
	if err := s.CreateSession(ctx, "s3", "", ""); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "s3", 5)
	rep3, err := s.RunSummarizer(ctx, fakeSummary("anything"), "", 24)
	if err != nil {
		t.Fatal(err)
	}
	if rep3.Summarized != 0 || rep3.Pending != 0 {
		t.Errorf("empty session summarized: %+v", rep3)
	}
}

func TestSummarizerRespectsAgeFloorAndCap(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		id := "old-" + string(rune('a'+i))
		if err := s.CreateSession(ctx, id, "", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, core.NewUser("hello")); err != nil {
			t.Fatal(err)
		}
		ageSession(t, s, id, 3) // one idle day MORE than the floor
	}
	if err := s.CreateSession(ctx, "young", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "young", core.NewUser("young hello")); err != nil {
		t.Fatal(err)
	}
	prov := fakeSummary("a summary")
	rep, err := s.RunSummarizer(ctx, prov, "", 48)
	if err != nil {
		t.Fatal(err)
	}
	// The cap bounds one pass at 5; everything else is the next run's
	// backlog. The young session never enters the queue.
	if rep.Summarized != maxSummariesPerPass || rep.Pending != 2 {
		t.Fatalf("summarized %d pending %d, want 5/2 (skipped: %v)", rep.Summarized, rep.Pending, rep.Skipped)
	}
	if prov.Calls() < maxSummariesPerPass {
		t.Fatalf("consults %d < summarized %d", prov.Calls(), rep.Summarized)
	}
}

// TestPruneRemovesChatFolder: the retention sweep removes an aged chat's companion folder
// with the chat. The sweep shares deleteSessions with the explicit delete, so this is the
// one removal route seen from the prune side.
func TestPruneRemovesChatFolder(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "aged", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	ageSession(t, s, "aged", 100)
	dir := s.ChatFilesDir("aged")
	if dir == "" {
		t.Fatal("ChatFilesDir = \"\", want the stored chat's folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create chat folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result-1.txt"), []byte("full result"), 0o644); err != nil {
		t.Fatalf("write result file: %v", err)
	}
	ids, err := s.PruneSessions(ctx, 30)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(ids) != 1 || ids[0] != "aged" {
		t.Fatalf("pruned %v, want [aged]", ids)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("chat folder %s survived the sweep (err = %v)", dir, err)
	}
}

func TestPruneDeletesOnlyPastRetention(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "old", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "old", core.NewUser("old")); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "old", 100) // past any 30d window
	if err := s.CreateSession(ctx, "pinned-old", "", ""); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "pinned-old", 100)
	if err := s.SetSessionPinned(ctx, "pinned-old", true); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, "young", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "young", core.NewUser("young")); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "young", 3)

	ids, err := s.PruneSessions(ctx, 30)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(ids) != 1 || ids[0] != "old" {
		t.Fatalf("pruned %v, want [old]", ids)
	}
	for id, want := range map[string]bool{"old": false, "pinned-old": true, "young": true} {
		if _, err := s.GetSession(ctx, id); want && err != nil {
			t.Errorf("%s pruned, should survive", id)
		} else if !want && err == nil {
			t.Errorf("%s survived, should be pruned", id)
		}
	}

	// 0 = never prune: no deletion, no error.
	ids, err = s.PruneSessions(ctx, 0)
	if err != nil || len(ids) != 0 {
		t.Fatalf("retention 0 pruned %v err %v", ids, err)
	}
}

func TestVacuumShrinksWALFileOnDisk(t *testing.T) {
	dsn := t.TempDir() + "/vac.db"
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.CreateSession(ctx, "big", "", ""); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 1<<20) // 1 MB
	for i := 0; i < 8; i++ {
		if err := s.AppendMessage(ctx, "big", core.NewUser(big)); err != nil {
			t.Fatal(err)
		}
	}
	if _, wal := s.DBFileSizes(); wal == 0 {
		t.Fatal("WAL file empty after bulk writes - the test premise is dead")
	}
	if err := s.RunVacuum(ctx); err != nil {
		t.Fatalf("RunVacuum: %v", err)
	}
	if _, wal := s.DBFileSizes(); wal != 0 {
		t.Fatalf("WAL file %d bytes after TRUNCATE checkpoint, want 0", wal)
	}
}

func TestLegacyTwoColumnIndexRebuildsAtOpen(t *testing.T) {
	dsn := t.TempDir() + "/legacy.db"
	// Build the PRE-summary shape by hand.
	legacy, err := sql.Open("sqlite", dsn+"?_pragma=foreign_keys(1)&_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(fmt.Sprintf(`
CREATE TABLE sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	prompt_tokens INTEGER NOT NULL DEFAULT 0,
	completion_tokens INTEGER NOT NULL DEFAULT 0,
	pinned INTEGER NOT NULL DEFAULT 0,
	archived INTEGER NOT NULL DEFAULT 0,
	title_state INTEGER NOT NULL DEFAULT 0,
	last_read_at TEXT NOT NULL DEFAULT '',
	agent TEXT NOT NULL DEFAULT 'default',
	last_run TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	workspace TEXT NOT NULL DEFAULT ''
);
CREATE TABLE messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	role       TEXT NOT NULL,
	payload    TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE VIRTUAL TABLE messages_fts USING fts5(
	session_id UNINDEXED, payload, content='messages', content_rowid='id'
);
CREATE VIRTUAL TABLE sessions_fts USING fts5(session_id UNINDEXED, label);
CREATE TABLE image_captions (image_id TEXT PRIMARY KEY, caption TEXT, created_at TEXT);
INSERT INTO sessions (id, label, created_at, updated_at)
VALUES ('s-legacy', 'legacy label', '%s', '%s');`, timeAgo(30), timeAgo(3)))
	if err != nil {
		t.Fatalf("legacy schema: %v", err)
	}
	legacy.Close()

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`UPDATE sessions SET summary = 'legacy note about syncthing setup' WHERE id = 's-legacy'`); err != nil {
		t.Fatalf("write summary to migrated row: %v", err)
	}
	res, err := s.SearchSessions(context.Background(), "syncthing")
	if err != nil {
		t.Fatalf("search after rebuild: %v", err)
	}
	if len(res) != 1 || res[0].SessionID != "s-legacy" || !res[0].Summary {
		t.Fatalf("summary search after migration: %+v", res)
	}
	res, err = s.SearchSessions(context.Background(), "legacy label")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || !res[0].Title {
		t.Fatalf("label search after migration: %+v", res)
	}
}

func TestHygieneToolActions(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "a", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, "a", core.NewUser("hello")); err != nil {
		t.Fatal(err)
	}
	ageSession(t, s, "a", 2)
	cfg := DefaultHygiene()
	s.SetHygieneConfig(cfg)
	tool := (&hygieneToolProvider{store: s, providerFn: func() agent.Provider {
		return fakeSummary("The user greeted the assistant; a greeting was returned.")
	}}).Tools()["sessions.hygiene"]

	out, err := tool.Run(ctx, map[string]any{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out, "hygiene: ") || !strings.Contains(out, "1 summarized") {
		t.Errorf("full-pass report: %q", out)
	}

	// An unknown action is refused, not silently run as the full pass.
	if _, err := tool.Run(ctx, map[string]any{"action": "reset"}); err == nil {
		t.Error("unknown action accepted")
	}

	out, err = tool.Run(ctx, map[string]any{"action": "summarize"})
	if err != nil {
		t.Fatalf("summarize action: %v", err)
	}
	if !strings.Contains(out, "0 summarized") {
		t.Errorf("second summarize: %q", out)
	}
}

func TestInsightsCarriesFileSizes(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	in, err := s.ComputeInsights(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if in.DBSizeBytes <= 0 {
		t.Errorf("insights db size %d", in.DBSizeBytes)
	}
	// A WAL that exists after the migrate writes shows up too; do not pin the value.
}

// spySlotProvider records every WithModel derivation.
type spySlotProvider struct {
	agent.Provider // the underlying fake (embedded interface)
	saw            []string
}

// WithModel records the derived model before delegating. The returned provider stays
// the plain fake (the caller streams from it); the spy only needs the derivation trail.
func (p *spySlotProvider) WithModel(model string) agent.Provider {
	p.saw = append(p.saw, model)
	return p.Provider.WithModel(model)
}

func TestSetHygieneConfigGoesLive(t *testing.T) {
	s := newFileStore(t)
	ctx := context.Background()
	for _, name := range []string{"a", "b"} {
		if err := s.CreateSession(ctx, name, "", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, name, core.NewUser("hello")); err != nil {
			t.Fatal(err)
		}
		ageSession(t, s, name, 2)
	}
	fake := fakeSummary("The user greeted the assistant; a greeting was returned.")
	spy := &spySlotProvider{Provider: fake}
	s.SetHygieneConfig(DefaultHygiene()) // the boot section: slot empty
	tool := (&hygieneToolProvider{store: s, providerFn: func() agent.Provider {
		return spy
	}}).Tools()["sessions.hygiene"]

	out, err := tool.Run(ctx, map[string]any{"action": "summarize"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "summarizer model: test-model") {
		t.Errorf("boot consult line: %q", out)
	}
	if len(spy.saw) != 0 {
		t.Errorf("boot consult must not derive a slot: %v", spy.saw)
	}

	// THE flip: the live section swaps.
	s.SetHygieneConfig(HygieneConfig{SummarizerModel: "flip:sweep", SummarizeAfterHours: DefaultSummarizeAfterHours})
	out, err = tool.Run(ctx, map[string]any{"action": "summarize"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "summarizer model: flip:sweep") {
		t.Errorf("post-flip consult line: %q", out)
	}
	if len(spy.saw) != 1 || spy.saw[0] != "flip:sweep" {
		t.Errorf("post-flip consult = %v, want one WithModel(\"flip:sweep\") derivation", spy.saw)
	}
}
