package main

// ps_test.go: the contract of omega ps and omega stop - the list of everything omega
// runs (background shells, helper agents, scheduled jobs) and the one command that stops
// any of it by id. The live state lives in the capsules that own the work and in the
// home's live records, so a ps invocation in its own process sees what a serving omega
// is running.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/delegate"
	"github.com/EndoTheDev/omega/harness/terminal"
)

// psLongCommand is a background shell command that keeps running until it is killed.
// The Windows form redirects the delay to NUL so killing the shell closes its log pipe.
func psLongCommand() string {
	if runtime.GOOS == "windows" {
		return "ping -n 60 127.0.0.1 >NUL"
	}
	return "sleep 60"
}

// psSleepStub writes a stub omega binary that keeps running until it is killed: the
// delegate task spawns it as its child. The Windows form loops inside cmd.exe itself: a
// grandchild (ping) would inherit the child's stdout pipe and hold cmd.Wait open past
// the kill, and the test needs the stop to settle.
func psSleepStub(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "omega-stub")
	body := "#!/bin/sh\nsleep 60 >/dev/null 2>&1\necho stub-done\n"
	if runtime.GOOS == "windows" {
		path += ".bat"
		body = "@echo off\r\n:loop\r\ngoto loop\r\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	return path
}

// waitPSCapture runs omega ps until its answer carries want (the helper record may land a
// beat after the child starts) and returns the answer.
func waitPSCapture(t *testing.T, want string) string {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	var out string
	for {
		var err error
		out, err = runCaptured(t, "ps")
		if err != nil {
			t.Fatalf("omega ps: %v", err)
		}
		if strings.Contains(out, want) {
			return out
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("omega ps never listed %q within %s:\n%s", want, testWaitTimeout, out)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// decodePSRows decodes the rows of one `omega ps --json` answer and checks that every row
// carries exactly the four contract keys: id, kind, age and log.
func decodePSRows(t *testing.T, out string) []map[string]string {
	t.Helper()
	ans := decodeAnswer(t, out)
	if !ans.OK || ans.Command != "ps" {
		t.Fatalf("ps --json answer = %+v", ans)
	}
	var result struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(ans.Result, &result); err != nil {
		t.Fatalf("ps --json result: %v (%s)", err, ans.Result)
	}
	if result.Rows == nil {
		t.Fatalf("ps --json result carries no rows array: %s", ans.Result)
	}
	rows := make([]map[string]string, 0, len(result.Rows))
	for _, raw := range result.Rows {
		row := map[string]string{}
		for _, key := range []string{"id", "kind", "age", "log"} {
			v, ok := raw[key]
			if !ok {
				t.Errorf("ps --json row %v has no %q key", raw, key)
				continue
			}
			s, ok := v.(string)
			if !ok {
				t.Errorf("ps --json row key %q = %v (%T), want a string", key, v, v)
				continue
			}
			row[key] = s
		}
		for key := range raw {
			if key != "id" && key != "kind" && key != "age" && key != "log" {
				t.Errorf("ps --json row carries unexpected key %q: %v", key, raw)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// TestPSListsAndStopsABackgroundShell is the card's first check: a background shell
// command appears in omega ps with its kind and log, omega stop ends it by id, and the
// stopped shell is gone from the list. The plain table and --json answer from the same
// rows.
func TestPSListsAndStopsABackgroundShell(t *testing.T) {
	home := commandHome(t)
	reg := terminal.NewRegistry(terminal.RegistryConfig{Home: home, KillGraceSeconds: 1})
	t.Cleanup(reg.Close)
	entry, err := reg.Spawn(context.Background(), psLongCommand(), "ps-probe", "")
	if err != nil {
		t.Fatalf("spawn background shell: %v", err)
	}
	if entry.Exited {
		t.Fatalf("spawned shell already exited: %+v", entry)
	}

	out, err := runCaptured(t, "ps")
	if err != nil {
		t.Fatalf("omega ps: %v", err)
	}
	for _, want := range []string{"ID", "KIND", "AGE", "LOG", "ps-probe", "shell", entry.LogPath} {
		if !strings.Contains(out, want) {
			t.Errorf("omega ps table is missing %q:\n%s", want, out)
		}
	}

	rows := decodePSRows(t, mustCapture(t, "ps", "--json"))
	found := false
	for _, row := range rows {
		if row["id"] != "ps-probe" {
			continue
		}
		found = true
		if row["kind"] != "shell" {
			t.Errorf("ps --json kind = %q, want shell", row["kind"])
		}
		if row["age"] == "" || row["age"] == "-" {
			t.Errorf("ps --json age = %q, want the shell's running age", row["age"])
		}
		if row["log"] != entry.LogPath {
			t.Errorf("ps --json log = %q, want %q", row["log"], entry.LogPath)
		}
	}
	if !found {
		t.Fatalf("ps --json rows carry no ps-probe row: %+v", rows)
	}

	stopOut, err := runCaptured(t, "stop", "ps-probe")
	if err != nil {
		t.Fatalf("omega stop ps-probe: %v", err)
	}
	if !strings.Contains(stopOut, "ps-probe") || !strings.Contains(stopOut, "stopped") {
		t.Errorf("omega stop answer = %q, want the stopped shell named", stopOut)
	}

	after, err := runCaptured(t, "ps")
	if err != nil {
		t.Fatalf("omega ps after stop: %v", err)
	}
	if want := "no running items\n"; after != want {
		t.Errorf("omega ps after the stop = %q, want %q", after, want)
	}

	// A second shell stopped through --json answers the family shape.
	if _, err := reg.Spawn(context.Background(), psLongCommand(), "ps-json-stop", ""); err != nil {
		t.Fatalf("spawn second shell: %v", err)
	}
	jout := mustCapture(t, "stop", "ps-json-stop", "--json")
	ans := decodeAnswer(t, jout)
	if !ans.OK || ans.Command != "stop" {
		t.Fatalf("stop --json answer = %+v", ans)
	}
	var result psStopResult
	if err := json.Unmarshal(ans.Result, &result); err != nil {
		t.Fatalf("stop --json result: %v (%s)", err, ans.Result)
	}
	if result.ID != "ps-json-stop" || result.Kind != psKindShell || result.Message == "" {
		t.Errorf("stop --json result = %+v, want the shell id, kind and message", result)
	}
	if after, err := runCaptured(t, "ps"); err != nil || strings.Contains(after, "ps-json-stop") {
		t.Errorf("the json-stopped shell is still listed (err %v):\n%s", err, after)
	}
}

// mustCapture runs one CLI invocation and fails the test on an error.
func mustCapture(t *testing.T, argv ...string) string {
	t.Helper()
	out, err := runCaptured(t, argv...)
	if err != nil {
		t.Fatalf("omega %s: %v", strings.Join(argv, " "), err)
	}
	return out
}

// TestPSStopUnknownIDRefuses pins the refusal: an id no live item carries names itself,
// exits non-zero, and answers the family shape under --json.
func TestPSStopUnknownIDRefuses(t *testing.T) {
	commandHome(t)
	out, err := runCaptured(t, "stop", "no-such-id")
	if err == nil {
		t.Fatalf("omega stop no-such-id answered no error (stdout %q)", out)
	}
	if !strings.Contains(err.Error(), "no running item with id") || !strings.Contains(err.Error(), "no-such-id") {
		t.Errorf("refusal = %v, want the unknown id named", err)
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("refusal exit code = %d, want 2", code)
	}
	if out != "" {
		t.Errorf("refusal printed %q on stdout, want nothing", out)
	}

	// No id is the same clear refusal, under the family shape too.
	noIDOut, noIDErr := runCaptured(t, "stop", "--json")
	if noIDErr == nil {
		t.Fatal("`omega stop --json` with no id answered no error")
	}
	if ans := decodeAnswer(t, noIDOut); ans.OK || ans.Command != "stop" || !strings.Contains(ans.Error, "usage: omega stop <id>") {
		t.Errorf("`omega stop --json` with no id = %+v, want the usage refusal", ans)
	}

	jout, jerr := runCaptured(t, "stop", "no-such-id", "--json")
	if jerr == nil {
		t.Fatal("omega stop no-such-id --json answered no error")
	}
	ans := decodeAnswer(t, jout)
	if ans.OK || ans.Command != "stop" || ans.Error == "" {
		t.Errorf("refusal --json answer = %+v, want ok false with the error", ans)
	}
}

// TestPSModuleOffHidesItemsAndStopRefuses pins the always-on rule: with the terminal
// module switched off in settings the two commands still answer, the module's running
// shell simply does not appear in the list, and a stop naming its id refuses clearly.
func TestPSModuleOffHidesItemsAndStopRefuses(t *testing.T) {
	home := t.TempDir()
	config := "provider:\n  model_name: test-model\ndisabled:\n  - terminal\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(config), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("OMEGA_HOME", home)

	reg := terminal.NewRegistry(terminal.RegistryConfig{Home: home, KillGraceSeconds: 1})
	t.Cleanup(reg.Close)
	if _, err := reg.Spawn(context.Background(), psLongCommand(), "hidden-shell", ""); err != nil {
		t.Fatalf("spawn background shell: %v", err)
	}

	out, err := runCaptured(t, "ps")
	if err != nil {
		t.Fatalf("omega ps with the terminal module off: %v", err)
	}
	if want := "no running items\n"; out != want {
		t.Errorf("omega ps with the terminal module off = %q, want %q", out, want)
	}
	if strings.Contains(out, "hidden-shell") {
		t.Errorf("a switched-off module's shell appeared in omega ps:\n%s", out)
	}

	stopOut, err := runCaptured(t, "stop", "hidden-shell")
	if err == nil {
		t.Fatalf("omega stop reached a switched-off module's shell (stdout %q)", stopOut)
	}
	if !strings.Contains(err.Error(), "no running item with id") || !strings.Contains(err.Error(), "switched off") {
		t.Errorf("refusal = %v, want the unknown id and the switched-off module named", err)
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("refusal exit code = %d, want 2", code)
	}
	// The refused stop did not touch the shell: it is still running.
	if e, ok := reg.Find("hidden-shell"); !ok || e.Exited {
		t.Errorf("the refused stop ended the switched-off module's shell: %+v (found=%v)", e, ok)
	}
}

// mountPSDelegate mounts the capsule set on the current OMEGA_HOME and answers the
// delegate capsule's own face plus its dismount handle. It is the mount ps.go's sources
// adapters wrap, kept raw here so the test can spawn through the capsule.
func mountPSDelegate(t *testing.T) (*delegate.Delegate, func()) {
	t.Helper()
	cfg := configForCLI(nil)
	plugins, err := buildPlugins(cfg)
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	pctx := &agent.Context{
		CWD:              cwd(),
		Configs:          agent.RouteConfigs(plugins, cfg),
		DisabledTools:    cfg.Disabled.Tools,
		AgentMode:        cfg.Mode,
		ToolDescriptions: cfg.ToolDescriptions,
	}
	reg, err := agent.MountAllAPI(plugins, pctx, nil, cfg.Disabled.Modules)
	if err != nil {
		t.Fatalf("mount extensions: %v", err)
	}
	cleanup := func() { _ = agent.DismountAll(reg, pctx) }
	for _, p := range plugins {
		if pl, ok := p.(*delegate.Plugin); ok {
			if d := pl.Delegate(); d != nil {
				return d, cleanup
			}
		}
	}
	cleanup()
	t.Fatal("the mount produced no delegate capsule")
	return nil, nil
}

// TestPSListsAndStopsAHelperAgent is the card's second check for helpers: a helper a
// mounted delegate capsule spawned appears in omega ps (a fresh mount reading the home's
// live record) with kind helper and its id, --json carries its row with an empty log, and
// omega stop ends it by id.
func TestPSListsAndStopsAHelperAgent(t *testing.T) {
	commandHome(t)
	t.Setenv("OMEGA_BIN", psSleepStub(t))

	// The helper is spawned by a mounted delegate capsule - the serving omega's shape.
	d, cleanup := mountPSDelegate(t)
	defer cleanup()
	settled := make(chan error, 1)
	go func() {
		_, rerr := d.Tools()["delegate.task"].Run(context.Background(), map[string]any{
			"prompt":  "slow helper",
			"timeout": 120,
		})
		settled <- rerr
	}()

	out := waitPSCapture(t, "helper")
	var helperID string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == psKindHelper {
			helperID = fields[0]
		}
	}
	if helperID == "" {
		t.Fatalf("omega ps listed no helper row:\n%s", out)
	}
	if !strings.Contains(out, psNoLog) {
		t.Errorf("the helper row invents a log path: no %q in:\n%s", psNoLog, out)
	}

	var helperRow map[string]string
	for _, row := range decodePSRows(t, mustCapture(t, "ps", "--json")) {
		if row["kind"] == psKindHelper {
			helperRow = row
		}
	}
	if helperRow == nil {
		t.Fatal("ps --json carries no helper row")
	}
	if helperRow["id"] != helperID || helperRow["log"] != "" || helperRow["age"] == "" {
		t.Errorf("helper --json row = %+v, want id %q, an empty log and an age", helperRow, helperID)
	}

	stopOut, err := runCaptured(t, "stop", helperID)
	if err != nil {
		t.Fatalf("omega stop %s: %v", helperID, err)
	}
	if !strings.Contains(stopOut, helperID) || !strings.Contains(stopOut, "stopped") {
		t.Errorf("stop answer = %q, want the helper named", stopOut)
	}
	after, err := runCaptured(t, "ps")
	if err != nil {
		t.Fatalf("omega ps after stopping the helper: %v", err)
	}
	if strings.Contains(after, helperID) {
		t.Errorf("the stopped helper is still listed:\n%s", after)
	}
	select {
	case <-settled:
	case <-time.After(testWaitTimeout):
		t.Fatal("the delegate task never settled after omega stop")
	}
}

// TestPSListsAScheduledJobFire pins the cron kind: a fire in flight in another omega
// (its live record names that process) appears with its key as the id and kind cron, the
// plain table says it has no log, and omega stop cancels it through the owning process -
// the queued stop request names the key and the owner's record clears.
// A helper's kind carries the word that started the run, and the row still sorts with
// the helpers. The json row carries the same kind.
func TestPSNamesTheOriginOfAStartedRun(t *testing.T) {
	commandHome(t)
	t.Setenv("OMEGA_BIN", psSleepStub(t))
	d, cleanup := mountPSDelegate(t)
	defer cleanup()
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "a card's work", Origin: "kanban", TaskID: "card-one"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		// The engine stops a child by its live id, which carries the owner before the
		// task's own id. The stop is checked and waited out: a child left running would
		// be counted by the next test.
		for _, row := range d.Running() {
			if strings.HasSuffix(row.ID, "-card-one") {
				if serr := d.Stop(row.ID); serr != nil {
					t.Errorf("stopping the test's own child: %v", serr)
				}
			}
		}
		deadline := time.Now().Add(testWaitTimeout)
		for time.Now().Before(deadline) {
			left := false
			for _, row := range d.Running() {
				if strings.HasSuffix(row.ID, "-card-one") {
					left = true
				}
			}
			if !left {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Error("the test's own child was not stopped before the test ended")
	}()
	out := waitPSCapture(t, psKindHelper+":kanban")
	if !strings.Contains(out, "card-one") {
		t.Errorf("the started run is not listed under its own id:\n%s", out)
	}
	rows := decodePSRows(t, mustCapture(t, "ps", "--json"))
	found := false
	for _, row := range rows {
		// A helper's id carries the owner and the process before the task's own id.
		if strings.HasSuffix(row["id"], "-card-one") && row["kind"] == psKindHelper+":kanban" {
			found = true
		}
	}
	if !found {
		t.Errorf("ps --json carries no row with the origin kind: %v", rows)
	}
	_ = run
}

// A listed run that carries an origin is stopped by its id, like any helper. The stop
// command reads the kind's first word, so the origin after the colon does not hide it.
func TestPSStopsARunThatCarriesAnOrigin(t *testing.T) {
	commandHome(t)
	t.Setenv("OMEGA_BIN", psSleepStub(t))
	d, cleanup := mountPSDelegate(t)
	defer cleanup()
	if _, err := d.Start(context.Background(), core.WorkerStart{Prompt: "a card's work", Origin: "kanban", TaskID: "card-stop"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	out := waitPSCapture(t, psKindHelper+":kanban")
	var id string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == psKindHelper+":kanban" && strings.HasSuffix(fields[0], "-card-stop") {
			id = fields[0]
		}
	}
	if id == "" {
		t.Fatalf("omega ps listed no row for the run:\n%s", out)
	}
	stopOut, err := runCaptured(t, "stop", id)
	if err != nil {
		t.Fatalf("omega stop %s: %v", id, err)
	}
	if !strings.Contains(stopOut, id) || !strings.Contains(stopOut, "stopped") {
		t.Errorf("stop answer = %q, want the run named", stopOut)
	}
	after, err := runCaptured(t, "ps")
	if err != nil {
		t.Fatalf("omega ps after stopping the run: %v", err)
	}
	if strings.Contains(after, id) {
		t.Errorf("the stopped run is still listed:\n%s", after)
	}
}

// The table keeps a helper with an origin beside the other helpers, not at the end.
func TestPSRanksAHelperWithAnOriginWithTheHelpers(t *testing.T) {
	if got := psKindRank(psKindHelper + ":kanban"); got != psKindRank(psKindHelper) {
		t.Fatalf("a helper with an origin ranks %d, want the helper rank %d", got, psKindRank(psKindHelper))
	}
	if got := psKindRank(psKindCron); got != 2 {
		t.Fatalf("the cron rank changed: %d", got)
	}
}

func TestPSListsAScheduledJobFire(t *testing.T) {
	home := commandHome(t)

	// The owning process: a real live child stands in for the serving omega's pid.
	owner := exec.Command(psSleepStub(t))
	if err := owner.Start(); err != nil {
		t.Fatalf("start owner stand-in: %v", err)
	}
	ownerPID := owner.Process.Pid
	t.Cleanup(func() {
		_ = owner.Process.Kill()
		_ = owner.Wait()
	})

	liveDir := filepath.Join(home, "data", "cron-live")
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatalf("mkdir cron-live: %v", err)
	}
	record := filepath.Join(liveDir, fmt.Sprintf("%d-fire.json", ownerPID))
	body, err := json.Marshal(map[string]any{
		"key":        "nightly",
		"job":        "nightly",
		"started_at": time.Now().Add(-90 * time.Second).Unix(),
		"owner_pid":  ownerPID,
	})
	if err != nil {
		t.Fatalf("marshal live fire: %v", err)
	}
	if err := os.WriteFile(record, body, 0o644); err != nil {
		t.Fatalf("write live fire: %v", err)
	}

	out := mustCapture(t, "ps")
	if !strings.Contains(out, "nightly") || !strings.Contains(out, psKindCron) {
		t.Errorf("omega ps table lost the cron fire:\n%s", out)
	}
	if !strings.Contains(out, psNoLog) {
		t.Errorf("omega ps table invents a log for the cron fire:\n%s", out)
	}
	var cronRow map[string]string
	for _, row := range decodePSRows(t, mustCapture(t, "ps", "--json")) {
		if row["id"] == "nightly" {
			cronRow = row
		}
	}
	if cronRow == nil {
		t.Fatal("ps --json carries no nightly row")
	}
	if cronRow["kind"] != psKindCron || cronRow["log"] != "" || cronRow["age"] == "" {
		t.Errorf("cron --json row = %+v, want kind cron, empty log and an age", cronRow)
	}

	// The owning omega's side: watch the key's final stop request file (cron's keyToken
	// name) until it carries the request, then clear the live record the way its runner
	// does when the fire's context is cancelled. A temp file the atomic writer is still
	// renaming into place is not a request.
	reqSeen := make(chan string, 1)
	stopDir := filepath.Join(home, "data", "cron-stop")
	sum := sha256.Sum256([]byte("nightly"))
	reqPath := filepath.Join(stopDir, hex.EncodeToString(sum[:6])+".json")
	go func() {
		deadline := time.Now().Add(testWaitTimeout)
		for {
			data, rerr := os.ReadFile(reqPath)
			if rerr == nil && len(data) > 0 {
				// The stopping process polls the live record while this goroutine removes
				// it; a remove that lands during that read fails on Windows, so retry until
				// the record is gone.
				for {
					ferr := os.Remove(record)
					if ferr == nil || os.IsNotExist(ferr) {
						reqSeen <- string(data)
						return
					}
					if !time.Now().Before(deadline) {
						reqSeen <- ""
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			if !time.Now().Before(deadline) {
				reqSeen <- ""
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	stopOut, err := runCaptured(t, "stop", "nightly")
	if err != nil {
		t.Fatalf("omega stop nightly: %v", err)
	}
	if req := <-reqSeen; !strings.Contains(req, "nightly") {
		t.Errorf("the stop request the owner saw = %q, want the job key", req)
	}
	if !strings.Contains(stopOut, "nightly") || !strings.Contains(stopOut, "stopped") {
		t.Errorf("stop answer = %q, want the fire named", stopOut)
	}
	if after, err := runCaptured(t, "ps"); err != nil || strings.Contains(after, "nightly") {
		t.Errorf("the stopped cron fire is still listed (err %v):\n%s", err, after)
	}
}

// TestPSCollidingHelperIDsStayDistinct pins the helper id rule across capsules: two
// delegate capsules on one home both name their first helper task-1 (the task counter is
// per capsule), yet each helper gets its own live record, its own omega ps row and its
// own stop target. Stopping one leaves the other listed and running.
func TestPSCollidingHelperIDsStayDistinct(t *testing.T) {
	home := commandHome(t)
	t.Setenv("OMEGA_BIN", psSleepStub(t))

	type mounted struct {
		cleanup func()
		helper  *delegate.Delegate
		settled chan error
	}
	mountOne := func() mounted {
		d, cleanup := mountPSDelegate(t)
		m := mounted{cleanup: cleanup, helper: d, settled: make(chan error, 1)}
		go func() {
			_, rerr := d.Tools()["delegate.task"].Run(context.Background(), map[string]any{
				"prompt":  "slow helper",
				"timeout": 120,
			})
			m.settled <- rerr
		}()
		return m
	}
	first := mountOne()
	defer first.cleanup()
	second := mountOne()
	defer second.cleanup()

	deadline := time.Now().Add(testWaitTimeout)
	var ids []string
	for {
		all := first.helper.Running()
		if len(all) == 2 {
			for _, h := range all {
				ids = append(ids, h.ID)
			}
			break
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("expected two helper records in the home within %s, got %+v", testWaitTimeout, all)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if ids[0] == ids[1] {
		t.Fatalf("two helpers share one id: %v", ids)
	}
	for _, id := range ids {
		if !strings.HasSuffix(id, "-task-1") {
			t.Errorf("helper id = %q, want the capsule's first task (task-1) prefixed by its owner", id)
		}
	}
	records, err := os.ReadDir(filepath.Join(home, "data", "helpers"))
	if err != nil || len(records) != 2 {
		t.Fatalf("helper records on disk = %v (err %v), want two", records, err)
	}

	rows := decodePSRows(t, mustCapture(t, "ps", "--json"))
	helperRows := map[string]bool{}
	for _, row := range rows {
		if row["kind"] == psKindHelper {
			helperRows[row["id"]] = true
		}
	}
	if len(helperRows) != 2 || !helperRows[ids[0]] || !helperRows[ids[1]] {
		t.Fatalf("ps --json helper rows = %v, want both ids %v", helperRows, ids)
	}

	if _, err := runCaptured(t, "stop", ids[0]); err != nil {
		t.Fatalf("omega stop %s: %v", ids[0], err)
	}
	select {
	case <-first.settled:
	case <-time.After(testWaitTimeout):
		t.Fatal("the first stopped helper never settled")
	}
	select {
	case <-second.settled:
		t.Fatal("stopping one helper ended the other")
	default:
	}
	after := mustCapture(t, "ps")
	if strings.Contains(after, ids[0]) {
		t.Errorf("the stopped helper is still listed:\n%s", after)
	}
	if !strings.Contains(after, ids[1]) {
		t.Errorf("stopping one helper dropped the other from omega ps:\n%s", after)
	}

	if _, err := runCaptured(t, "stop", ids[1]); err != nil {
		t.Fatalf("omega stop %s: %v", ids[1], err)
	}
	select {
	case <-second.settled:
	case <-time.After(testWaitTimeout):
		t.Fatal("the second stopped helper never settled")
	}
	if final, err := runCaptured(t, "ps"); err != nil || final != "no running items\n" {
		t.Errorf("omega ps after both stops = %q (err %v), want the empty list", final, err)
	}
}
