//go:build !windows

package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func defaultShellID() string { return "sh" }

// defaultShellName is the word the prompt's environment line carries while no shell is
// picked: what omega always printed.
func defaultShellName() string { return "bash" }

// unixShellDirs are the install homes a bare shell word resolves through when PATH does
// not carry it (a serve started from a minimal environment).
var unixShellDirs = []string{"/bin", "/usr/bin", "/usr/local/bin", "/opt/homebrew/bin"}

// resolveShell maps a stored id to the executable this machine runs. An id is a bare
// word, never a path: the config stores what the picker offered, and a path would pin a
// home to one machine's layout.
func resolveShell(id string) (shellSpec, bool) {
	if id == "" || strings.ContainsAny(id, `/\`) {
		return shellSpec{}, false
	}
	if p, ok := lookShell(id); ok {
		return shellSpec{id: id, path: p}, true
	}
	return shellSpec{}, false
}

// lookShell resolves a bare shell word: PATH first, then the standard install dirs.
func lookShell(id string) (string, bool) {
	if p, err := exec.LookPath(id); err == nil && fileExists(p) {
		return p, true
	}
	for _, dir := range unixShellDirs {
		if p := filepath.Join(dir, id); fileExists(p) {
			return p, true
		}
	}
	return "", false
}

// detectShells leads with the login shell ($SHELL) - offered, never applied - then the
// known set in shell weight order.
func detectShells() []ShellChoice {
	out := make([]ShellChoice, 0, 5)
	seen := map[string]bool{}
	if login := loginShellChoice(); login != nil {
		out = append(out, *login)
		seen[login.ID] = true
	}
	for _, id := range []string{"sh", "bash", "zsh", "fish"} {
		if seen[id] {
			continue
		}
		if _, ok := resolveShell(id); !ok {
			continue
		}
		out = append(out, ShellChoice{ID: id, Label: ShellDisplayName(id)})
	}
	return out
}

// loginShellChoice is $SHELL as a pickable row. It is offered only when the word
// resolves here (a shell omega cannot spawn is not a choice), and it carries a label
// saying where it came from - the picker never presents it as a default.
func loginShellChoice() *ShellChoice {
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		return nil
	}
	id := filepath.Base(shell)
	if id == "." || id == string(filepath.Separator) || id == "" {
		return nil
	}
	if _, ok := lookShell(id); !ok {
		return nil
	}
	return &ShellChoice{ID: id, Label: id + " - your login shell ($SHELL)"}
}

// detachedShellCommand: no ctx, so a run cancellation never kills the shell child. The
// line is ONE argv element, so quoting survives byte-exact; sh keeps the plain -c it
// always ran, while bash/zsh/fish run as login shells (-l) so the user's profile PATH is
// what their commands expect. Ceiling: a login profile may alias or prefix a command,
// and a config naming a shell this machine lacks fails at spawn - never a silent switch.
func detachedShellCommand(command string) (*exec.Cmd, error) {
	spec, err := selectedShell()
	if err != nil {
		return nil, err
	}
	return exec.Command(spec.path, append(shellCommandArgs(spec.id), command)...), nil
}

// shellCommandArgs is the per-shell prefix for a raw line.
func shellCommandArgs(id string) []string {
	if id == "sh" {
		return []string{"-c"}
	}
	return []string{"-lc"}
}

// shellPath picks the terminal tab's shell: the home's `shell` setting, or sh when unset
// (the same default shell.run runs, so the two faces always agree). This is omega's own
// rule, NOT a copy of VS Code's default profile choice.
func shellPath() (string, error) {
	spec, err := selectedShell()
	if err != nil {
		return "", err
	}
	return spec.path, nil
}
