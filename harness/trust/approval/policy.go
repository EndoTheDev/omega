package approval

import (
	"os"
	"path/filepath"
	"strings"
)

// PolicyText reads the operator policy file from the omega home. The file is read at each
// decision, so an edit reaches the next decision without a restart. A missing file is an
// empty policy: the reviewer then judges on the command alone. The text is cut at the
// limit.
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
	data, err := os.ReadFile(filepath.Join(home, file))
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(data))
	if len(text) > limit {
		text = text[:limit]
	}
	return text
}
