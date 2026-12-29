package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// SoulSize caps the soul file the prompt reads, the same number as the memory file.
const SoulSize = 2200

// SoulTextFor reads the soul file of the running agent. The main agent reads the file in
// the omega home. A folder agent reads its own file first. When it has none of its own,
// it reads main's file, live, at each run, with no switch to turn on: an edit of main's
// file reaches every folder agent that has no file of its own. The exists flag tells a
// missing file from an empty one: an empty own file is the agent's own, on purpose, and
// a folder agent with no file anywhere reads an empty text.
func SoulTextFor(agentName string) (text string, exists bool) {
	home := os.Getenv("OMEGA_HOME")
	if agentName == "" || agentName == DefaultAgentName {
		return SoulText(home, agentName)
	}
	text, exists = SoulText(home, agentName)
	if exists {
		return text, true
	}
	return SoulText(home, DefaultAgentName)
}

// SoulText reads the soul file of one agent home. The main agent's home is the omega
// home; a folder agent's home is its own folder. The file is read at each run, so an edit
// reaches the next run without a restart. The text is trimmed and cut at SoulSize.
func SoulText(home, agentName string) (text string, exists bool) {
	if agentName == "" {
		// The run names the main agent with an empty string; AgentDir's main word is
		// DefaultAgentName. Without this the main agent would read home/agents/soul.md.
		agentName = DefaultAgentName
	}
	dir := AgentDir(home, agentName)
	data, err := os.ReadFile(filepath.Join(dir, SoulFileName))
	if err != nil {
		return "", false
	}
	exists = true
	text = strings.TrimSpace(string(data))
	if len(text) > SoulSize {
		text = text[:SoulSize]
	}
	return text, true
}
