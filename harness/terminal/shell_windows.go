//go:build windows

package terminal

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func defaultShellID() string { return "cmd" }

// defaultShellName is the word the prompt's environment line carries while no shell is
// picked: what omega always printed.
func defaultShellName() string { return "cmd.exe" }

// resolveShell maps a stored id to the executable this machine runs. cmd is always
// present; PowerShell ships with Windows; git-bash exists only where a Git install does.
func resolveShell(id string) (shellSpec, bool) {
	switch id {
	case "cmd":
		if p, ok := cmdPath(); ok {
			return shellSpec{id: id, path: p}, true
		}
	case "powershell":
		if p, ok := powerShellPath(); ok {
			return shellSpec{id: id, path: p}, true
		}
	case "git-bash":
		if p, ok := gitBashPath(); ok {
			return shellSpec{id: id, path: p}, true
		}
	}
	return shellSpec{}, false
}

func detectShells() []ShellChoice {
	out := []ShellChoice{{ID: "cmd", Label: ShellDisplayName("cmd")}}
	if _, ok := resolveShell("powershell"); ok {
		out = append(out, ShellChoice{ID: "powershell", Label: ShellDisplayName("powershell")})
	}
	if _, ok := resolveShell("git-bash"); ok {
		out = append(out, ShellChoice{ID: "git-bash", Label: ShellDisplayName("git-bash")})
	}
	return out
}

// cmdPath is COMSPEC first (the shell the OS hands every console), then the System32
// copy, then PATH.
func cmdPath() (string, bool) {
	if p := os.Getenv("COMSPEC"); p != "" && fileExists(p) {
		return p, true
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		if p := filepath.Join(root, "System32", "cmd.exe"); fileExists(p) {
			return p, true
		}
	}
	if p, err := exec.LookPath("cmd.exe"); err == nil {
		return p, true
	}
	return "", false
}

// powerShellPath prefers PATH (a newer Windows PowerShell install shadows the inbox one)
// and falls back to the inbox location every supported Windows carries.
func powerShellPath() (string, bool) {
	if p, err := exec.LookPath("powershell.exe"); err == nil {
		return p, true
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		if p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"); fileExists(p) {
			return p, true
		}
	}
	return "", false
}

// gitBashPath finds a Git-for-Windows bash. The System32 bash.exe is WSL's, a different
// shell with its own path universe - it is refused rather than offered under this id.
func gitBashPath() (string, bool) {
	var candidates []string
	if root := os.Getenv("ProgramFiles"); root != "" {
		candidates = append(candidates, filepath.Join(root, "Git", "bin", "bash.exe"))
	}
	if root := os.Getenv("ProgramFiles(x86)"); root != "" {
		candidates = append(candidates, filepath.Join(root, "Git", "bin", "bash.exe"))
	}
	if root := os.Getenv("LOCALAPPDATA"); root != "" {
		candidates = append(candidates, filepath.Join(root, "Programs", "Git", "bin", "bash.exe"))
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p, true
		}
	}
	if p, err := exec.LookPath("bash.exe"); err == nil && !strings.Contains(strings.ToLower(p), `\system32\`) {
		return p, true
	}
	return "", false
}

// detachedShellCommand: no ctx, so a run cancellation never kills the shell child
// (detachChild adds the process group + job object). Each shell gets the adapter its
// grammar needs; the ceiling is named beside each arm.
//
// CREATE_NO_WINDOW: a tool exec never owns a visible console. omega usually runs with
// no console (the desktop lane is a scheduled task), and a console child of a
// console-less parent allocates a fresh one - which Win11 hands to Windows Terminal as
// a foreground tab titled with the command line, stealing focus mid-turn.
func detachedShellCommand(command string) (*exec.Cmd, error) {
	spec, err := selectedShell()
	if err != nil {
		return nil, err
	}
	switch spec.id {
	case "cmd":
		// The raw line, byte-for-byte: cmd /C parses it itself, and argv is never
		// re-quoted. Ceiling: cmd's own grammar (no POSIX quoting, %VAR% expansion).
		c := exec.Command("cmd")
		c.SysProcAttr = &syscall.SysProcAttr{
			CmdLine:       "cmd /C " + command,
			CreationFlags: windows.CREATE_NO_WINDOW,
			HideWindow:    true,
		}
		return c, nil
	case "powershell":
		// -EncodedCommand is PowerShell's documented raw line: the script rides as base64
		// UTF-16LE, so $vars, quotes and newlines arrive byte-exact and nothing can expand
		// at the console boundary. The one-line preamble silences the first-use progress
		// record PowerShell otherwise serializes as a CLIXML blob onto the redirected
		// stderr (it would land in the shell log as noise). Ceiling: PowerShell v2+ (every
		// supported Windows), the command-line length cap (~32k encoded), a profile-less
		// session - an alias or function defined only in the user's profile is not there -
		// and the preamble shifts the user's own line numbers by one.
		c := exec.Command(spec.path,
			"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
			"-EncodedCommand", encodePowerShell(powerShellPreamble+command))
		c.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_NO_WINDOW,
			HideWindow:    true,
		}
		return c, nil
	case "git-bash":
		// The line is ONE argv element, so bash quoting survives verbatim. -l runs the
		// login profile first (the PATH the user's commands expect); ceiling: MSYS path
		// translation applies (C:\x is /c/x inside) and a cmd/PowerShell line is not bash
		// syntax - the pick changes the command language, by design.
		c := exec.Command(spec.path, "-lc", command)
		c.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_NO_WINDOW,
			HideWindow:    true,
		}
		return c, nil
	}
	return nil, fmt.Errorf("shell %q has no windows adapter", spec.id)
}

// powershellPreamble is prepended to every encoded script: the first-use progress record
// ("Preparing modules for first use") is the only thing PowerShell writes to a redirected
// stderr as CLIXML, and a shell log full of it is noise no command asked for.
const powerShellPreamble = "$ProgressPreference = 'SilentlyContinue'\n"

// encodePowerShell renders a script as the base64 UTF-16LE its -EncodedCommand takes.
func encodePowerShell(command string) string {
	units := utf16.Encode([]rune(command))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], u)
	}
	return base64.StdEncoding.EncodeToString(buf)
}
