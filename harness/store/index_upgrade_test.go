package store

// index_upgrade_test.go: an index file the previous binary built (sessions without the
// mode column) opens beside its session files, adds the column in place, and serves
// every session read again.

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// devIndexSchema is the derived index shape before sessions.mode existed. It carries
// session_files, so isLegacyStore answers false and this is an index-era database.
const devIndexSchema = `
CREATE TABLE sessions (
	id         TEXT PRIMARY KEY,
	parent_id  TEXT,
	delegate_parent TEXT,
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
	provider TEXT NOT NULL DEFAULT '',
	workspace TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	listed    INTEGER NOT NULL DEFAULT 1,
	context_start   TEXT NOT NULL DEFAULT '',
	context_summary TEXT NOT NULL DEFAULT ''
);
CREATE TABLE messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	seq        INTEGER NOT NULL,
	role       TEXT NOT NULL,
	payload    TEXT NOT NULL,
	created_at TEXT NOT NULL,
	UNIQUE(session_id, seq)
);
CREATE TABLE session_files (
	session_id    TEXT PRIMARY KEY,
	indexed_bytes INTEGER NOT NULL DEFAULT 0
);
`

func TestOpenUpgradesAnIndexWithoutTheModeColumn(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "omega.db")
	sessionsDir := filepath.Join(dir, sessionsDirName)
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// A session the old binary indexed: its file carries no mode and the old index
	// already holds its row and watermark.
	pastPath := filepath.Join(sessionsDir, "s-past.jsonl")
	listed := true
	if _, _, err := appendLines(pastPath, fileLine{
		V: jsonlVersion, Kind: kindSession, Session: "s-past", Label: "old chat",
		CreatedAt: "2026-12-14T10:00:00Z", UpdatedAt: "2026-12-14T10:00:00Z",
		Agent: "default", Listed: &listed,
	}); err != nil {
		t.Fatalf("write past session: %v", err)
	}
	pastInfo, err := os.Stat(pastPath)
	if err != nil {
		t.Fatal(err)
	}

	// A session file carrying a mode and not yet indexed in the old database.
	onePath := filepath.Join(sessionsDir, "s-one.jsonl")
	if _, _, err := appendLines(onePath, fileLine{
		V: jsonlVersion, Kind: kindSession, Session: "s-one", Label: "one tool chat",
		CreatedAt: "2026-12-15T10:00:00Z", UpdatedAt: "2026-12-15T10:00:00Z",
		Agent: "default", Mode: "one-tool", Listed: &listed,
	}); err != nil {
		t.Fatalf("write one-tool session: %v", err)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open dev-shaped index: %v", err)
	}
	if _, err := db.Exec(devIndexSchema); err != nil {
		db.Close()
		t.Fatalf("dev index schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sessions (id, label, created_at, updated_at, agent, listed)
		VALUES ('s-past', 'old chat', '2026-12-14T10:00:00Z', '2026-12-14T10:00:00Z', 'default', 1)`); err != nil {
		db.Close()
		t.Fatalf("dev index session row: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO session_files (session_id, indexed_bytes) VALUES ('s-past', ?)`, pastInfo.Size()); err != nil {
		db.Close()
		t.Fatalf("dev index watermark: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(dsn)
	if err != nil {
		t.Fatalf("open over the dev-shaped index: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	sessions, err := st.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions after upgrade: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("ListSessions after upgrade = %d sessions, want 2", len(sessions))
	}
	past, err := st.GetSession(ctx, "s-past")
	if err != nil {
		t.Fatalf("GetSession s-past: %v", err)
	}
	if past.Mode != "" {
		t.Errorf("s-past mode = %q, want the empty default for an old row", past.Mode)
	}
	if past.Description != "" || past.DescriptionUserCount != 0 {
		t.Errorf("s-past description = %q/%d, want the empty defaults for an old row", past.Description, past.DescriptionUserCount)
	}
	one, err := st.GetSession(ctx, "s-one")
	if err != nil {
		t.Fatalf("GetSession s-one: %v", err)
	}
	if one.Mode != "one-tool" {
		t.Errorf("s-one mode = %q, want one-tool read back from its file", one.Mode)
	}
}
