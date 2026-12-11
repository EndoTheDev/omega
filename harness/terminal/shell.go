// The shell preference: ONE setting (`shell` in config.yaml) both faces of the capsule
// read - the agent's shell.run adapter and the terminal tab's pty. The persisted value is
// a stable id (cmd / powershell / git-bash, sh / bash / zsh / fish); resolution to an
// executable happens per platform, so a home carried between machines keeps its word and
// a word this machine lacks fails loudly instead of quietly becoming another shell.
package terminal

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// ShellChoice is one shell the machine offers: ID is the word config.yaml persists,
// Label is the picker's display text.
type ShellChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// shellLabels is the prose word each persisted id carries: the Settings picker's label
// and the prompt's environment line read the same word, so the two can never disagree.
// The table names an id even on a machine that lacks the binary - a home carried between
// machines keeps its word until it is spawned.
var shellLabels = map[string]string{
	"cmd":        "cmd",
	"powershell": "PowerShell",
	"git-bash":   "git bash",
	"sh":         "sh",
	"bash":       "bash",
	"zsh":        "zsh",
	"fish":       "fish",
}

// ShellDisplayName names a stored shell id for prose. Empty answers the platform
// default's own words (cmd.exe on windows, bash elsewhere) - the line omega always printed
// while nothing was picked.
func ShellDisplayName(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return defaultShellName()
	}
	if label, ok := shellLabels[id]; ok {
		return label
	}
	return id
}

// shellSpec is a resolved choice: the executable both faces spawn.
type shellSpec struct {
	id   string
	path string
}

var (
	shellMu   sync.RWMutex
	shellPick string // "" = the platform default, resolved per spawn
)

// SetShell installs the home's shell preference. "" restores the platform default,
// resolved lazily so a changed COMSPEC/SHELL is still honoured. An id this machine cannot
// resolve is an error: a configured pick that names nothing must fail, never fall back to
// a different shell behind the operator's back.
func SetShell(id string) error {
	id = strings.TrimSpace(id)
	if id != "" {
		if _, ok := resolveShell(id); !ok {
			return fmt.Errorf("shell %q is not available on this machine (detected: %s)", id, strings.Join(choiceIDs(ShellChoices()), ", "))
		}
	}
	shellMu.Lock()
	shellPick = id
	shellMu.Unlock()
	return nil
}

// ShellPreference returns the installed pick ("" = the platform default).
func ShellPreference() string {
	shellMu.RLock()
	defer shellMu.RUnlock()
	return shellPick
}

// ResolveShellID reports whether id names a shell this machine can run. Callers validate
// a saved or hand-edited value with it; "" (the platform default) always passes.
func ResolveShellID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if _, ok := resolveShell(id); !ok {
		return fmt.Errorf("%q is not available on this machine (detected: %s)", id, strings.Join(choiceIDs(ShellChoices()), ", "))
	}
	return nil
}

// ShellChoices lists the shells detected on this machine, in offer order: windows offers
// cmd and PowerShell plus git bash when a Git install is found; unix leads with the login
// shell ($SHELL) and then every installed shell from the known set.
func ShellChoices() []ShellChoice { return detectShells() }

// DefaultShellChoice is the shell an unset key runs - what omega ran before the setting
// existed.
func DefaultShellChoice() string { return defaultShellID() }

// selectedShell resolves the installed pick (or the platform default) to a spawnable
// executable. A set pick whose binary vanished since boot is an error, not a switch.
func selectedShell() (shellSpec, error) {
	id := ShellPreference()
	if id == "" {
		id = DefaultShellChoice()
	}
	spec, ok := resolveShell(id)
	if !ok {
		return shellSpec{}, fmt.Errorf("shell %q: no executable found on this machine", id)
	}
	return spec, nil
}

func choiceIDs(choices []ShellChoice) []string {
	out := make([]string, 0, len(choices))
	for _, c := range choices {
		out = append(out, c.ID)
	}
	return out
}

// fileExists is the resolution floor shared by both platforms.
func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
