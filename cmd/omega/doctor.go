package main

// doctor.go: `omega doctor` - one read-only pass over what omega needs, one line per
// check, a plain sentence for anything missing, and the exit code that says whether the
// installation is whole. It changes nothing: no file, no port, one request to the
// version service.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	doctorFound   = "found"
	doctorMissing = "missing"
	doctorOld     = "old"
)

// doctorCheck is one line of the answer.
type doctorCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// doctorRecord is the `--json` answer of `omega doctor`.
type doctorRecord struct {
	Checks []doctorCheck `json:"checks"`
}

// cmdDoctor runs every check and prints one line each. A line that is not found carries
// its fix sentence on the same line, and the command answers exit code 1.
func cmdDoctor(configPath string) error {
	checks := runDoctor(configPath)
	err := doctorVerdict(checks)
	if jsonAnswer {
		return emitJSON("doctor", doctorRecord{Checks: checks}, err)
	}
	for _, c := range checks {
		fmt.Println(doctorLine(c))
	}
	return err
}

// doctorLine renders one check as one line: the state first, then the name and what was
// found; a check that is not found ends with the sentence that says how to fix it.
func doctorLine(c doctorCheck) string {
	line := fmt.Sprintf("%-8s%s: %s", c.State, c.Name, c.Detail)
	if c.State != doctorFound && c.Fix != "" {
		line += " " + c.Fix
	}
	return line
}

// doctorVerdict turns the checks into the exit code: nil when every check is found, a
// plain error (exit 1) naming the counts otherwise.
func doctorVerdict(checks []doctorCheck) error {
	missing, old := 0, 0
	for _, c := range checks {
		switch c.State {
		case doctorMissing:
			missing++
		case doctorOld:
			old++
		}
	}
	if missing == 0 && old == 0 {
		return nil
	}
	return fmt.Errorf("%d missing, %d old - see the lines above", missing, old)
}

// runDoctor is the whole pass: home, settings file, model key and keypool, the lane,
// the version, the desktop app's permissions.
func runDoctor(configPath string) []doctorCheck {
	home := omegaHome()
	cfgPath := resolveConfigPath(configPath)
	cfg, cfgErr := loadDoctorConfig(cfgPath)
	return []doctorCheck{
		doctorCheckHome(home),
		doctorCheckSettings(cfgPath, cfgErr),
		doctorCheckModel(cfg, cfgErr),
		doctorCheckLane(cfg, cfgErr),
		doctorCheckVersion(),
		doctorCheckDesktop(home),
	}
}

// loadDoctorConfig reads the config the way LoadConfig does and writes nothing: the
// legacy omega.json fold and the home directory creation stay on the boot path, so a
// doctor run leaves every file as it was.
func loadDoctorConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		applyEnv(&cfg)
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, configReadError(path, err)
	}
	data, err = foldRetiredSections(data)
	if err != nil {
		return Config{}, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	applyEnv(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// doctorCheckHome reports whether the home directory exists and can be written.
func doctorCheckHome(home string) doctorCheck {
	c := doctorCheck{Name: "home of omega"}
	info, err := os.Stat(home)
	switch {
	case err != nil:
		c.State, c.Detail = doctorMissing, fmt.Sprintf("%s is not readable (%v).", home, err)
		c.Fix = "Run `omega setup` to create the home, or set OMEGA_HOME to a directory you can write."
	case !info.IsDir():
		c.State, c.Detail = doctorMissing, fmt.Sprintf("%s is not a directory.", home)
		c.Fix = "Point OMEGA_HOME at a directory and run `omega setup`."
	case info.Mode().Perm()&0o200 == 0:
		c.State, c.Detail = doctorMissing, fmt.Sprintf("%s is read-only.", home)
		c.Fix = fmt.Sprintf("Give your user write permission on %s (chmod u+w), or set OMEGA_HOME elsewhere.", home)
	default:
		c.State, c.Detail = doctorFound, home
	}
	return c
}

// doctorCheckSettings reports whether a config file exists and loads.
func doctorCheckSettings(path string, cfgErr error) doctorCheck {
	c := doctorCheck{Name: "settings file"}
	if path == "" {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("no config.yaml in %s.", omegaHome())
		c.Fix = fmt.Sprintf("Run `omega setup` to write %s/config/config.yaml.", omegaHome())
		return c
	}
	if cfgErr != nil {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("%s does not load: %v", path, cfgErr)
		c.Fix = "Fix the file by hand, or run `omega setup` to write a fresh one."
		return c
	}
	c.State, c.Detail = doctorFound, path
	return c
}

// doctorCheckModel reports whether the serving provider row, its model, its host and
// the key it needs are all named. The key may be the provider's own key or the client
// key of a keypool front the host passes through to.
func doctorCheckModel(cfg Config, cfgErr error) doctorCheck {
	c := doctorCheck{Name: "model key and keypool"}
	if cfgErr != nil {
		c.State, c.Detail = doctorMissing, "no settings to read the model from."
		c.Fix = "Fix the settings file first; `omega setup` writes one."
		return c
	}
	model := strings.TrimSpace(cfg.Provider.ModelName)
	if model == "" {
		c.State, c.Detail = doctorMissing, "no model is named (provider.model_name)."
		c.Fix = "Set provider.model_name, or run `omega setup`."
		return c
	}
	inst, ok := cfg.servingInstance()
	if !ok {
		c.State, c.Detail = doctorMissing, "no provider row is picked (provider.serving)."
		c.Fix = "Pick a provider row with provider.serving, or run `omega setup`."
		return c
	}
	typ := strings.ToLower(strings.TrimSpace(inst.Type))
	if typ == "" {
		typ = "ollama"
	}
	host := strings.TrimSpace(inst.Host)
	if host == "" && typ == "ollama" {
		host = strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	}
	if host == "" {
		host = doctorDefaultHost(typ)
	}
	needsKey := doctorNeedsKey(typ, host)
	key := inst.APIKey
	if key == "" {
		key = doctorEnvKey(typ)
	}
	if needsKey && key == "" {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("%s model %s via provider %q at %s has no api key.", typ, model, inst.Name, host)
		c.Fix = fmt.Sprintf("Set provider.instances.%s.api_key in config.yaml to your key (the keypool client key when the host is a keypool front), or run `omega setup`.", inst.Name)
		return c
	}
	note := "needs no key (local host or keypool front)"
	switch {
	case key != "":
		note = "key set"
	case typ == "mock":
		note = "needs no key"
	}
	c.State = doctorFound
	c.Detail = fmt.Sprintf("model %s via provider %q (%s) at %s, %s.", model, inst.Name, typ, host, note)
	return c
}

// doctorNeedsKey mirrors the provider's own key law: openai and anthropic always need
// one, a mock needs none, a local ollama server and a keypool front in ollama shape
// need none, and Ollama Cloud (ollama.com) needs one.
func doctorNeedsKey(typ, host string) bool {
	switch typ {
	case "mock":
		return false
	case "ollama":
		return doctorIsOllamaCloud(host)
	default:
		return true
	}
}

// doctorIsOllamaCloud reports whether host is Ollama Cloud, the one ollama host that
// requires an api key.
func doctorIsOllamaCloud(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return strings.Contains(h, "ollama.com")
}

// doctorDefaultHost is the host each provider type reaches for when the config names
// none (the same defaults the provider fills in).
func doctorDefaultHost(typ string) string {
	switch typ {
	case "openai":
		return "https://api.openai.com/v1"
	case "anthropic":
		return "https://api.anthropic.com/v1"
	case "ollama":
		return "http://localhost:11434"
	default:
		return ""
	}
}

// doctorEnvKey is the provider key the binary falls back to from the environment.
func doctorEnvKey(typ string) string {
	switch typ {
	case "ollama":
		return os.Getenv("OLLAMA_API_KEY")
	case "openai":
		return os.Getenv("OPENAI_API_KEY")
	case "anthropic":
		return os.Getenv("ANTHROPIC_API_KEY")
	default:
		return ""
	}
}

// doctorCheckLane reports whether the lane answers /health on the configured port.
func doctorCheckLane(cfg Config, cfgErr error) doctorCheck {
	c := doctorCheck{Name: "the lane"}
	if cfgErr != nil {
		c.State, c.Detail = doctorMissing, "no settings to find the lane's port."
		c.Fix = "Fix the settings file first, then start `omega serve`."
		return c
	}
	origin, _ := instanceOrigin(cfg)
	client := &http.Client{Timeout: 2 * time.Second}
	body, err := healthBody(client, origin)
	if err != nil || !strings.Contains(body, `"status":"ok"`) {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("nothing answers at %s.", origin)
		c.Fix = "Start it with `omega serve`, or open the desktop app."
		return c
	}
	c.State, c.Detail = doctorFound, fmt.Sprintf("serve answers at %s.", origin)
	return c
}

// doctorCheckVersion compares the running version with the newest stable release.
func doctorCheckVersion() doctorCheck {
	c := doctorCheck{Name: "version"}
	tag, err := doctorNewestRelease()
	if err != nil {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("could not read the newest version: %v.", err)
		c.Fix = "Check the network and run `omega doctor` again."
		return c
	}
	current := strings.TrimSpace(omegaVersion)
	cmp, ok := compareVersions(tag, trimBuildHash(current))
	if !ok {
		// An unparseable stamp (a dev build) proves no direction: the line says so
		// and still points at the release the version service offers.
		c.State = doctorOld
		c.Detail = fmt.Sprintf("running %s with no release stamp, newest is %s.", current, tag)
		c.Fix = fmt.Sprintf("Install the release with `omega update` (%s).", tag)
		return c
	}
	if cmp > 0 {
		c.State = doctorOld
		c.Detail = fmt.Sprintf("running %s, newest is %s.", current, tag)
		c.Fix = fmt.Sprintf("Run `omega update` to install %s.", tag)
		return c
	}
	c.State, c.Detail = doctorFound, fmt.Sprintf("running %s, newest is %s.", current, tag)
	return c
}

// doctorNewestRelease asks the version service for the newest stable tag: one short
// GET, a bounded read, and the same OMEGA_UPDATE_API_BASE seam `omega update` reads.
func doctorNewestRelease() (string, error) {
	base := githubAPIBase
	if env := os.Getenv("OMEGA_UPDATE_API_BASE"); env != "" {
		base = env
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/repos/" + repoSlug + "/releases/latest")
	if err != nil {
		// The transport error (URL, socket text) stays out of the answer line: the
		// user needs to know the service was unreachable, not read a Go error.
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return "", fmt.Errorf("the version service took too long to answer")
		}
		return "", fmt.Errorf("the version service did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the version service answered %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", fmt.Errorf("unreadable answer")
	}
	if rel.TagName == "" {
		return "", fmt.Errorf("no release tag")
	}
	return rel.TagName, nil
}

// doctorDesktopApp answers the running executable's path and whether this omega runs as
// the installed desktop app. A test seam: the test binary is never the desktop app.
var doctorDesktopApp = desktopAppForProcess

// desktopAppForProcess reports whether this omega runs on the desktop: the Windows
// install folder install.ps1 copies into, or a macOS app bundle. An omega run from a
// checkout or a release folder is the CLI, not the desktop app.
func desktopAppForProcess() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	return exe, isDesktopInstall(exe)
}

// isDesktopInstall reports whether exe sits in the installed desktop app's folder.
func isDesktopInstall(exe string) bool {
	if runtime.GOOS == "windows" {
		if dir := windowsDesktopDir(); dir != "" {
			return strings.EqualFold(canonPath(filepath.Dir(exe)), canonPath(dir))
		}
		return false
	}
	return isAppBundleInstall(filepath.Dir(exe))
}

// windowsDesktopDir is the folder the Windows installer copies the app into:
// OMEGA_INSTALL_DIR when set (desktop-package.ps1 honours it), else the default
// %LOCALAPPDATA%\Programs\omega.
func windowsDesktopDir() string {
	if dir := strings.TrimSpace(os.Getenv("OMEGA_INSTALL_DIR")); dir != "" {
		return dir
	}
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		return filepath.Join(local, "Programs", "omega")
	}
	return ""
}

// doctorCheckDesktop checks the desktop app's permissions when omega runs on the
// desktop: the app binary must be readable and executable, and its home writable (the
// config, the database, the log and a release-folder update all land there).
func doctorCheckDesktop(home string) doctorCheck {
	c := doctorCheck{Name: "desktop app permissions"}
	exe, onDesktop := doctorDesktopApp()
	if !onDesktop {
		c.State, c.Detail = doctorFound, "not running on the desktop."
		return c
	}
	info, err := os.Stat(exe)
	if err != nil {
		c.State = doctorMissing
		c.Detail = fmt.Sprintf("the desktop app at %s is not readable.", exe)
		c.Fix = "Reinstall the app from the release archive so the binary sits where your user can read and run it."
		return c
	}
	var problems []string
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		problems = append(problems, fmt.Sprintf("%s is not executable.", exe))
	}
	if hinfo, herr := os.Stat(home); herr != nil || !hinfo.IsDir() || hinfo.Mode().Perm()&0o200 == 0 {
		problems = append(problems, fmt.Sprintf("its home %s is not writable.", home))
	}
	if len(problems) > 0 {
		c.State = doctorMissing
		c.Detail = strings.Join(problems, " ")
		c.Fix = "Give the desktop app permission to run and write its folder (chmod u+x the app, chmod u+w the home), or reinstall it."
		return c
	}
	c.State, c.Detail = doctorFound, fmt.Sprintf("the app at %s can run and write %s.", exe, home)
	return c
}
