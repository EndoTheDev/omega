package store

// blocks_numbers_test.go: the compact's token numbers are an ADDITIVE store-format field -
// a session file written before they existed still boots, reads its block with zeros, and
// derives the same wire (the one-way format door: read old, write new).

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestBlockNumbersRoundTrip pins that the numbers a compact measured are stored with it.
func TestBlockNumbersRoundTrip(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	ids := seedRows(t, s, "s1", 3)
	if _, err := s.AppendCompact(ctx, "s1", core.CompactWrite{
		Summary: "the middle", From: ids[1], To: ids[2], Keep: ids[2], Tier: 1,
		Before: 4100, After: 620,
	}); err != nil {
		t.Fatalf("append compact: %v", err)
	}
	blocks, err := s.ContextBlocks(ctx, "s1")
	if err != nil {
		t.Fatalf("blocks: %v", err)
	}
	if len(blocks) != 1 || blocks[0].Before != 4100 || blocks[0].After != 620 {
		t.Fatalf("blocks = %+v, want the compact's 4100/620", blocks)
	}
}

// TestOldBlockWithoutNumbersStillBoots is the fixture-boot receipt: a session file whose
// block line predates the numbers (no "before"/"after" keys) reads back with zeros and the
// derivation still applies the compact - the additive field never rewrites old truth.
func TestOldBlockWithoutNumbersStillBoots(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/blocks.db"
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	if err := s.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	ids := seedRows(t, s, "s1", 4)
	if _, err := s.AppendCompact(ctx, "s1", core.CompactWrite{
		Summary: "the middle of it", From: ids[1], To: ids[3], Keep: ids[3], Tier: 1,
		Before: 999, After: 111,
	}); err != nil {
		t.Fatalf("append compact: %v", err)
	}
	sessionPath, err := s.sessionPath("s1")
	if err != nil {
		t.Fatalf("session path: %v", err)
	}
	s.Close()

	// Rewrite the file as the PRE-numbers shape: drop the two keys the old writer never
	// emitted.
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	old := strings.ReplaceAll(string(raw), `,"before":999`, "")
	old = strings.ReplaceAll(old, `,"after":111`, "")
	if old == string(raw) {
		t.Fatalf("the fixture never carried the numbers: %s", raw)
	}
	if err := os.WriteFile(sessionPath, []byte(old), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	blocks, err := s2.ContextBlocks(ctx, "s1")
	if err != nil {
		t.Fatalf("blocks after boot: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want the one old compact", len(blocks))
	}
	if blocks[0].Before != 0 || blocks[0].After != 0 {
		t.Fatalf("old block = %+v, want zeros for the numbers it never had", blocks[0])
	}
	wire, err := agent.SessionContext(ctx, s2, "s1")
	if err != nil {
		t.Fatalf("context: %v", err)
	}
	// The kept start keeps the first 3 user rows, then the carrier pair, then the kept tail.
	if len(wire) != 6 {
		t.Fatalf("wire = %d messages, want the 3 kept start rows, the carrier pair and the kept tail", len(wire))
	}
	if !agent.IsCarrierResult(firstCarrier(t, wire)) {
		t.Fatalf("no summary carrier in the wire")
	}
}
