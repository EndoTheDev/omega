package approval

import (
	"strings"

	"github.com/EndoTheDev/omega/agent"
)

// PolicyText reads the operator policy file from the omega home. The file is read at each
// decision, so an edit reaches the next decision without a restart. A missing file is an
// empty policy: the reviewer then judges on the command alone. The read is the main
// agent's read of the home root through the one persona reader, so the text is trimmed, cut
// at the limit and a cut writes the one log line naming the file.
func PolicyText(home, file string, limit int) string {
	if file == "" {
		file = DefaultPolicyFile
	}
	if limit <= 0 {
		limit = DefaultPolicyCharLimit
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	text, _ := agent.PersonaText(home, agent.DefaultAgentName, file, limit)
	return text
}
