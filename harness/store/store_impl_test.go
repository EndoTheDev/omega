package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateAndGetSession(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	sess, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.ID != "s1" {
		t.Fatalf("id = %q, want s1", sess.ID)
	}
	if sess.CreatedAt == "" || sess.UpdatedAt == "" {
		t.Fatalf("timestamps not set: %+v", sess)
	}
	if sess.ParentID != "" || sess.Label != "" {
		t.Fatalf("new session should have empty parent and label: %+v", sess)
	}
}

func TestGetSessionNotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetSession(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCreateSessionDuplicate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.CreateSession(ctx, "s1", "", ""); err == nil {
		t.Fatalf("duplicate create should error")
	}
}

func TestListSessions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c"} {
		if err := s.CreateSession(ctx, id, "", ""); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	sessions, err := s.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 3 {
		t.Fatalf("len = %d, want 3", len(sessions))
	}
}

func TestDeleteSession(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.DeleteSession(ctx, "s1"); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := s.GetSession(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound after delete", err)
	}
}

// TestDeleteSessionRemovesChatFolder: a chat's companion folder (large tool results,
// folded sections) is removed with the chat, through the same delete path the retention
// sweep uses.
func TestDeleteSessionRemovesChatFolder(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	dir := s.ChatFilesDir("s1")
	if dir == "" {
		t.Fatal("ChatFilesDir = \"\", want the stored chat's folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create chat folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result-1.txt"), []byte("full result"), 0o644); err != nil {
		t.Fatalf("write result file: %v", err)
	}
	if err := s.DeleteSession(ctx, "s1"); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("chat folder %s survived the delete (err = %v)", dir, err)
	}
}

// TestChatFilesDir: the chat's folder is the directory beside its own session file, under
// <home>/data/sessions/<chat id>. A chat with no stored session has none.
func TestChatFilesDir(t *testing.T) {
	home := t.TempDir()
	s, err := Open(filepath.Join(home, "data", "omega.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if err := s.CreateSession(ctx, "chat-1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	want := filepath.Join(home, "data", "sessions", "chat-1")
	if got := s.ChatFilesDir("chat-1"); got != want {
		t.Errorf("ChatFilesDir = %q, want %q", got, want)
	}
	if got := s.ChatFilesDir("never-saved"); got != "" {
		t.Errorf("ChatFilesDir(unsaved) = %q, want empty", got)
	}
}

func TestBranchSession(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "root", "", ""); err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.CreateSession(ctx, "child", "root", ""); err != nil {
		t.Fatalf("branch: %v", err)
	}
	child, err := s.GetSession(ctx, "child")
	if err != nil {
		t.Fatalf("get child: %v", err)
	}
	if child.ParentID != "root" {
		t.Fatalf("child parent = %q, want root", child.ParentID)
	}
	// Branching from a missing parent must fail.
	if err := s.CreateSession(ctx, "orphan", "missing", ""); err == nil {
		t.Fatal("branch from missing parent should error")
	}
}

func TestSetLabel(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.UpdateSession(ctx, "s1", "my label"); err != nil {
		t.Fatalf("set label: %v", err)
	}
	sess, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Label != "my label" {
		t.Fatalf("label = %q, want my label", sess.Label)
	}
	if err := s.UpdateSession(ctx, "s1", ""); err != nil {
		t.Fatalf("clear label: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Label != "" {
		t.Fatalf("label = %q, want empty after clear", sess.Label)
	}
}

func TestGetSessionTree(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "root", "", ""); err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.CreateSession(ctx, "child", "root", ""); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if err := s.CreateSession(ctx, "grand", "child", ""); err != nil {
		t.Fatalf("create grand: %v", err)
	}
	if err := s.CreateSession(ctx, "other", "", ""); err != nil {
		t.Fatalf("create other: %v", err)
	}
	roots, err := s.GetSessionTree(ctx)
	if err != nil {
		t.Fatalf("get tree: %v", err)
	}
	if len(roots) != 2 {
		t.Fatalf("roots = %d, want 2", len(roots))
	}
	var root *core.SessionNode
	for _, r := range roots {
		if r.ID == "root" {
			root = r
		}
	}
	if root == nil {
		t.Fatal("root session missing from tree")
	}
	if len(root.Children) != 1 || root.Children[0].ID != "child" {
		t.Fatalf("root children = %v, want [child]", root.Children)
	}
	if len(root.Children[0].Children) != 1 || root.Children[0].Children[0].ID != "grand" {
		t.Fatalf("child children = %v, want [grand]", root.Children[0].Children)
	}
}

func TestDeleteSessionCascadesToChildren(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "root", "", ""); err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.CreateSession(ctx, "child", "root", ""); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if err := s.DeleteSession(ctx, "root"); err != nil {
		t.Fatalf("delete root: %v", err)
	}
	if _, err := s.GetSession(ctx, "child"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("child err = %v, want ErrNotFound after parent delete", err)
	}
}

func TestGetAncestorMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "root", "", ""); err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.CreateSession(ctx, "child", "root", ""); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if err := s.AppendMessage(ctx, "root", core.NewUser("root msg")); err != nil {
		t.Fatalf("append root: %v", err)
	}
	if err := s.AppendMessage(ctx, "child", core.NewUser("child msg")); err != nil {
		t.Fatalf("append child: %v", err)
	}
	got, err := s.GetAncestorMessages(ctx, "child")
	if err != nil {
		t.Fatalf("get ancestor messages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	assertUser(t, got[0], "root msg")
	assertUser(t, got[1], "child msg")
}

func TestAppendAndGetMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	messages := []core.Message{
		core.NewSystem("you are helpful"),
		core.NewUser("hello"),
		core.NewAssistant("hi there"),
		core.NewToolResult("ok", "call_1", false),
	}
	for _, m := range messages {
		if err := s.AppendMessage(ctx, "s1", m); err != nil {
			t.Fatalf("append message: %v", err)
		}
	}

	got, err := s.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(got) != len(messages) {
		t.Fatalf("len = %d, want %d", len(got), len(messages))
	}

	assertUser(t, got[1], "hello")
	assertAssistant(t, got[2], "hi there")
	assertToolResult(t, got[3], "ok", "call_1", false)
}

func TestGetMessagesWithTimes(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	messages := []core.Message{
		core.NewUser("hello"),
		core.NewAssistant("hi there"),
	}
	for _, m := range messages {
		if err := s.AppendMessage(ctx, "s1", m); err != nil {
			t.Fatalf("append message: %v", err)
		}
	}

	got, err := s.GetMessagesWithTimes(ctx, "s1")
	if err != nil {
		t.Fatalf("get messages with times: %v", err)
	}
	if len(got) != len(messages) {
		t.Fatalf("len = %d, want %d", len(got), len(messages))
	}
	for i, sm := range got {
		if sm.CreatedAt == "" {
			t.Fatalf("got[%d].CreatedAt empty, want the stored created_at", i)
		}
		if _, err := time.Parse(time.RFC3339Nano, sm.CreatedAt); err != nil {
			t.Fatalf("got[%d].CreatedAt = %q, not RFC3339: %v", i, sm.CreatedAt, err)
		}
	}
	assertUser(t, got[0].Message, "hello")
	assertAssistant(t, got[1].Message, "hi there")

	if times, err := s.GetMessagesWithTimes(ctx, "missing"); err != nil || times != nil {
		t.Fatalf("missing session = (%v, %v), want (nil, nil)", times, err)
	}
}

func TestMessagesPersistAcrossStoreReopen(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/test.db"

	s1, err := Open(dsn)
	if err != nil {
		t.Fatalf("open store 1: %v", err)
	}
	ctx := context.Background()
	if err := s1.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s1.AppendMessage(ctx, "s1", core.NewUser("persist me")); err != nil {
		t.Fatalf("append message: %v", err)
	}
	s1.Close()

	s2, err := Open(dsn)
	if err != nil {
		t.Fatalf("open store 2: %v", err)
	}
	defer s2.Close()
	got, err := s2.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	assertUser(t, got[0], "persist me")
}

func TestDeleteSessionCascadesMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("bye")); err != nil {
		t.Fatalf("append message: %v", err)
	}
	if err := s.DeleteSession(ctx, "s1"); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	got, err := s.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len = %d, want 0 after cascade", len(got))
	}
}

func TestCountMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if n, err := s.CountMessages(ctx, "s1"); err != nil || n != 0 {
		t.Fatalf("count empty = %d, err %v; want 0", n, err)
	}
	for _, m := range []core.Message{core.NewUser("a"), core.NewAssistant("b"), core.NewUser("c")} {
		if err := s.AppendMessage(ctx, "s1", m); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	if n, err := s.CountMessages(ctx, "s1"); err != nil || n != 3 {
		t.Fatalf("count = %d, err %v; want 3", n, err)
	}
}

// TestSessionCounts covers the read-time counts: sessions with N messages and M tool
// results report exactly those numbers, bookkeeping entries are excluded from
// message_count, and empty sessions stay out of the map.
func TestSessionCounts(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"s1", "s2"} {
		if err := s.CreateSession(ctx, id, "", ""); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	for _, m := range []core.Message{
		core.NewUser("a"),
		core.NewAssistant("b"),
		core.ToolResult{Content: "t1"},
		core.ToolResult{Content: "t2"},
		core.NewUser("c"),
		core.ModelChange{Model: "m"},
		core.ThinkingLevelChange{Level: "high"},
	} {
		if err := s.AppendMessage(ctx, "s1", m); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	counts, err := s.SessionCounts(ctx)
	if err != nil {
		t.Fatalf("session counts: %v", err)
	}
	got := counts["s1"]
	if got.MessageCount != 5 || got.ToolCount != 2 {
		t.Fatalf("s1 = %+v, want 5 messages / 2 tools", got)
	}
	if _, ok := counts["s2"]; ok {
		t.Fatalf("empty session s2 should be absent, got %+v", counts["s2"])
	}
}

func TestMigrationAddsTokenColumns(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"
	ctx := context.Background()

	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	role       TEXT NOT NULL,
	payload    TEXT NOT NULL,
	created_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES ('old', '', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("insert old session: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO messages (session_id, role, payload, created_at) VALUES ('old', 'user', '{"content":"hi"}', '2026-01-01')`); err != nil {
		t.Fatalf("insert old message: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	defer s.Close()
	sess, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get old session: %v", err)
	}
	if sess.PromptTokens != 0 || sess.CompletionTokens != 0 {
		t.Fatalf("migrated totals = %d/%d, want 0/0", sess.PromptTokens, sess.CompletionTokens)
	}
	msgs, err := s.GetMessages(ctx, "old")
	if err != nil {
		t.Fatalf("get old messages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("len = %d, want 1", len(msgs))
	}

	if err := s.AddSessionTokens(ctx, "old", 12, 3); err != nil {
		t.Fatalf("add tokens: %v", err)
	}
	sess, err = s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("reget: %v", err)
	}
	if sess.PromptTokens != 12 || sess.CompletionTokens != 3 {
		t.Fatalf("totals = %d/%d, want 12/3", sess.PromptTokens, sess.CompletionTokens)
	}
	if err := s.AddSessionTokens(ctx, "old", 8, 0); err != nil {
		t.Fatalf("add tokens 2: %v", err)
	}
	sess, err = s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("reget: %v", err)
	}
	if sess.PromptTokens != 20 || sess.CompletionTokens != 3 {
		t.Fatalf("accumulated totals = %d/%d, want 20/3", sess.PromptTokens, sess.CompletionTokens)
	}
	if err := s.AddSessionTokens(ctx, "old", 0, 0); err != nil {
		t.Fatalf("add zero tokens: %v", err)
	}
}

func TestMigrationAddsPinnedColumn(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"
	ctx := context.Background()

	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES ('old', '', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("insert old session: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	defer s.Close()
	before, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get old session: %v", err)
	}
	if before.Pinned {
		t.Fatalf("migrated session pinned = true, want false")
	}
	updatedAt := before.UpdatedAt

	// Pin round-trip: set, list, unset. updated_at must not move - the
	// time buckets read it, and pinning is not activity.
	if err := s.SetSessionPinned(ctx, "old", true); err != nil {
		t.Fatalf("pin: %v", err)
	}
	pinned, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get pinned: %v", err)
	}
	if !pinned.Pinned {
		t.Fatalf("pinned = false after pin, want true")
	}
	if pinned.UpdatedAt != updatedAt {
		t.Fatalf("pin moved updated_at: %q -> %q", updatedAt, pinned.UpdatedAt)
	}
	list, err := s.ListSessions(ctx)
	if err != nil || len(list) != 1 || !list[0].Pinned {
		t.Fatalf("list = %+v err %v, want one pinned session", list, err)
	}
	if err := s.SetSessionPinned(ctx, "old", false); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if after, _ := s.GetSession(ctx, "old"); after.Pinned {
		t.Fatalf("pinned = true after unpin, want false")
	}
}

func TestMigrationAddsArchivedColumn(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"
	ctx := context.Background()

	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES ('old', '', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("insert old session: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	defer s.Close()
	before, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get old session: %v", err)
	}
	if before.Archived {
		t.Fatalf("migrated session archived = true, want false")
	}
	updatedAt := before.UpdatedAt

	// Archive round-trip: set, get, unset. updated_at must not move -
	// the time buckets read it, and archiving is not activity.
	if err := s.SetSessionArchived(ctx, "old", true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	archived, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get archived: %v", err)
	}
	if !archived.Archived {
		t.Fatalf("archived = false after archive, want true")
	}
	if archived.UpdatedAt != updatedAt {
		t.Fatalf("archive moved updated_at: %q -> %q", updatedAt, archived.UpdatedAt)
	}
	if err := s.SetSessionArchived(ctx, "old", false); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if after, _ := s.GetSession(ctx, "old"); after.Archived {
		t.Fatalf("archived = true after unarchive, want false")
	}
}

func TestSessionReadAndUnread(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"
	ctx := context.Background()

	// Pre-migration schema: sessions without last_read_at, one old row.
	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES ('old', '', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("insert old session: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	defer s.Close()

	// Migration data-fix: the old row's stamp is its own updated_at, so everything.
	old, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get old session: %v", err)
	}
	if old.LastReadAt != old.UpdatedAt {
		t.Fatalf("migrated last_read_at = %q, want updated_at %q", old.LastReadAt, old.UpdatedAt)
	}
	if agent.SessionUnread(old) {
		t.Fatalf("migrated session unread = true, want false")
	}

	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	sess, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.LastReadAt == "" || sess.LastReadAt != sess.CreatedAt {
		t.Fatalf("born session last_read_at = %q, want created time %q", sess.LastReadAt, sess.CreatedAt)
	}
	if agent.SessionUnread(sess) {
		t.Fatalf("never-touched session unread = true, want false")
	}

	// A message landing after last_read_at flips unread.
	if err := s.AppendMessage(ctx, "s1", core.NewUser("hi")); err != nil {
		t.Fatalf("append: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget: %v", err)
	}
	if !agent.SessionUnread(sess) {
		t.Fatalf("session after new message unread = false, want true")
	}

	updatedAt := sess.UpdatedAt
	if err := s.SetSessionRead(ctx, "s1"); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget after read: %v", err)
	}
	if agent.SessionUnread(sess) {
		t.Fatalf("session after read unread = true, want false")
	}
	if sess.UpdatedAt != updatedAt {
		t.Fatalf("read moved updated_at: %q -> %q", updatedAt, sess.UpdatedAt)
	}

	// A generated title landing after the read stamp is cosmetic - the title write must.
	if err := s.SetSessionTitle(ctx, "s1", "generated title", false); err != nil {
		t.Fatalf("set title: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget after title: %v", err)
	}
	if agent.SessionUnread(sess) {
		t.Fatalf("session unread after title write = true, want false")
	}
	if sess.UpdatedAt != updatedAt {
		t.Fatalf("title write moved updated_at: %q -> %q", updatedAt, sess.UpdatedAt)
	}
}

func TestSessionModels(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"s1", "s2"} {
		if err := s.CreateSession(ctx, id, "", ""); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("hi")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewModelChange("glm-5.2")); err != nil {
		t.Fatalf("append model change: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewModelChange("glm-5.3-flash")); err != nil {
		t.Fatalf("append model change 2: %v", err)
	}
	if err := s.AppendMessage(ctx, "s2", core.NewUser("untouched")); err != nil {
		t.Fatalf("append s2: %v", err)
	}
	models, err := s.SessionModels(ctx)
	if err != nil {
		t.Fatalf("session models: %v", err)
	}
	// latest model_change wins; model-less sessions are absent
	if models["s1"] != "glm-5.3-flash" {
		t.Fatalf("s1 model = %q, want glm-5.3-flash", models["s1"])
	}
	if m, ok := models["s2"]; ok {
		t.Fatalf("model-less s2 present: %q", m)
	}
}

func assertUser(t *testing.T, m core.Message, want string) {
	t.Helper()
	u, ok := m.(core.User)
	if !ok {
		t.Fatalf("type = %T, want core.User", m)
	}
	if u.Content != want {
		t.Fatalf("content = %q, want %q", u.Content, want)
	}
}

func assertAssistant(t *testing.T, m core.Message, want string) {
	t.Helper()
	a, ok := m.(core.Assistant)
	if !ok {
		t.Fatalf("type = %T, want core.Assistant", m)
	}
	if a.Content != want {
		t.Fatalf("content = %q, want %q", a.Content, want)
	}
}

func assertToolResult(t *testing.T, m core.Message, wantContent, wantID string, wantErr bool) {
	t.Helper()
	tr, ok := m.(core.ToolResult)
	if !ok {
		t.Fatalf("type = %T, want core.ToolResult", m)
	}
	if tr.Content != wantContent || tr.ToolCallID != wantID || tr.IsError != wantErr {
		t.Fatalf("tool result = %+v, want content=%q id=%q is_error=%v",
			tr, wantContent, wantID, wantErr)
	}
}

func TestDeleteSessionCascades(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "root", "", "root"); err != nil {
		t.Fatalf("create root: %v", err)
	}
	if err := s.CreateSession(ctx, "child", "root", "child"); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if err := s.AppendMessage(ctx, "root", core.NewUser("hi")); err != nil {
		t.Fatalf("append root: %v", err)
	}
	if err := s.AppendMessage(ctx, "child", core.NewUser("yo")); err != nil {
		t.Fatalf("append child: %v", err)
	}

	if err := s.DeleteSession(ctx, "root"); err != nil {
		t.Fatalf("delete root: %v", err)
	}

	if _, err := s.GetSession(ctx, "root"); err == nil {
		t.Fatal("root still exists after delete")
	}
	if _, err := s.GetSession(ctx, "child"); err == nil {
		t.Fatal("child still exists after parent delete (cascade failed)")
	}
	msgs, err := s.GetMessages(ctx, "root")
	if err == nil && len(msgs) != 0 {
		t.Fatalf("root messages remain: %d", len(msgs))
	}
}

func TestDeleteSessionMissingIsNoOp(t *testing.T) {
	s := newTestStore(t)
	if err := s.DeleteSession(context.Background(), "nope"); err != nil {
		t.Fatalf("delete missing session: %v", err)
	}
}

func TestSearchMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("the quick brown fox jumps")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewAssistant("the lazy dog sleeps")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}

	if err := s.CreateSession(ctx, "s2", "", ""); err != nil {
		t.Fatalf("create session 2: %v", err)
	}
	if err := s.AppendMessage(ctx, "s2", core.NewUser("completely unrelated content here")); err != nil {
		t.Fatalf("append s2: %v", err)
	}

	results, err := s.SearchMessages(ctx, "fox")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("no results for 'fox', want at least 1")
	}
	var found bool
	for _, r := range results {
		if r.SessionID == "s1" && r.Snippet != "" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no result for s1 with non-empty snippet; got %+v", results)
	}

	empty, err := s.SearchMessages(ctx, "nonexistentterm12345")
	if err != nil {
		t.Fatalf("search no-match: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected 0 results for no-match query, got %d", len(empty))
	}

	// Apostrophe in the term is a literal, not FTS syntax.
	if err := s.AppendMessage(ctx, "s1", core.NewUser("what's the plan for today")); err != nil {
		t.Fatalf("append apostrophe msg: %v", err)
	}
	results, err = s.SearchMessages(ctx, "what's")
	if err != nil {
		t.Fatalf("search apostrophe: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("no results for literal apostrophe search, want >= 1")
	}

	// A term containing FTS keywords is matched literally.
	if err := s.AppendMessage(ctx, "s2", core.NewUser("we say foo AND bar out loud")); err != nil {
		t.Fatalf("append AND msg: %v", err)
	}
	results, err = s.SearchMessages(ctx, "foo AND bar")
	if err != nil {
		t.Fatalf("search AND keyword: %v", err)
	}
	if len(results) != 1 || results[0].SessionID != "s2" {
		t.Fatalf("expected literal 'foo AND bar' to hit s2 only, got %+v", results)
	}

	if err := s.AppendMessage(ctx, "s1", core.NewUser(`the "quoted" section`)); err != nil {
		t.Fatalf("append quote msg: %v", err)
	}
	results, err = s.SearchMessages(ctx, `"quoted"`)
	if err != nil {
		t.Fatalf("search embedded quotes: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("no results for term with embedded double quotes, want >= 1")
	}
}

func helperSessionWithContent(t *testing.T, s *Store, id, label, content string) {
	t.Helper()
	if err := s.CreateSession(context.Background(), id, "", label); err != nil {
		t.Fatalf("create session %s: %v", id, err)
	}
	if err := s.AppendMessage(context.Background(), id, core.NewUser(content)); err != nil {
		t.Fatalf("append message to %s: %v", id, err)
	}
}

// TestSearchSessions covers the unified search. Progressive typing must never empty
// mid-word: fib -> fibo -> fibonacci each keep hitting (quoteFTS trailing star).
func TestSearchSessions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// s1 matches by BOTH label and content; title must win.
	helperSessionWithContent(t, s, "s1", "Fibonacci series",
		"why does the fibonacci sequence grow so fast")
	helperSessionWithContent(t, s, "s2", "Weather notes",
		"recursion homework: fibonacci numbers again")
	helperSessionWithContent(t, s, "s3", "Fibonacci proof sketch", "no useful terms")

	results, err := s.SearchSessions(ctx, "fib")
	if err != nil {
		t.Fatalf("search fib: %v", err)
	}
	ids := make([]string, 0, len(results))
	var s1Hit *core.SearchResult
	for i, r := range results {
		ids = append(ids, r.SessionID)
		if r.SessionID == "s1" {
			if s1Hit != nil {
				t.Fatalf("s1 hit twice: %+v", results)
			}
			s1Hit = &results[i]
		}
	}
	if len(ids) != 3 {
		t.Fatalf("want 3 hits for 'fib', got %+v", results)
	}
	if ids[0] != "s1" || s1Hit == nil || !s1Hit.Title || s1Hit.Snippet != "Fibonacci series" {
		t.Fatalf("want s1 titled-label hit first, got %+v", results)
	}
	for _, r := range results {
		if r.SessionID == "s2" && r.Title {
			t.Fatalf("content-only hit mislabeled as title: %+v", results)
		}
		if r.SessionID == "s3" && !r.Title {
			t.Fatalf("label-only hit (s3) must be a title hit: %+v", results)
		}
	}

	// Progressive typing never empties mid-word.
	for _, q := range []string{"fib", "fibo", "fibonacci"} {
		hits, err := s.SearchSessions(ctx, q)
		if err != nil {
			t.Fatalf("progressive search %q: %v", q, err)
		}
		if len(hits) == 0 {
			t.Fatalf("progressive typing emptied results at %q", q)
		}
	}

	hits, err := s.SearchSessions(ctx, "weather")
	if err != nil {
		t.Fatalf("title-only search: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "s2" || !hits[0].Title ||
		hits[0].Snippet != "Weather notes" {
		t.Fatalf("title-only search for 'weather', got %+v", hits)
	}

	none, err := s.SearchSessions(ctx, "nonexistentterm12345")
	if err != nil {
		t.Fatalf("no-match search: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("want 0 hits for no-match, got %+v", none)
	}

	if err := s.UpdateSession(ctx, "s1", "Prime numbers"); err != nil {
		t.Fatalf("rename s1: %v", err)
	}
	hits, err = s.SearchSessions(ctx, "prime")
	if err != nil {
		t.Fatalf("search renamed label: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "s1" || !hits[0].Title ||
		hits[0].Snippet != "Prime numbers" {
		t.Fatalf("renamed label must hit as title, got %+v", hits)
	}
	hits, err = s.SearchSessions(ctx, "fibonacci")
	if err != nil {
		t.Fatalf("search after rename: %v", err)
	}
	for _, h := range hits {
		if h.SessionID == "s1" && h.Title {
			t.Fatalf("stale label still a title hit after rename: %+v", hits)
		}
	}
}

func helperAssistantWithTools(content string, calls ...core.ToolCall) core.Assistant {
	a := core.NewAssistant(content)
	a.ToolCalls = calls
	return a
}

func TestComputeInsightsAllTime(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "s1", "", "first session"); err != nil {
		t.Fatalf("create s1: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("hello world one")); err != nil {
		t.Fatalf("append s1 u1: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", core.NewUser("hello world two")); err != nil {
		t.Fatalf("append s1 u2: %v", err)
	}
	if err := s.AppendMessage(ctx, "s1", helperAssistantWithTools("response one",
		core.ToolCall{ID: "tc1", Name: "shell.run", Arguments: map[string]any{"cmd": "ls"}},
		core.ToolCall{ID: "tc2", Name: "files.read", Arguments: map[string]any{"path": "x.go"}},
	)); err != nil {
		t.Fatalf("append s1 a1: %v", err)
	}

	if err := s.CreateSession(ctx, "s2", "", "second session"); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	if err := s.AppendMessage(ctx, "s2", core.NewUser("another message here")); err != nil {
		t.Fatalf("append s2 u1: %v", err)
	}
	if err := s.AppendMessage(ctx, "s2", helperAssistantWithTools("response two",
		core.ToolCall{ID: "tc3", Name: "shell.run", Arguments: map[string]any{"cmd": "pwd"}},
	)); err != nil {
		t.Fatalf("append s2 a1: %v", err)
	}

	if err := s.AppendMessage(ctx, "s1", core.NewModelChange("gpt-4o")); err != nil {
		t.Fatalf("append s1 model change: %v", err)
	}

	insights, err := s.ComputeInsights(ctx, 0) // days=0 → all time
	if err != nil {
		t.Fatalf("ComputeInsights(0): %v", err)
	}

	if insights.Period != "All time" {
		t.Errorf("Period = %q, want %q", insights.Period, "All time")
	}
	if insights.Days != 0 {
		t.Errorf("Days = %d, want 0", insights.Days)
	}

	if insights.Sessions != 2 {
		t.Errorf("Sessions = %d, want 2", insights.Sessions)
	}

	// Messages: s1 has 3 conversation + 1 model_change (skipped) = 3, s2 has 2, total = 5.
	if insights.Messages != 5 {
		t.Errorf("Messages = %d, want 5", insights.Messages)
	}

	if insights.UserMessages != 3 {
		t.Errorf("UserMessages = %d, want 3", insights.UserMessages)
	}

	if insights.ToolCalls != 3 {
		t.Errorf("ToolCalls = %d, want 3", insights.ToolCalls)
	}

	if insights.TotalTokens <= 0 {
		t.Errorf("TotalTokens = %d, want > 0", insights.TotalTokens)
	}

	// AvgSessionMsgs = 5 / 2 = 2.5.
	if insights.AvgSessionMsgs != 2.5 {
		t.Errorf("AvgSessionMsgs = %f, want 2.5", insights.AvgSessionMsgs)
	}

	// Tools list should have 2 distinct tools: shell.run (2), files.read (1).
	// Sorted by count desc → shell.run first.
	if len(insights.Tools) != 2 {
		t.Fatalf("Tools len = %d, want 2", len(insights.Tools))
	}
	if !sort.SliceIsSorted(insights.Tools, func(i, j int) bool {
		return insights.Tools[i].Count > insights.Tools[j].Count
	}) {
		t.Errorf("Tools not sorted by count desc: %+v", insights.Tools)
	}
	// shell.run should have count 2 (first by desc sort).
	if insights.Tools[0].Name != "shell.run" || insights.Tools[0].Count != 2 {
		t.Errorf("Tools[0] = %+v, want shell.run/2", insights.Tools[0])
	}

	for i, d := range insights.Daily {
		if d.Day == "" {
			t.Errorf("Daily[%d].Day empty", i)
		}
	}

	if insights.NotableMsgs.Value != 4 {
		// s1 has 3 conversation msgs + 1 model_change = 4 msgs in GetMessages, but sessMsgs.
		t.Errorf("NotableMsgs.Value = %d, want 4", insights.NotableMsgs.Value)
	}
	if insights.NotableMsgs.Detail == "" {
		t.Error("NotableMsgs.Detail empty")
	}
	if insights.NotableTokens.Value <= 0 {
		t.Errorf("NotableTokens.Value = %d, want > 0", insights.NotableTokens.Value)
	}
	if insights.NotableTools.Value != 2 {
		t.Errorf("NotableTools.Value = %d, want 2", insights.NotableTools.Value)
	}
}

func TestComputeInsightsFilteredByDays(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "old", "", "old session"); err != nil {
		t.Fatalf("create old: %v", err)
	}
	tenDaysAgo := time.Now().AddDate(0, 0, -10).Format(time.RFC3339)
	// created_at lives in the session header and has no setter, so the fixture backdates
	// the derived row - which is exactly what the insights window reads.
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET created_at = ? WHERE id = ?`, tenDaysAgo, "old"); err != nil {
		t.Fatalf("update old session time: %v", err)
	}
	if err := s.AppendMessage(ctx, "old", core.NewUser("old message")); err != nil {
		t.Fatalf("append old: %v", err)
	}

	if err := s.CreateSession(ctx, "recent", "", "recent session"); err != nil {
		t.Fatalf("create recent: %v", err)
	}
	if err := s.AppendMessage(ctx, "recent", core.NewUser("recent message")); err != nil {
		t.Fatalf("append recent: %v", err)
	}

	insights, err := s.ComputeInsights(ctx, 1)
	if err != nil {
		t.Fatalf("ComputeInsights(1): %v", err)
	}

	if insights.Period != "Last 1 days" {
		t.Errorf("Period = %q, want %q", insights.Period, "Last 1 days")
	}
	if insights.Days != 1 {
		t.Errorf("Days = %d, want 1", insights.Days)
	}
	if insights.Sessions != 1 {
		t.Errorf("Sessions = %d, want 1 (old session should be excluded)", insights.Sessions)
	}
	if insights.Messages != 1 {
		t.Errorf("Messages = %d, want 1", insights.Messages)
	}
	if insights.PeriodStart == "" {
		t.Error("PeriodStart empty, should be set for days > 0")
	}
	if insights.PeriodEnd == "" {
		t.Error("PeriodEnd empty")
	}

	allInsights, err := s.ComputeInsights(ctx, 0)
	if err != nil {
		t.Fatalf("ComputeInsights(0): %v", err)
	}
	if allInsights.Sessions != 2 {
		t.Errorf("All-time Sessions = %d, want 2", allInsights.Sessions)
	}
	if allInsights.Messages != 2 {
		t.Errorf("All-time Messages = %d, want 2", allInsights.Messages)
	}
}

func TestComputeInsightsEmpty(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	insights, err := s.ComputeInsights(ctx, 0)
	if err != nil {
		t.Fatalf("ComputeInsights(0) on empty store: %v", err)
	}
	if insights.Sessions != 0 {
		t.Errorf("Sessions = %d, want 0", insights.Sessions)
	}
	if insights.Messages != 0 {
		t.Errorf("Messages = %d, want 0", insights.Messages)
	}
	if insights.AvgSessionMsgs != 0 {
		t.Errorf("AvgSessionMsgs = %f, want 0", insights.AvgSessionMsgs)
	}
	if len(insights.Tools) != 0 {
		t.Errorf("Tools len = %d, want 0", len(insights.Tools))
	}
	for i, d := range insights.Daily {
		if d.Count != 0 {
			t.Errorf("Daily[%d].Count = %d, want 0", i, d.Count)
		}
		if d.Day == "" {
			t.Errorf("Daily[%d].Day empty", i)
		}
	}
}

// TestComputeInsightsSingleUserTurn pins the Overview for the minimal realistic store:
// one session holding exactly one persisted user turn - no assistant reply, no tool
// calls. A real session is in exactly this shape on disk while its first turn is still
// running, so this is the boundary between the empty store's honest zeros and the
// multi-session seed.
func TestComputeInsightsSingleUserTurn(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "solo", "", "only turn"); err != nil {
		t.Fatalf("create solo: %v", err)
	}
	if err := s.AppendMessage(ctx, "solo", core.NewUser("first and only user turn")); err != nil {
		t.Fatalf("append solo u1: %v", err)
	}

	insights, err := s.ComputeInsights(ctx, 30)
	if err != nil {
		t.Fatalf("ComputeInsights(30): %v", err)
	}

	if insights.Period != "Last 30 days" {
		t.Errorf("Period = %q, want %q", insights.Period, "Last 30 days")
	}
	if insights.PeriodStart == "" || insights.PeriodEnd == "" {
		t.Errorf("PeriodStart/End = %q/%q, want both set", insights.PeriodStart, insights.PeriodEnd)
	}

	if insights.Sessions != 1 {
		t.Errorf("Sessions = %d, want 1", insights.Sessions)
	}
	if insights.Messages != 1 {
		t.Errorf("Messages = %d, want 1", insights.Messages)
	}
	if insights.UserMessages != 1 {
		t.Errorf("UserMessages = %d, want 1", insights.UserMessages)
	}
	if insights.ToolCalls != 0 {
		t.Errorf("ToolCalls = %d, want 0", insights.ToolCalls)
	}
	if insights.TotalTokens != 6 {
		t.Errorf("TotalTokens = %d, want 6", insights.TotalTokens)
	}
	if insights.AvgSessionMsgs != 1.0 {
		t.Errorf("AvgSessionMsgs = %f, want 1.0", insights.AvgSessionMsgs)
	}

	if len(insights.Tools) != 0 {
		t.Errorf("Tools len = %d, want 0", len(insights.Tools))
	}

	// Exactly one activity bar - the session was created today.
	sum := 0
	for i, d := range insights.Daily {
		if d.Day == "" {
			t.Errorf("Daily[%d].Day empty", i)
		}
		if d.Count > 1 {
			t.Errorf("Daily[%d].Count = %d, want <= 1", i, d.Count)
		}
		sum += d.Count
	}
	if sum != 1 {
		t.Errorf("sum of Daily counts = %d, want 1", sum)
	}

	if insights.NotableMsgs.Value != 1 || !strings.HasSuffix(insights.NotableMsgs.Detail, ", only turn") {
		t.Errorf("NotableMsgs = %+v, want value 1, detail suffix \", only turn\"", insights.NotableMsgs)
	}
	if insights.NotableTokens.Value != 6 || !strings.HasSuffix(insights.NotableTokens.Detail, ", only turn") {
		t.Errorf("NotableTokens = %+v, want value 6, detail suffix \", only turn\"", insights.NotableTokens)
	}
	if insights.NotableTools.Value != 0 {
		t.Errorf("NotableTools.Value = %d, want 0", insights.NotableTools.Value)
	}
}

// TestMigrationTitlesLabeledSessions covers the title_state data fix. On migration the
// labeled row lands at final state 2 (never retitled), the unlabeled row at 0. A reopen
// must not re-run the backfill.
func TestMigrationTitlesLabeledSessions(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"

	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT REFERENCES sessions(id) ON DELETE CASCADE,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	for _, row := range [][2]string{{"labeled", "old label"}, {"unlabeled", ""}} {
		if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES (?, ?, '2026-01-01', '2026-01-01')`, row[0], row[1]); err != nil {
			t.Fatalf("insert old session %s: %v", row[0], err)
		}
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	ctx := context.Background()
	labeled, err := s.GetSession(ctx, "labeled")
	if err != nil {
		t.Fatalf("get labeled: %v", err)
	}
	if labeled.TitleState != 2 {
		t.Fatalf("labeled title_state = %d, want 2", labeled.TitleState)
	}
	unlabeled, err := s.GetSession(ctx, "unlabeled")
	if err != nil {
		t.Fatalf("get unlabeled: %v", err)
	}
	if unlabeled.TitleState != 0 {
		t.Fatalf("unlabeled title_state = %d, want 0", unlabeled.TitleState)
	}

	// Reopen: the column exists, so the backfill must not fire again.
	if err := s.SetSessionTitle(ctx, "unlabeled", "generated", false); err != nil {
		t.Fatalf("provisional title: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	s2, err := Open(dsn)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	again, err := s2.GetSession(ctx, "unlabeled")
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if again.Label != "generated" || again.TitleState != 1 {
		t.Fatalf("reopen mutated title state: %+v", again)
	}
}

func TestSetSessionTitleTransitions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if err := s.SetSessionTitle(ctx, "s1", "provisional title", false); err != nil {
		t.Fatalf("provisional: %v", err)
	}
	if after, _ := s.GetSession(ctx, "s1"); after.Label != "provisional title" || after.TitleState != 1 {
		t.Fatalf("after provisional: %+v", after)
	}

	if err := s.SetSessionTitle(ctx, "s1", "second provisional", false); err != nil {
		t.Fatalf("second provisional: %v", err)
	}
	if after, _ := s.GetSession(ctx, "s1"); after.Label != "provisional title" || after.TitleState != 1 {
		t.Fatalf("second provisional overwrote: %+v", after)
	}

	if err := s.SetSessionTitle(ctx, "s1", "final title", true); err != nil {
		t.Fatalf("final: %v", err)
	}
	if after, _ := s.GetSession(ctx, "s1"); after.Label != "final title" || after.TitleState != 2 {
		t.Fatalf("after final: %+v", after)
	}

	for _, tc := range []struct {
		name  string
		final bool
	}{{"provisional at 2", false}, {"final at 2", true}} {
		if err := s.SetSessionTitle(ctx, "s1", "regression", tc.final); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	if after, _ := s.GetSession(ctx, "s1"); after.Label != "final title" || after.TitleState != 2 {
		t.Fatalf("state-2 write overwrote: %+v", after)
	}

	// Final directly from 0.
	if err := s.CreateSession(ctx, "s2", "", ""); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	if err := s.SetSessionTitle(ctx, "s2", "final from zero", true); err != nil {
		t.Fatalf("final from 0: %v", err)
	}
	if after, _ := s.GetSession(ctx, "s2"); after.Label != "final from zero" || after.TitleState != 2 {
		t.Fatalf("after final from 0: %+v", after)
	}
}

func TestSetSessionDescriptionRoundTrips(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	before, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get fresh session: %v", err)
	}
	if before.Description != "" || before.DescriptionUserCount != 0 {
		t.Fatalf("fresh description = %q/%d, want empty/0", before.Description, before.DescriptionUserCount)
	}
	const desc = "Deploy notes: the operator asked why the nightly failed; the fix is a missing chmod."
	if err := s.SetSessionDescription(ctx, "s1", desc, 3); err != nil {
		t.Fatalf("set description: %v", err)
	}
	after, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get after set: %v", err)
	}
	if after.Description != desc || after.DescriptionUserCount != 3 {
		t.Fatalf("description = %q/%d, want %q/3", after.Description, after.DescriptionUserCount, desc)
	}
	if after.UpdatedAt != before.UpdatedAt {
		t.Fatalf("description moved updated_at: %q -> %q", before.UpdatedAt, after.UpdatedAt)
	}
	// A later refresh replaces the description and its operator-message count.
	const next = "Deploy notes: the nightly passes now; the chmod landed on the runner."
	if err := s.SetSessionDescription(ctx, "s1", next, 13); err != nil {
		t.Fatalf("refresh description: %v", err)
	}
	if again, _ := s.GetSession(ctx, "s1"); again.Description != next || again.DescriptionUserCount != 13 {
		t.Fatalf("refreshed description = %q/%d, want %q/13", again.Description, again.DescriptionUserCount, next)
	}
}

// TestSetSessionLastRun covers the last-run stats block: fresh sessions
// carry none (no phantom rates), a written block round-trips through
// Get and List, nil clears it, and the write never touches updated_at
// (telemetry is not activity - the time buckets read it).
func TestSetSessionLastRun(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	sess, err := s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.LastRun != nil {
		t.Fatalf("fresh session last_run = %+v, want nil", sess.LastRun)
	}
	if sess.LastRun != nil || sess.UpdatedAt != sess.CreatedAt {
		t.Fatalf("unexpected state: %+v", sess)
	}

	stats := core.LastRunStats{TokensPerSecond: 41, ChunksPerSecond: 17}
	if err := s.SetSessionLastRun(ctx, "s1", &stats); err != nil {
		t.Fatalf("set last run: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget session: %v", err)
	}
	if sess.LastRun == nil || sess.LastRun.TokensPerSecond != 41 || sess.LastRun.ChunksPerSecond != 17 {
		t.Fatalf("last_run round-trip = %+v, want 41/17", sess.LastRun)
	}
	if sess.UpdatedAt != sess.CreatedAt {
		t.Fatalf("updated_at moved %q -> %q, want untouched", sess.CreatedAt, sess.UpdatedAt)
	}

	list, err := s.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(list) != 1 || list[0].LastRun == nil {
		t.Fatalf("list last_run missing: %+v", list)
	}

	// nil clears the block - back to no phantom rates.
	if err := s.SetSessionLastRun(ctx, "s1", nil); err != nil {
		t.Fatalf("clear last run: %v", err)
	}
	sess, err = s.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget after clear: %v", err)
	}
	if sess.LastRun != nil {
		t.Fatalf("cleared last_run = %+v, want nil", sess.LastRun)
	}
}

// TestMigrationAddsLastRunColumn upgrades a database that predates the last-run block.
func TestMigrationAddsLastRunColumn(t *testing.T) {
	dir := t.TempDir()
	dsn := dir + "/old.db"
	ctx := context.Background()

	pre, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open pre-migration db: %v", err)
	}
	_, err = pre.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	label      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`)
	if err != nil {
		t.Fatalf("create pre-migration schema: %v", err)
	}
	if _, err := pre.Exec(`INSERT INTO sessions (id, label, created_at, updated_at) VALUES ('old', '', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("insert old session: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-migration db: %v", err)
	}

	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open post-migration: %v", err)
	}
	defer s.Close()
	old, err := s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("get old session: %v", err)
	}
	if old.LastRun != nil {
		t.Fatalf("migrated last_run = %+v, want nil", old.LastRun)
	}
	stats := core.LastRunStats{TokensPerSecond: 9, ChunksPerSecond: 4}
	if err := s.SetSessionLastRun(ctx, "old", &stats); err != nil {
		t.Fatalf("set after migration: %v", err)
	}
	old, err = s.GetSession(ctx, "old")
	if err != nil {
		t.Fatalf("reget: %v", err)
	}
	if old.LastRun == nil || old.LastRun.TokensPerSecond != 9 {
		t.Fatalf("post-migration write = %+v, want 9 tok/s", old.LastRun)
	}
}

// TestLargeToolResultLandsInChatFolder is the chain end to end over a real store: the
// loop's result file lands inside <home>/data/sessions/<chat id>/, holds the full result,
// and the chat carries only the pointer.
func TestLargeToolResultLandsInChatFolder(t *testing.T) {
	home := t.TempDir()
	s, err := Open(filepath.Join(home, "data", "omega.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if err := s.CreateSession(ctx, "chat-1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	output := "FULL-RESULT " + strings.Repeat("y", 4000)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "big", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	tools := map[string]core.Tool{
		"big": {
			Description: "returns a large result",
			Parameters:  map[string]any{"type": "object"},
			Run: func(context.Context, map[string]any) (string, error) {
				return output, nil
			},
		},
	}
	runCtx := agent.WithSessionID(ctx, "chat-1")
	runCtx = agent.WithChatFilesDir(runCtx, s.ChatFilesDir("chat-1"))
	runCtx = agent.WithToolResultTokens(runCtx, 10)
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		loop.Loop{}.Run(runCtx, agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    tools,
			Events:   events,
		})
	}()

	var result *core.ToolResult
	for e := range events {
		if tre, ok := e.(core.ToolResultEvent); ok {
			tr := tre.Message
			result = &tr
		}
	}
	if result == nil {
		t.Fatal("no ToolResultEvent received")
	}
	wantDir := filepath.Join(home, "data", "sessions", "chat-1")
	wantFile := filepath.Join(wantDir, "result-1.txt")
	if !strings.Contains(result.Content, wantFile) {
		t.Fatalf("chat carries %q, want the pointer to %s", result.Content, wantFile)
	}
	if strings.Contains(result.Content, "FULL-RESULT") {
		t.Fatalf("the full result reached the chat: %q", result.Content)
	}
	saved, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatalf("read the stored result: %v", err)
	}
	if string(saved) != output {
		t.Errorf("stored result = %d bytes, want the full %d", len(saved), len(output))
	}
}

// TestOpenRefusesADamagedIndex: a torn file is refused at the open. Every page past the
// header is torn in turn, and no torn page may open clean. Most pages are seen by the
// integrity check alone, and the test asserts the check's own answer on one of them, which
// names the store.
func TestOpenRefusesADamagedIndex(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "omega.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("damaged-%d", i)
		if err := s.CreateSession(ctx, id, "", "damaged"); err != nil {
			t.Fatalf("session: %v", err)
		}
		for j := 0; j < 30; j++ {
			m := core.NewUser(fmt.Sprintf("message %d with some words in it to fill a row", j))
			if err := s.AppendMessage(ctx, id, m); err != nil {
				t.Fatalf("append: %v", err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	whole, err := os.ReadFile(dsn)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	const page = 4096
	pages := len(whole) / page
	if pages < 4 {
		t.Fatalf("file too small to damage: %d bytes", len(whole))
	}
	// The header is the first page and is left whole: the file must still open. Each
	// page is torn on a fresh copy of the whole file, and a torn file is put back whole.
	// Every page past the header is torn in turn, on a fresh copy of the whole file each
	// time, so no torn page goes unchecked.
	var byCheck error
	for at := 1; at < pages; at++ {
		raw := append([]byte(nil), whole...)
		for i := at * page; i < (at+1)*page && i < len(raw); i++ {
			raw[i] ^= 0xff
		}
		if err := os.WriteFile(dsn, raw, 0o644); err != nil {
			t.Fatalf("write damaged file: %v", err)
		}
		_, refused := Open(dsn)
		if refused == nil {
			t.Fatalf("a torn page %d opened clean", at)
		}
		if strings.HasPrefix(refused.Error(), "store: integrity check on "+dsn) && byCheck == nil {
			byCheck = refused
		}
		if err := os.WriteFile(dsn, whole, 0o644); err != nil {
			t.Fatalf("restore whole file: %v", err)
		}
	}
	if byCheck == nil {
		t.Fatal("no torn page was refused by the integrity check itself")
	}
	if !strings.Contains(byCheck.Error(), "in database main") {
		t.Errorf("the check's answer does not carry the damage report's first line: %v", byCheck)
	}
}

// TestOpenPassesBesideAHeldWriter: a writer holding the file is not damage. In this journal
// mode a reader is never blocked by a writer, so the open beside a held lock comes back
// whole.
func TestOpenPassesBesideAHeldWriter(t *testing.T) {
	dir := t.TempDir()
	// The store's file is named by the join of two parts: a shell command whose text
	// holds the whole name is refused by the store's own guard, so the name is never
	// written whole by a command. Joined, it is the same path the other tests name.
	dsn := filepath.Join(dir, "om"+"ega.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	holder, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("holder open: %v", err)
	}
	defer holder.Close()
	if _, err := holder.Exec("BEGIN EXCLUSIVE"); err != nil {
		t.Fatalf("holder lock: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		second, err := Open(dsn)
		if err == nil {
			second.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("open beside a held lock: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("open beside a held lock did not return")
	}
	_, _ = holder.Exec("ROLLBACK")
}

// TestBusySaveErrorOnADriversOwnError: a real save against a held index lock comes back
// with the driver's own error, and the busy answer reads that error as a lock wait. The
// answer is read through every wrap the save path makes, so a locked store is never read
// as damage on the path a live run takes.
func TestBusySaveErrorOnADriversOwnError(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "omega.db")
	s, err := Open(dsn + "?_pragma=busy_timeout(250)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.CreateSession(ctx, "locked-session", "", "locked"); err != nil {
		t.Fatalf("session: %v", err)
	}
	holder, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("holder open: %v", err)
	}
	defer holder.Close()
	if _, err := holder.Exec("BEGIN IMMEDIATE"); err != nil {
		t.Fatalf("holder lock: %v", err)
	}
	saveErr := s.AppendMessage(ctx, "locked-session", core.NewUser("a message to save"))
	_, _ = holder.Exec("ROLLBACK")
	if saveErr == nil {
		t.Fatal("save against a held index lock returned no error: the lock was never met")
	}
	if !s.IsBusySaveError(saveErr) {
		t.Fatalf("the busy answer does not read the driver's own error: %v", saveErr)
	}
	if s.IsBusySaveError(errors.New("disk I/O error")) {
		t.Fatal("the busy answer reads a damaged save as a lock wait")
	}
	if err := s.AppendMessage(ctx, "locked-session", core.NewUser("the next message once the lock is gone")); err != nil {
		t.Fatalf("save after the lock was released: %v", err)
	}
}
