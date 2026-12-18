package store

// records.go: one records file per chat - the model-call record's own home.
//
// data/records/<chat>.jsonl holds one record line per model call: the time, the provider
// the chat is bound to, the request and answer sizes, the whole request and the whole
// answer. The session file holds the conversation only; a record is observability data and
// no longer rides the conversation's file.
//
// A records file is one-way like every other line in the home: appended, never rewritten,
// never pruned. Records live until the chat is deleted, so a file that reaches
// recordPartBytes starts a part (<chat>.2.jsonl, <chat>.3.jsonl, ...) rather than losing
// its oldest call. Part 1 is the plain path the design names. Parts read in sequence, so
// the newest call is the tail of the highest part.
//
// The reader takes the newest records across the tail of the parts, and a chat with no
// records file falls back to the capture lines an older session file carries (capture.go).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

const (
	// recordsDirName is the records directory beside the sessions directory.
	recordsDirName = "records"
	// kindRecord is one model call's record line.
	kindRecord = "record"
)

// recordPartBytes is the size a part file may reach before the next call starts a new part.
// Measured: 26 KB per call on a fresh chat (23 KB of it the wire), and a long history pushes
// a call into the hundreds of KB - so 16 MiB holds a few hundred calls, several times the
// 64-record window the panel reads. That keeps a panel read inside one or two files and a
// part small enough to scan quickly.
var recordPartBytes int64 = 16 << 20

// recordLine is one model call on disk. The envelope answers "which call, whose, when, how
// big and did it fail" without decoding the capture; the capture carries the request and
// the answer whole.
type recordLine struct {
	V       int    `json:"v"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	At      string `json:"at"`
	// Provider is the provider instance the chat was bound to when the call ran.
	Provider     string `json:"provider,omitempty"`
	RequestBytes int    `json:"request_bytes"`
	AnswerBytes  int    `json:"answer_bytes"`
	// Partial marks a call whose stream failed: the answer is what arrived before the
	// error, and the capture's Error names the failure.
	Partial bool              `json:"partial,omitempty"`
	Capture core.ModelCapture `json:"capture"`
}

// recordPart is one file of a chat's record sequence. seq 1 is the base name.
type recordPart struct {
	seq  int
	path string
}

// recordsDirPath is the chat-records directory: data/records beside data/sessions. A
// memory store's sessions live in a scratch directory with no data dir above it, so its
// records live inside that directory and Close removes them with it.
func (s *Store) recordsDirPath() string {
	if s.memDir {
		return filepath.Join(s.sessionsDir, recordsDirName)
	}
	return filepath.Join(filepath.Dir(s.sessionsDir), recordsDirName)
}

// recordPath is one part's file. Part 1 keeps the plain path the design names; a later part
// carries its number.
func (s *Store) recordPath(sessionID string, seq int) string {
	if seq <= 1 {
		return filepath.Join(s.recordsDirPath(), sessionID+".jsonl")
	}
	return filepath.Join(s.recordsDirPath(), fmt.Sprintf("%s.%d.jsonl", sessionID, seq))
}

// recordParts lists a chat's parts oldest first. A missing directory means the chat never
// recorded a call, which is an empty sequence and not an error.
func (s *Store) recordParts(sessionID string) ([]recordPart, error) {
	dir := s.recordsDirPath()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: read records dir: %w", err)
	}
	var out []recordPart
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		seq, ok := recordPartSeq(sessionID, entry.Name())
		if !ok {
			continue
		}
		out = append(out, recordPart{seq: seq, path: filepath.Join(dir, entry.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out, nil
}

// recordPartSeq reads one file name as part of this chat's sequence: the bare name is part
// 1, "<chat>.<n>.jsonl" is part n. A session id may carry dots, so the id must match whole.
func recordPartSeq(sessionID, name string) (int, bool) {
	if name == sessionID+".jsonl" {
		return 1, true
	}
	rest, ok := strings.CutPrefix(name, sessionID+".")
	if !ok {
		return 0, false
	}
	digits, ok := strings.CutSuffix(rest, ".jsonl")
	if !ok || digits == "" || strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	seq, err := strconv.Atoi(digits)
	if err != nil || seq < 2 {
		return 0, false
	}
	return seq, true
}

// appendRecord writes one call's record. Callers hold writeMu. The comparison against the
// chat's newest record is an optimisation: when it cannot read one, the record lands with
// every section's text whole.
func (s *Store) appendRecord(ctx context.Context, sessionID string, capture core.ModelCapture) error {
	capture = repeatedSections(capture, s.previousRecord(sessionID))
	line := recordLine{
		V:            jsonlVersion,
		Kind:         kindRecord,
		Session:      sessionID,
		At:           capture.At,
		Provider:     s.recordProvider(ctx, sessionID),
		RequestBytes: capture.Bytes,
		AnswerBytes:  len(capture.Answer),
		Partial:      capture.Status == "error",
		Capture:      capture,
	}
	data, err := encodeRecord(&line)
	if err != nil {
		return err
	}
	path, err := s.recordPartFor(sessionID, int64(len(data)))
	if err != nil {
		return err
	}
	_, _, err = appendBytes(path, data)
	return err
}

// previousRecord reads the chat's newest record to compare the next one against. It cuts a
// torn tail first, as the append does, then reads the newest part only, from the end
// backwards as far as a marked section needs: a mark carries no text in the file, and its
// text is the nearest earlier record's at the same seat. A mark with no earlier text in the
// part - the first record of a part file - leaves no text to compare with. The reader
// resolves marks inside one file only, so a comparison across a part boundary would mark
// text the panel can never recover. A missing, damaged or unreadable part answers no
// previous record: the comparison must never stop the write, and the reader still reports
// the damage.
func (s *Store) previousRecord(sessionID string) *core.ModelCapture {
	parts, err := s.recordParts(sessionID)
	if err != nil || len(parts) == 0 {
		return nil
	}
	last := parts[len(parts)-1]
	if err := cutTornRecordTail(last.path); err != nil {
		return nil
	}
	rec, err := readLastRecord(last.path)
	if err != nil {
		return nil
	}
	return rec
}

// readLastRecord reads a part's newest record without parsing the whole file. It walks the
// complete lines backwards from the end and stops once every marked section of the newest
// record has its text from the nearest earlier record in the same file - the rule the
// reader resolves by. A mark with no earlier text in the part keeps its empty text. A part
// holding no record answers nil; a damaged complete line answers errCorruptLine.
func readLastRecord(path string) (*core.ModelCapture, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	end, err := lineEndAt(f, info.Size())
	if err != nil {
		return nil, err
	}
	var newest *core.ModelCapture
	var pending []bool
	for end > 0 {
		raw, start, ok, lerr := previousLine(f, end)
		if lerr != nil {
			return nil, lerr
		}
		if !ok {
			break
		}
		end = start
		if len(raw) == 0 {
			continue
		}
		var line recordLine
		if jerr := json.Unmarshal(raw, &line); jerr != nil {
			return nil, errCorruptLine
		}
		if line.Kind != kindRecord || line.Capture.ID == "" {
			continue
		}
		if newest == nil {
			newest = &line.Capture
			pending = make([]bool, len(newest.Sections))
			waiting := false
			for i, s := range newest.Sections {
				pending[i] = s.TextSameAsPrevious && s.Text == ""
				waiting = waiting || pending[i]
			}
			if !waiting {
				break
			}
			continue
		}
		waiting := false
		for i, still := range pending {
			if !still {
				continue
			}
			s := &newest.Sections[i]
			if i >= len(line.Capture.Sections) {
				pending[i] = false
				continue
			}
			p := line.Capture.Sections[i]
			if p.Name != s.Name || p.Order != s.Order {
				pending[i] = false
				continue
			}
			if p.Text == "" {
				waiting = true
				continue
			}
			s.Text = p.Text
			pending[i] = false
		}
		if !waiting {
			break
		}
	}
	if newest == nil || !captureHasText(newest) {
		return nil, nil
	}
	return newest, nil
}

// captureHasText reports whether a record carries any section text of its own. A record
// that only repeats an earlier one has nothing to compare the next one against.
func captureHasText(capture *core.ModelCapture) bool {
	for _, s := range capture.Sections {
		if s.Text != "" {
			return true
		}
	}
	return false
}

// lineEndAt returns the offset just past the last line break at or before end, or 0 when
// the bytes before end hold no line break.
func lineEndAt(f *os.File, end int64) (int64, error) {
	const window = 8 << 10
	buf := make([]byte, window)
	for end > 0 {
		start := end - window
		if start < 0 {
			start = 0
		}
		n, err := f.ReadAt(buf[:end-start], start)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return start + int64(i) + 1, nil
		}
		end = start
	}
	return 0, nil
}

// previousLine returns the line that ends at end (the offset just past its line break) and
// where it starts. At the start of the file ok is false.
func previousLine(f *os.File, end int64) (raw []byte, start int64, ok bool, err error) {
	if end <= 0 {
		return nil, 0, false, nil
	}
	start, err = lineEndAt(f, end-1)
	if err != nil {
		return nil, 0, false, err
	}
	raw = make([]byte, end-1-start)
	if len(raw) > 0 {
		if _, rerr := f.ReadAt(raw, start); rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, 0, false, rerr
		}
	}
	return raw, start, true, nil
}

// repeatedSections returns a copy of capture with every section whose text equals the
// previous record's section at the same seat (same name and order) marked and emptied. A
// section whose text the previous record has no copy of - the mark left unresolved, or an
// empty text - is never marked. The sections slice is copied before the mark lands: the
// live ring shares it with the writer.
func repeatedSections(capture core.ModelCapture, prev *core.ModelCapture) core.ModelCapture {
	if prev == nil || len(capture.Sections) == 0 {
		return capture
	}
	sections := make([]core.CaptureSection, len(capture.Sections))
	copy(sections, capture.Sections)
	marked := false
	for i := range sections {
		s := &sections[i]
		if s.Text == "" || i >= len(prev.Sections) {
			continue
		}
		p := prev.Sections[i]
		if p.Name != s.Name || p.Order != s.Order || p.Text == "" || p.Text != s.Text {
			continue
		}
		s.Text = ""
		s.TextSameAsPrevious = true
		marked = true
	}
	if !marked {
		return capture
	}
	capture.Sections = sections
	return capture
}

// resolveRepeatedSections fills a marked section from the previous record in the same file.
// A mark with no earlier record to answer it (the first record of the file, or one whose
// earlier text is missing) keeps its empty text: the panel names the text as not stored,
// never a wrong text.
func resolveRepeatedSections(capture *core.ModelCapture, prev *core.ModelCapture) {
	if prev == nil {
		return
	}
	for i := range capture.Sections {
		s := &capture.Sections[i]
		if !s.TextSameAsPrevious || s.Text != "" || i >= len(prev.Sections) {
			continue
		}
		p := prev.Sections[i]
		if p.Name != s.Name || p.Order != s.Order || p.Text == "" {
			continue
		}
		s.Text = p.Text
	}
}

// recordPartFor names the file this record lands in, starting the next part when the
// current one has reached recordPartBytes.
func (s *Store) recordPartFor(sessionID string, incoming int64) (string, error) {
	parts, err := s.recordParts(sessionID)
	if err != nil {
		return "", err
	}
	dir := s.recordsDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("store: records dir: %w", err)
	}
	if len(parts) == 0 {
		return s.recordPath(sessionID, 1), nil
	}
	last := parts[len(parts)-1]
	if err := cutTornRecordTail(last.path); err != nil {
		return "", fmt.Errorf("store: cut records tail %s: %w", filepath.Base(last.path), err)
	}
	info, err := os.Stat(last.path)
	if err != nil {
		if os.IsNotExist(err) {
			return last.path, nil
		}
		return "", err
	}
	if info.Size() > 0 && info.Size()+incoming > recordPartBytes {
		return s.recordPath(sessionID, last.seq+1), nil
	}
	return last.path, nil
}

// cutTornRecordTail drops a part's crash residue before the next append lands on it. A
// process death between a write and its close can leave a line without its newline;
// appendBytes rolls back only a short write that it saw fail. The next append would merge
// onto the fragment, and that merged line is invalid JSON: readRecordFile stops there and
// every later record of the chat is on disk but unreadable. The fragment is crash residue,
// never a whole record, so it is cut and the append starts on a line boundary.
func cutTornRecordTail(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	end, err := lineEndAt(f, size)
	if err != nil {
		return err
	}
	if end == size {
		return nil
	}
	return os.Truncate(path, end)
}

// encodeRecord marshals one record line with HTML escaping OFF, for the same reason every
// other line is: stored content is the codec's bytes, never an escaped rewrite.
func encodeRecord(line *recordLine) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(line); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

// readRecordParts returns the newest limit records, oldest first (all when limit <= 0). It
// walks the parts backwards and stops as soon as it has enough, so a chat with a long
// record history never reads more files than the window needs.
func (s *Store) readRecordParts(parts []recordPart, limit int) ([]core.ModelCapture, error) {
	var out []core.ModelCapture
	for i := len(parts) - 1; i >= 0; i-- {
		chunk, err := readRecordFile(parts[i].path)
		if err != nil {
			return nil, err
		}
		out = append(chunk, out...)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// readRecordFile reads one part's records in file order.
func readRecordFile(path string) ([]core.ModelCapture, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []core.ModelCapture
	_, _, err = scanJSONL(f, func(raw []byte, _ int64) error {
		var line recordLine
		if jerr := json.Unmarshal(raw, &line); jerr != nil {
			return errCorruptLine
		}
		if line.Kind != kindRecord || line.Capture.ID == "" {
			return nil
		}
		var prev *core.ModelCapture
		if len(out) > 0 {
			prev = &out[len(out)-1]
		}
		resolveRepeatedSections(&line.Capture, prev)
		out = append(out, line.Capture)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: read records %s: %w", filepath.Base(path), err)
	}
	return out, nil
}

// moveRecords carries a chat's record parts to the id it was renamed to. Without it a
// renamed chat's records keep the old name: no reader of the new id finds them and the new
// chat's delete never reaches them. A part the target already holds stops the move - two
// chats' sequences are never merged.
func (s *Store) moveRecords(oldID, newID string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	parts, err := s.recordParts(oldID)
	if err != nil {
		return err
	}
	for _, part := range parts {
		dst := s.recordPath(newID, part.seq)
		if _, serr := os.Stat(dst); serr == nil {
			return nil
		}
		if rerr := os.Rename(part.path, dst); rerr != nil {
			return fmt.Errorf("store: move records: %w", rerr)
		}
	}
	return nil
}

// removeRecords deletes every part of a chat's record sequence. It is part of the chat's
// deletion: records have no life of their own.
func (s *Store) removeRecords(sessionID string) error {
	parts, err := s.recordParts(sessionID)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if rerr := os.Remove(part.path); rerr != nil && !os.IsNotExist(rerr) {
			return rerr
		}
	}
	return nil
}

// recordProvider reads the provider instance the chat was bound to. A missing row (an agent
// home's session read by a store whose index lags) leaves the field empty: the record still
// lands, the provider name is metadata.
func (s *Store) recordProvider(ctx context.Context, sessionID string) string {
	var provider string
	_ = s.db.QueryRowContext(ctx,
		`SELECT provider FROM sessions WHERE id = ?`, sessionID).Scan(&provider)
	return provider
}
