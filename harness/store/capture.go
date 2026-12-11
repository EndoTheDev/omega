package store

// capture.go: the developer panel's durable half. One capture line per model call, at the
// session file's tail, appended and never rewritten - the same one-way format every other
// line obeys.
//
// A capture line is observability data, not conversation: the fold ignores it, the index
// ignores it, and it never moves the session's updated_at. The fold's byte watermark still
// advances past it, so a catch-up replays it and keeps the file and the index in step.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/EndoTheDev/omega/core"
)

// kindCapture is one model call's capture (core.ModelCapture). Ignored by every reader
// that serves conversation; read back only by Captures.
const kindCapture = "capture"

var _ interface {
	AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error
} = (*Store)(nil)

// AppendCapture appends one capture line. A session that no longer exists is refused -
// an append must never resurrect a deleted session as a file holding only captures.
func (s *Store) AppendCapture(ctx context.Context, sessionID string, capture core.ModelCapture) error {
	if err := validSessionID(sessionID); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.sessionFileExists(sessionID) {
		return fmt.Errorf("store: session %q does not exist", sessionID)
	}
	at := capture.At
	if at == "" {
		at = core.NowISO()
	}
	return s.writeLine(ctx, sessionID, fileLine{
		V:       jsonlVersion,
		Kind:    kindCapture,
		Session: sessionID,
		At:      at,
		Capture: &capture,
	})
}

// Captures reads a session's capture lines in file order, keeping the last limit (all
// when limit <= 0). The copies are whole: the live ring's truncation never reaches disk.
func (s *Store) Captures(ctx context.Context, sessionID string, limit int) ([]core.ModelCapture, error) {
	if err := validSessionID(sessionID); err != nil {
		return nil, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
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
