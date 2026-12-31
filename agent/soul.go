package agent

import (
	"os"
)

// SoulSize caps the soul.md text the prompt reads, the same number as the memory file.
const SoulSize = 2200

// SoulTextFor reads the soul file of the running agent from the omega home. The main agent
// reads the file at the home root; a folder agent reads its own and, with none of its own,
// main's file live at each read (PersonaText owns that rule).
func SoulTextFor(agentName string) (text string, exists bool) {
	return SoulText(os.Getenv("OMEGA_HOME"), agentName)
}

// SoulText reads the soul file of one agent home, trimmed and cut at SoulSize.
func SoulText(home, agentName string) (text string, exists bool) {
	return PersonaText(home, agentName, SoulFileName, SoulSize)
}
