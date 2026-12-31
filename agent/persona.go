package agent

// persona.go: ONE reader for the four persona files the prompt and the approval guard
// read - soul.md, memory.md, user.md and policy.md. Each file has its own limit, the text
// is trimmed and cut at it, and a read that cut writes one log line naming the file. The
// file on disk is never touched: only what the model sees is cut.
//
// The inherit rule lives here: a folder agent with no file of its own reads main's file at
// each read, live, so an edit of main's file reaches the next read with no restart and no
// switch to turn on. An empty file of its own is the agent's own, on purpose, and answers
// empty text - the exists flag tells that apart from a missing file.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// personaCutLogMu guards the installed sink. A capsule mount can install it while a run
// reads a persona file, so the pointer is read and written under one lock and copied out
// before the call: the log write never runs under it.
var (
	personaCutLogMu sync.RWMutex
	personaCutLog   func(format string, args ...any)
)

// SetPersonaCutLog installs the sink for the cut line. The observability capsule hands it
// the logger seam, so the line lands in the operator's log. With no sink installed the
// line goes to stderr, which a face without a logger still shows.
func SetPersonaCutLog(logf func(format string, args ...any)) {
	personaCutLogMu.Lock()
	defer personaCutLogMu.Unlock()
	personaCutLog = logf
}

// logPersonaCut writes the one line a cut persona file earns: the file to shorten and its
// two numbers.
func logPersonaCut(path string, size, limit int) {
	personaCutLogMu.RLock()
	logf := personaCutLog
	personaCutLogMu.RUnlock()
	const format = "persona: %s is %d bytes, cut at its %d-byte limit - shorten the file"
	if logf != nil {
		logf(format, path, size, limit)
		return
	}
	fmt.Fprintf(os.Stderr, "omega: "+format+"\n", path, size, limit)
}

// PersonaText reads one persona file for one agent home and cuts it at limit bytes. A
// folder agent with no file of its own reads main's file at the same read. A file that was
// cut writes one log line naming it. The exists flag separates a missing file from an
// empty one: an empty own file is the agent's own, on purpose, and answers empty text.
func PersonaText(home, agentName, file string, limit int) (text string, exists bool) {
	if home == "" || file == "" {
		return "", false
	}
	if agentName == "" {
		agentName = DefaultAgentName
	}
	own, mainPath := personaPaths(home, agentName, file)
	path := own
	data, err := os.ReadFile(path)
	// Only a missing own file falls back to main's. An own file that fails to read
	// is the agent's own file, and the read returns that error rather than main's text.
	if errors.Is(err, os.ErrNotExist) && mainPath != "" {
		path = mainPath
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", false
	}
	return cutPersonaText(path, string(data), limit), true
}

// cutPersonaText trims one persona text and cuts it at limit bytes, writing the cut line
// that names the path the call read.
func cutPersonaText(path, data string, limit int) string {
	text := strings.TrimSpace(data)
	if limit > 0 && len(text) > limit {
		logPersonaCut(path, len(text), limit)
		return text[:limit]
	}
	return text
}

// personaPaths resolves the two paths one read looks at: the agent's own file and, for a
// folder agent, main's file of the same name at the home root. An absolute file is the
// caller's own path and is used as it is.
func personaPaths(home, agentName, file string) (own, mainPath string) {
	folder := agentName != "" && agentName != DefaultAgentName
	if filepath.IsAbs(file) {
		if folder {
			mainPath = filepath.Join(home, filepath.Base(file))
		}
		return file, mainPath
	}
	own = filepath.Join(AgentDir(home, agentName), file)
	if folder {
		mainPath = filepath.Join(AgentDir(home, DefaultAgentName), file)
	}
	return own, mainPath
}
