package store

// store_open_test.go: opening the store is a READ unless the index needs repair. A
// second omega process (omega ps, any CLI that mounts the store) opens the same home
// while the serving one is writing; the open must read through or wait for the writer,
// never fail on SQLITE_BUSY.

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// storeOpenFixture seeds a home with one session and one message, then closes the
// store so the test can drive the index file from a raw connection.
func storeOpenFixture(t *testing.T) string {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "open.db")
	ctx := context.Background()
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := s.CreateSession(ctx, "seed", "", "seed chat"); err != nil {
		t.Fatalf("create seed: %v", err)
	}
	if err := s.AppendMessage(ctx, "seed", core.NewUser("the label index is trigger maintained")); err != nil {
		t.Fatalf("append seed: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
	return dsn
}

// holdWriteLock opens a raw connection on the index file and takes the writer lock,
// standing in for the live omega process mid-append. The returned release commits the
// transaction and closes the connection.
func holdWriteLock(t *testing.T, dsn string) (release func()) {
	t.Helper()
	ctx := context.Background()
	raw, err := sql.Open("sqlite", dsn+"?_busy_timeout=5000")
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	conn, err := raw.Conn(ctx)
	if err != nil {
		raw.Close()
		t.Fatalf("raw conn: %v", err)
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		conn.Close()
		raw.Close()
		t.Fatalf("raw begin immediate: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE sessions SET label = 'live writer' WHERE id = 'seed'`); err != nil {
		conn.Close()
		raw.Close()
		t.Fatalf("raw write: %v", err)
	}
	var released bool
	return func() {
		if released {
			return
		}
		released = true
		if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
			t.Errorf("raw commit: %v", err)
		}
		conn.Close()
		raw.Close()
	}
}

// TestStoreOpenBesideAHeldWriteTransaction is the pin for the ps red: while another
// omega holds a write transaction on the home's index, a second store.Open on the same
// home reads through instead of writing on the open path and losing to SQLITE_BUSY.
func TestStoreOpenBesideAHeldWriteTransaction(t *testing.T) {
	dsn := storeOpenFixture(t)
	release := holdWriteLock(t, dsn)
	defer release()

	ctx := context.Background()
	second, err := Open(dsn)
	if err != nil {
		t.Fatalf("store.Open beside a live writer: %v", err)
	}
	defer second.Close()

	sessions, err := second.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions beside a live writer: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "seed" {
		t.Fatalf("ListSessions beside a live writer = %+v, want the seed session", sessions)
	}
}

// TestStoreOpenCatchUpWaitsForTheWriter: the open-time catch-up is a write, so it must
// take the writer lock up front and wait out the live writer's transaction instead of
// failing on SQLITE_BUSY. The write lock is released while the open is waiting.
func TestStoreOpenCatchUpWaitsForTheWriter(t *testing.T) {
	dsn := storeOpenFixture(t)
	ctx := context.Background()

	// A line the live writer appended: the file grew, the index has not followed.
	seedPath := filepath.Join(sessionsDirFor(dsn), "seed.jsonl")
	if _, _, err := appendLines(seedPath, fileLine{
		V: jsonlVersion, Kind: kindMessage, Session: "seed", ID: 2,
		Role:    "user",
		Payload: []byte(`{"content":"a line appended by the live writer"}`),
		At:      "2026-12-24T09:00:00Z",
	}); err != nil {
		t.Fatalf("append foreign line: %v", err)
	}

	release := holdWriteLock(t, dsn)
	done := make(chan struct{})
	go func() {
		defer close(done)
		release()
	}()

	second, err := Open(dsn)
	if err != nil {
		t.Fatalf("store.Open while a live writer holds its transaction: %v", err)
	}
	<-done
	defer second.Close()

	results, err := second.SearchMessages(ctx, "live writer")
	if err != nil {
		t.Fatalf("search after open beside a writer: %v", err)
	}
	if len(results) != 1 || results[0].SessionID != "seed" {
		t.Fatalf("the open-time catch-up missed the appended line: %+v", results)
	}
}

// TestStoreOpenRepairsADriftedLabelIndex: the open path skips the repopulate only when
// the index is consistent. A label index whose row count disagrees with the sessions
// table is rebuilt at open, so a title and summary search finds the row again.
func TestStoreOpenRepairsADriftedLabelIndex(t *testing.T) {
	dsn := storeOpenFixture(t)
	ctx := context.Background()

	raw, err := sql.Open("sqlite", dsn+"?_busy_timeout=5000")
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `DELETE FROM sessions_fts`); err != nil {
		raw.Close()
		t.Fatalf("drift the label index: %v", err)
	}
	raw.Close()

	reopened, err := Open(dsn)
	if err != nil {
		t.Fatalf("reopen over a drifted label index: %v", err)
	}
	defer reopened.Close()
	results, err := reopened.SearchSessions(ctx, "seed chat")
	if err != nil {
		t.Fatalf("label search after the repair: %v", err)
	}
	if len(results) != 1 || results[0].SessionID != "seed" || !results[0].Title {
		t.Fatalf("the label index was not repaired at open: %+v", results)
	}
}
