package store

// capture.go: the store's face for the model-call records. The durable copy lives in the
// chat's own records file (records.go); the session file is the old home and is still READ
// as the fallback for a chat that predates the move.
//
// A record is observability data, not conversation: the fold ignores it, the index ignores
// it, and it never moves the session's updated_at.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/EndoTheDev/omega/core"
)

// kindCapture is the capture line an OLD session file still carries (core.ModelCapture).
// New calls never write it; Captures reads it as the fallback.
const kindCapture = "capture"

var _ interface {
	AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error
} = (*Store)(nil)

// AppendCapture appends one call's record to the chat's records file. A session that no
// longer exists is refused - a record must never resurrect a deleted chat as a file holding
// only records.
func (s *Store) AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error {
	if err := validSessionID(sessionID); err != nil {
		return err
	}
	if o := s.owner(ctx, sessionID); o != nil {
		return o.AppendCapture(ctx, sessionID, capture)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.sessionFileExists(sessionID) {
		return fmt.Errorf("store: session %q does not exist", sessionID)
	}
	if capture.At == "" {
		capture.At = core.NowISO()
	}
	return s.appendRecord(ctx, sessionID, capture)
}

// Captures reads a chat's newest limit records, oldest first (all when limit <= 0). The
// copies are whole: the live ring's truncation never reaches disk. A chat with no records
// file answers from the capture lines its session file carries, read as it always was.
func (s *Store) Captures(ctx context.Context, sessionID string, limit int) ([]core.ModelCapture, error) {
	if err := validSessionID(sessionID); err != nil {
		return nil, err
	}
	if o := s.owner(ctx, sessionID); o != nil {
		return o.Captures(ctx, sessionID, limit)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	parts, err := s.recordParts(sessionID)
	if err != nil {
		return nil, err
	}
	if len(parts) > 0 {
		records, rerr := s.readRecordParts(parts, limit)
		if rerr != nil {
			return nil, rerr
		}
		// An empty sequence (a part created by an append that never landed) reads as "no
		// records yet", so an old chat keeps its session-file fallback.
		if len(records) > 0 {
			return records, nil
		}
	}
	return s.sessionFileCaptures(sessionID, limit)
}

// sessionFileCaptures is the fallback reader: the capture lines an older session file
// carries, in file order, keeping the last limit. Callers hold writeMu.
func (s *Store) sessionFileCaptures(sessionID string, limit int) ([]core.ModelCapture, error) {
	path, err := s.sessionPath(sessionID)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []core.ModelCapture
	_, _, err = scanJSONL(f, func(raw []byte, _ int64) error {
		var line fileLine
		if jerr := json.Unmarshal(raw, &line); jerr != nil {
			return errCorruptLine
		}
		if line.Kind != kindCapture || line.Capture == nil {
			return nil
		}
		out = append(out, *line.Capture)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}
