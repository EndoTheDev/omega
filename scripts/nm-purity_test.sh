#!/usr/bin/env bash
set -uo pipefail

# nm-purity_test.sh - cheap negative-branch tests for scripts/nm-purity.sh.
# The positive law (zero module symbols) is the canary itself: CI runs
# scripts/nm-purity.sh directly - one build inside a throwaway worktree,
# the test suite does not double it.

PURITY="$(cd "$(dirname "$0")" && pwd)/nm-purity.sh"

# winbtw seam (t_61673a95): the native tools this suite drives (python3,
# gofmt) cannot read MSYS /tmp paths, and mktemp seeds there by default -
# every scrub pass died invisibly and its assertions failed as lies.
# Repoint the temp base at a Windows-visible dir when cygpath exists;
# the Linux/CI lane has no cygpath and keeps today's /tmp behavior.
if command -v cygpath >/dev/null 2>&1 && [ -n "${LOCALAPPDATA:-}" ]; then
  WINTMP="$(cygpath -m "$LOCALAPPDATA/Temp" 2>/dev/null || true)"
  if [ -n "$WINTMP" ] && [ -d "$WINTMP" ]; then
    export TMPDIR="$WINTMP"
  fi
fi

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

# scrub - run the extracted scrub.py against the current fixture dir.
# stderr stays LIVE on purpose: a silently-skipped scrub reds every
# downstream assertion with lies - the failure mode that hid the
# winbtw breakage for weeks. A nonzero exit is counted here loud.
scrub() (
  cd "$TESTDIR" && exec python3 "$SCRUBPY" "$@"
)

# 1. unknown arg refuses loud with the usage exit code
if bash "$PURITY" --nonsense >/dev/null 2>&1; then
  bad "unknown arg was accepted"
elif [ $? -eq 2 ]; then
  ok
else
  bad "unknown arg exited $?, want 2"
fi

# 2. a module that does not exist fails RED, not green
if bash "$PURITY" --module definitely-not-a-module >/dev/null 2>&1; then
  bad "a nonexistent module purity-checked GREEN"
elif [ $? -eq 1 ]; then
  ok
else
  bad "nonexistent module exited $?, want 1"
fi

# 3. the canary module list default: no args means kanban - the script's
# own help states it, and a wrong default silently rots the canary
if ! bash "$PURITY" --help 2>/dev/null | grep -q "kanban"; then
  bad "help does not name the kanban default"
else
  ok
fi

# 4. the noun check is scoped to omega-owned symbols: the owned-symbol
# filter exists and its result file is what the noun greps. The
# nightly proved the unscoped form: robfig/cron (continuous's
# scheduler), modernc.org/memory (the sqlite driver) and the
# crypto stdlib all carry capsule nouns through no wire of ours.
if ! grep -q 'EndoTheDev/omega/' "$PURITY"; then
  bad "noun check has no omega-owned scope filter"
else
  ok
fi
if grep -q 'grep -E .*EndoTheDev.*MOD\.own' "$PURITY" || grep -q 'grep -w "$MOD" "$TMP/$MOD.own.host"' "$PURITY"; then
  ok
else
  bad "noun check does not grep the host-scoped owned-symbols file"
fi

# 5. nm output is read once into a file, never piped straight into
# grep -wq: under pipefail that exits at the first match, kills the
# upstream nm with SIGPIPE, and the pipeline's 141 reads as no-match -
# the noun check became a coin flip (the card proves it both ways).
if grep -q 'grep -wq "$MOD"' "$PURITY"; then
  bad "noun check pipes nm into grep -wq - the SIGPIPE no-op is back"
else
  ok
fi

# 6. the scope filter bites for real: the script's own own-symbol grep
# runs against a synthetic nm table carrying the exact nightly evidence
# (run 40563853766). Third-party nouns drop; omega-owned symbol paths
# and main-scope type descriptors stay in scope.
SCOPE_LINE="$(grep -n "grep -E 'github" "$PURITY" | head -1 | cut -d: -f1)"
SCOPE_PAT="$(sed -n "${SCOPE_LINE}p" "$PURITY" | sed -e "s/.*grep -E '//" -e "s/'.*//")"
OWNFILE="$(mktemp)"
printf '%s\n' \
  '0 T github.com/robfig/cron/v3.Cron.Run' \
  '0 T modernc.org/memory.Memory' \
  '0 T crypto/internal/fips140/drbg.memory' \
  '0 D type:.eq.struct { Title string "title"; Verdict string "verdict" }' \
  > "$OWNFILE"
printf '%s\n' \
  '0 T github.com/EndoTheDev/omega/cmd/omega/config.(*Server).run' \
  '0 T main.runtimeArgs' \
  '0 D type:.eq.struct { Skills main.SkillsConfig; Memory main.MemoryConfig }' \
  >> "$OWNFILE"
grep -E "$SCOPE_PAT" "$OWNFILE" > "$OWNFILE.out" 2>/dev/null || true
grep -q 'EndoTheDev\|main\.' "$OWNFILE.out" && ! grep -q 'robfig\|modernc\|crypto/internal\|Verdict string' "$OWNFILE.out" \
  && ok || bad "scope filter keeps third-party nouns or drops omega-owned ones"
rm -f "$OWNFILE" "$OWNFILE.out"

# 6b. the noun check excludes another capsule's package vocabulary, so
# the go1.26.10 runner's NAMED terminal itab (t_1b96003f nightly red)
# cannot count a DIFFERENT module's type name against this capsule.
# The full pipeline on a synthetic table: scope filter, host strip,
# then the word-grep. The exact failing itab is green for --module
# process; a host-scope noun still reds, and it reds where it lives -
# an itab with a mixed shape (modules operand + main.process operand)
# keeps the host operand after the strip. The -w word law is unchanged:
# main.processRunner is a substring, not the word, and stays green.
STRIP_SED="$(grep "sed -E 's" "$PURITY" | sed -e "s/^.*sed -E '//" -e "s/'.*//" | head -1)"
if [ -z "$STRIP_SED" ]; then
  bad "noun check has no host-strip sed to extract"
else
  NOUNFILE="$(mktemp)"
  NOUNLINE='d17070 R go:itab.*github.com/EndoTheDev/omega/harness/terminal.ptyProcess,github.com/EndoTheDev/omega/harness/terminal.process'
  case_green() {
    printf '%s\n' \
      "$NOUNLINE" \
      '0 T github.com/robfig/cron/v3.Cron.Run' \
      '0 T github.com/EndoTheDev/omega/cmd/omega/config.(*Server).run' \
      '0 T main.runtimeArgs' \
      '0 T main.processRunner' \
    > "$NOUNFILE.nm"
    grep -E 'github\.com/EndoTheDev/omega/|(^|[^/])main\.' "$NOUNFILE.nm" > "$NOUNFILE.own" 2>/dev/null || true
    sed -E "$STRIP_SED" "$NOUNFILE.own" > "$NOUNFILE.host" 2>/dev/null || true
    if grep -w process "$NOUNFILE.host" > "$NOUNFILE.log" 2>&1; then
      bad "the terminal itab still counts against the process noun check: $(cat "$NOUNFILE.log")"
    else
      ok
    fi
    grep -q 'main.processRunner' "$NOUNFILE.host" \
      && ! grep -wq process "$NOUNFILE.host" \
      && ok || bad "host scope lost from the noun check (processRunner fixture vanished)"
  }
  case_green
  case_red() {
    printf '%s\n' \
      'd17071 R go:itab.*main.shell,main.process' \
      '0 R go:itab.*github.com/EndoTheDev/omega/harness/terminal.ptyProcess,main.process' \
      '0 T main.(*agent).process' \
    > "$NOUNFILE.nm"
    grep -E 'github\.com/EndoTheDev/omega/|(^|[^/])main\.' "$NOUNFILE.nm" > "$NOUNFILE.own" 2>/dev/null || true
    sed -E "$STRIP_SED" "$NOUNFILE.own" > "$NOUNFILE.host" 2>/dev/null || true
    if grep -wq process "$NOUNFILE.host"; then
      ok
      grep -wq 'main\.process' "$NOUNFILE.host" \
        && ok || bad "host operand did not survive the strip: $(grep -w process "$NOUNFILE.host")"
    else
      bad "host-scope process noun read GREEN (the exclusion over-stripped)"
    fi
  }
  case_red
fi
rm -f "$NOUNFILE.nm" "$NOUNFILE.own" "$NOUNFILE.host" "$NOUNFILE.log"

# 7. the scrubber kills a composite-literal element WHOLE when its
# wire is the tail line: `Value: cfg.Memory.File, Help: "..."},`
# carries the element's closing brace, and deleting it alone strands
# the opener - Go reads the stranded head as the next element (the
# syntax error that kept the memory capsule red).
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type MemoryConfig struct {
	Enabled bool
	File    string
}

type Config struct {
	Memory MemoryConfig
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func knobs(cfg *Config) []int {
	return []int{
		{Key: "memory.enabled", Label: "enabled", Type: "toggle",
			Value: cfg.Memory.Enabled,
			Help:  "keep me"},
		{Key: "memory.file", Label: "memory file", Type: "text",
			Value: cfg.Memory.File, Help: "applies on restart"},
		{Key: "other.alive", Label: "alive", Type: "text",
			Value: cfg.Other.Fine},
	}
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" memory >/dev/null || bad "scrub pass exited nonzero (memory fixture) - see stderr above"
if [ -s "$TESTDIR/knobs.go" ] \
  && ! grep -q 'Key: "memory.file"' "$TESTDIR/knobs.go" \
  && ! grep -q 'Memory' "$TESTDIR/knobs.go" \
  && grep -q 'Key: "memory.enabled"' "$TESTDIR/knobs.go" \
  && grep -q 'keep me' "$TESTDIR/knobs.go" \
  && grep -q 'other.alive' "$TESTDIR/knobs.go" \
  && ! grep -q 'MemoryConfig' "$TESTDIR/config.go" \
  && ! grep -q 'Memory MemoryConfig' "$TESTDIR/config.go"; then
  ok
else
  bad "scrubber did not kill the wire-tail element whole (or over-killed the live knobs)"
fi
# and what survived must parse as Go - stranded openers fail here loud
for f in "$TESTDIR/config.go" "$TESTDIR/knobs.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
# 8. a return line whose values died with their definitions dies: the
# sectionConfig case copies the module's section into a local and hands
# it back - `return cont, true` names an anchor the deletion removed.
# A literal-only return (`return nil, false` trailing the switch) is
# not a wire and survives.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ContinuousConfig struct {
	Home string
}

type Config struct {
	Continuous ContinuousConfig
}

type Disabled struct {
	Agents []string
}
EOF
cat > "$TESTDIR/sections.go" <<'EOF'
package main

func section(c Config) (any, bool) {
	switch "continuous" {
	case "continuous":
		cont := c.Continuous
		cont.Home = "replaced by the module"
		return cont, true
	}
	return nil, false
}

var _ = Config{}.Disabled
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,sections.go" continuous >/dev/null || bad "scrub pass exited nonzero (continuous fixture) - see stderr above"
if [ -s "$TESTDIR/sections.go" ] \
  && ! grep -q 'Cont' "$TESTDIR/sections.go" \
  && grep -q 'return nil, false' "$TESTDIR/sections.go" \
  && ! grep -q 'ContinuousConfig' "$TESTDIR/config.go"; then
  ok
else
  bad "scrubber kept a return of dead definitions or ate the literal-only return"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/sections.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done

# 9. a short declaration whose last reader died as a wire block strands
# an unused name - Go refuses it. The unread name blanks in place and
# the error path keeps its declaration.
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ContinuousConfig struct {
	Home string
}

type Config struct {
	Continuous ContinuousConfig
}

type Disabled struct {
	Agents []string
}
EOF
cat > "$TESTDIR/known.go" <<'EOF'
package main

import "errors"

type Profile struct {
	Continuous bool
}

func LoadProfile(home, name string) (*Profile, error) {
	_ = home
	_ = name
	return &Profile{Continuous: true}, nil
}

var errRefused = errors.New("refused")

func agentKnown(name string) error {
	p, err := LoadProfile("home", name)
	if err != nil {
		return err
	}
	if !p.Continuous {
		return errRefused
	}
	return nil
}
EOF
scrub "config.go,known.go" continuous >/dev/null || bad "scrub pass exited nonzero (known fixture) - see stderr above"
if grep -q '_, err := LoadProfile' "$TESTDIR/known.go" \
  && ! grep -q 'p.Continuous' "$TESTDIR/known.go"; then
  ok
else
  bad "scrubber did not blank the declaration nobody reads anymore"
fi
if ! gofmt -e "$TESTDIR/known.go" > /dev/null 2>"$TESTDIR/gofmt.err"; then
  bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
else
  ok
fi

# 10. the named-instances strands (card t_4a1ed765):
#   - the composite-typed aggregate field (`Providers
#     map[string]ProviderConfig`) joins the SharedFields class and dies
#     with the capsule - the nightly red the card fixes;
#   - the type constructor and the make() type arg are value-position
#     wires;
#   - a func whose body emptied dies whole and its callers - even in a
#     file the scrub already passed - follow (the file-level carried
#     passes);
#   - a stdlib import whose last reader was the deleted func prunes;
#   - a param named exactly like the module (`provider string`)
#     survives: the bare module name is not a value-killer, only the
#     qualified use is the package wire.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type      string
	ModelName string
}

type Config struct {
	Provider  ProviderConfig `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Server    string         `yaml:"server"`
}
EOF
cat > "$TESTDIR/calls.go" <<'EOF'
package main

func wrap(cfg *Config) {
	knobList(cfg)
	envOverride(cfg)
	keep := cfg.Server
	_ = keep
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

import "sort"

func knobList(cfg *Config) []map[string]any {
	names := make([]string, 0, len(cfg.Providers))
	for n := range cfg.Providers {
		names = append(names, n)
	}
	sort.Strings(names)
	return []map[string]any{{"name": names}}
}

func instances(cfg *Config, raw any) error {
	list := make(map[string]ProviderConfig, 1)
	_ = list
	return nil
}

func envOverride(cfg *Config) {
	if cfg.Provider.Type != "" {
		cfg.Provider.ModelName = "x"
	}
}

func passthrough(provider string) string {
	return provider
}
EOF
if [ -z "$SCRUBPY" ]; then
  SCRUBPY="$(mktemp)"
  awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
fi
# calls.go sits BEFORE knobs.go on purpose: pass 1 scrubs it before the
# funcs die in knobs.go, so only the carried-pass loop cleans its call
# sites.
scrub "config.go,calls.go,knobs.go" provider >/dev/null || bad "scrub pass exited nonzero (instances fixture) - see stderr above"
if ! grep -q 'knobList' "$TESTDIR/calls.go" \
  && ! grep -q 'envOverride' "$TESTDIR/calls.go" \
  && grep -q 'cfg.Server' "$TESTDIR/calls.go" \
  && ! grep -q 'knobList' "$TESTDIR/knobs.go" \
  && ! grep -q 'envOverride' "$TESTDIR/knobs.go" \
  && ! grep -q '"sort"' "$TESTDIR/knobs.go" \
  && grep -q 'return nil' "$TESTDIR/knobs.go" \
  && grep -q 'passthrough' "$TESTDIR/knobs.go" \
  && grep -q 'return provider' "$TESTDIR/knobs.go" \
  && ! grep -q 'ProviderConfig' "$TESTDIR/config.go" \
  && ! grep -q 'Providers' "$TESTDIR/config.go" \
  && grep -q 'Server' "$TESTDIR/config.go"; then
  ok
else
  bad "scrubber missed a named-instances strand (composite field, value use, emptied func, carried call site, stdlib import, bare module param)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/calls.go" "$TESTDIR/knobs.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 11. the comment-reader strand (card t_be5a81a2): the module's case
# body wires through multi-name locals (`host, key, model := slotWire(c)`)
# whose only consumer dies as a wire (the literal headed `return
# slot.Config{`). The comments above the case carry the bare neighbor
# words as prose - reading those prose sightings as readers false-keeps
# `host` and `model`, and the strand compiles red (declared and not
# used, the nightly red the card fixes). A comment is not a reader.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type SlotConfig struct {
	Mode string
}

type Config struct {
	Slot SlotConfig `yaml:"slot"`
}
EOF
cat > "$TESTDIR/sections.go" <<'EOF'
package main

var _ = Config{}.Slot

func slotSections(c Config) (any, bool) {
	switch "slot" {
	case "slot":
		// mode/policy are the user's knobs; host and
		// model are wiring - the decision model rides
		// the provider settings slot.
		host, key, model := slotWire(c)
		return slot.Config{
			Mode:     c.Slot.Mode,
			HTTPHost: host,
			APIKey:   key,
			Model:    model,
		}, true
	}
	return nil, false
}

func slotWire(c Config) (string, string, string) {
	return "default-host", "default-key", "default-model"
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,sections.go" slot >/dev/null || bad "scrub pass exited nonzero (slot fixture) - see stderr above"
if [ -s "$TESTDIR/sections.go" ] \
  && ! grep -q 'slotWire(c)' "$TESTDIR/sections.go" \
  && grep -q 'func slotWire' "$TESTDIR/sections.go" \
  && grep -q 'return nil, false' "$TESTDIR/sections.go" \
  && ! grep -q 'SlotConfig' "$TESTDIR/config.go"; then
  ok
else
  bad "scrubber kept a declaration whose reader died (or ate slotWire / the literal-only return): $(cat "$TESTDIR/sections.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/sections.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 12. the cascading-anchor strand (card t_91ad517a): every := LHS of a
# dying line is filed as dead vocabulary, and the value rule then kills
# any line whose bare words all name the dead - a live helper's
# parameter declaration is such a word. The dying capsule family must
# never anchor a maximally-common letter: its cascading assignment
# carries a SEMANTIC local name (distinct), not `n`, or the live helper
# that shares the letter dies in the same strip while its call sites
# stay - the undefined-symbol red that burned the provider proof.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type      string
	Host      string
	APIKey    string
}

type Config struct {
	Provider  ProviderConfig            `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Server    string                    `yaml:"server"`
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func knobs(cfg *Config) []any {
	return []any{
		{Key: "server.port", Label: "port", Type: "number",
			Min: ptrF(1), Step: ptrF(1)},
		{Key: "server.bind", Label: "bind", Type: "text",
			Value: cfg.Server},
	}
}

func ptrF(n float64) *float64 { return &n }

func applyInstances(cfg *Config) error {
	inst := ProviderConfig{}
	inst.Host = "h"
	inherited, distinct := renameOff(cfg, inst.Host)
	if distinct == 0 {
		return nil
	}
	inst.APIKey = inherited
	cfg.Providers = map[string]ProviderConfig{"x": inst}
	return nil
}

func renameOff(cfg *Config, want string) (string, int) {
	for name, inst := range cfg.Providers {
		if inst.Host != want {
			continue
		}
		return inst.APIKey, 1
	}
	return "", 0
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" provider >/dev/null || bad "scrub pass exited nonzero - see stderr above"
if grep -q 'func ptrF' "$TESTDIR/knobs.go" \
  && grep -q 'Min: ptrF(1)' "$TESTDIR/knobs.go" \
  && ! grep -q 'ProviderConfig' "$TESTDIR/knobs.go" \
  && ! grep -q 'cfg.Providers' "$TESTDIR/knobs.go"; then
  ok
else
  bad "scrubber killed the live helper through the dying family's anchored parameter name (or kept capsule vocabulary)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/knobs.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 13. the teeth of 12 (gate law: a deliberately-broken shape stays red).
# The same fixture with the BROKEN shape restored - the one-letter `n`
# back on the dying cascade line - must RED: the anchored letter kills
# the live helper's signature while its call sites survive, exactly the
# undefined-symbol red that burned the provider proof. Without this
# witness, softening the value rule goes silently green.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type      string
	Host      string
	APIKey    string
}

type Config struct {
	Provider  ProviderConfig            `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Server    string                    `yaml:"server"`
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func knobs(cfg *Config) []any {
	return []any{
		{Key: "server.port", Label: "port", Type: "number",
			Min: ptrF(1), Step: ptrF(1)},
		{Key: "server.bind", Label: "bind", Type: "text",
			Value: cfg.Server},
	}
}

func ptrF(n float64) *float64 { return &n }

func applyInstances(cfg *Config) error {
	inst := ProviderConfig{}
	inst.Host = "h"
	inherited, n := renameOff(cfg, inst.Host)
	if n == 0 {
		return nil
	}
	inst.APIKey = inherited
	cfg.Providers = map[string]ProviderConfig{"x": inst}
	return nil
}

func renameOff(cfg *Config, want string) (string, int) {
	for name, inst := range cfg.Providers {
		if inst.Host != want {
			continue
		}
		return inst.APIKey, 1
	}
	return "", 0
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" provider >/dev/null || bad "scrub pass exited nonzero - see stderr above"
if ! grep -q 'func ptrF' "$TESTDIR/knobs.go" \
  && grep -q 'Min: ptrF(1)' "$TESTDIR/knobs.go"; then
  ok
else
  bad "the deliberately-broken n-anchored shape no longer reds - the value rule was softened or the anchor law lost its teeth"
fi
rm -rf "$TESTDIR" "$SCRUBPY"

# 14. the anchor-scope strand (card t_f77dd67d): the := names a dying
# wire line files are FUNCTION-scoped - Go gives a := name the scope of
# its block - while dead_ids is file-wide. An anchor born inside a
# dying capsule func therefore killed a LIVE sibling helper of the
# same file that merely used the same spelling. cmd/omega/settings.go
# died this way: providerInstancesKnob anchored `out`, and settingsArgs
# (a pure argv helper, no capsule wire at all) lost its declaration,
# its append and its `return out` to the value rule - "missing return"
# in the scrubbed tree, provider the only red in the --all rotation.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type string
}

type Config struct {
	Provider  ProviderConfig            `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Server    string                    `yaml:"server"`
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func providerInstancesKnob(cfg *Config) []map[string]any {
	names := make([]string, 0, len(cfg.Providers))
	for n := range cfg.Providers {
		names = append(names, n)
	}
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]any{"name": n})
	}
	return out
}

func settingsArgs(rest []string) []string {
	out := make([]string, 0, len(rest))
	for i := 0; i < len(rest); i++ {
		out = append(out, rest[i])
	}
	return out
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" provider >/dev/null || bad "scrub pass exited nonzero (anchor-scope fixture) - see stderr above"
if ! grep -q 'providerInstancesKnob' "$TESTDIR/knobs.go" \
  && grep -q 'func settingsArgs' "$TESTDIR/knobs.go" \
  && grep -q 'out := make(\[\]string, 0, len(rest))' "$TESTDIR/knobs.go" \
  && grep -q 'return out' "$TESTDIR/knobs.go" \
  && ! grep -q 'Provider' "$TESTDIR/config.go"; then
  ok
else
  bad "an anchored local leaked out of its function and ate the live sibling's declaration/return: $(cat "$TESTDIR/knobs.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/knobs.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 15. the teeth of 14 (gate law: a deliberately-broken shape stays red).
# Scoping the anchor must not neuter it: a local anchored by a dying
# wire line still cascades INSIDE its own function. Here `out` reads
# the anchored `names`, so the whole wired func must die; a scrubber
# that simply stopped anchoring would leave `out` behind reading a
# removed `names` - a build red, not a green proof.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type string
}

type Config struct {
	Provider  ProviderConfig            `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func providerInstancesKnob(cfg *Config) []map[string]any {
	names := make([]string, 0, len(cfg.Providers))
	for n := range cfg.Providers {
		names = append(names, n)
	}
	out := make([]map[string]any, 0, len(names))
	return out
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" provider >/dev/null || bad "scrub pass exited nonzero (anchor-teeth fixture) - see stderr above"
if ! grep -q 'providerInstancesKnob' "$TESTDIR/knobs.go" \
  && ! grep -q '\bnames\b' "$TESTDIR/knobs.go" \
  && ! grep -q '\bout\b' "$TESTDIR/knobs.go"; then
  ok
else
  bad "the anchor stopped cascading inside its own function - a removed wire line stranded a live local: $(cat "$TESTDIR/knobs.go" 2>/dev/null)"
fi
rm -rf "$TESTDIR" "$SCRUBPY"

# 16. the named-instance merge strands (card t_388a2884, the nightly red
# on dev tip adee09ca). The provider merge (245cf0ef) grew host wires no
# scrub rule modelled, and the scrubbed tree refused to compile with all
# eight at once:
#   - `providerSection` RETURNS the capsule's Config, so its own
#     signature is the wire and the declaration dies whole - while its
#     call sites (`return providerSection(c), true`) carry no module
#     word and survived: "undefined: providerSection".
#   - `defaultInstance` / `foldLegacyProviders` are host METHODS whose
#     bodies died reading the capsule's config; the emptied-body rule
#     buried the declarations but every `.name()` call site survived:
#     "type Config has no field or method ...".
#   - the consumer-face interface line `SetConfig(provider.Config)`
#     dies as module wire; the host's `pp.SetConfig(...)` block must
#     die with it or the interface is left with no such method.
#   - TEETH: a consumer face naming NO capsule type is host
#     vocabulary and must SURVIVE (`runTimeoutSetter.SetRunTimeout`,
#     the cron fire cap) - a scrubber that kills every setter method
#     deletes live behavior to make the proof green.
#   - TEETH: the host aggregate `type Config struct` keeps its NAME even
#     when the capsule-typed field under it dies, and so does every live
#     signature carrying it (`func section(c Config)`, `func load(c
#     *Config)`). Killing the struct took the whole live caller with it -
#     the emptied-declaration rule belongs to funcs and interfaces only.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type string
}

type ProviderInstance struct {
	Name string
	Host string
}

type Config struct {
	Provider  ProviderConfig            `yaml:"provider"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Server    string                    `yaml:"server"`
}

func (c Config) defaultInstance() (ProviderInstance, bool) {
	return ProviderInstance{Name: c.Provider.Type, Host: c.Server}, true
}

func (c *Config) foldLegacyProviders() {
	if len(c.Providers) == 0 {
		return
	}
	c.Providers = nil
}
EOF
cat > "$TESTDIR/sections.go" <<'EOF'
package main

func section(c Config) (any, bool) {
	switch "provider" {
	case "provider":
		return providerSection(c), true
	case "server":
		return c.Server, true
	}
	return nil, false
}

func providerSection(c Config) provider.Config {
	primary, _ := c.defaultInstance()
	return provider.Config{Type: primary.Name}
}
EOF
cat > "$TESTDIR/settings.go" <<'EOF'
package main

type runTimeoutSetter interface {
	SetRunTimeout(d int)
}

type providerConfigSetter interface {
	SetConfig(provider.Config)
}

func hotApply(cfg Config) {
	if pp, ok := lookup("provider").(providerConfigSetter); ok {
		pp.SetConfig(providerSection(cfg))
	}
	if rt, ok := lookup("cron").(runTimeoutSetter); ok {
		rt.SetRunTimeout(cfg.Server)
	}
}

func load(c *Config) *Config {
	next := *c
	next.foldLegacyProviders()
	primary, _ := c.defaultInstance()
	_ = primary
	return &next
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,sections.go,settings.go" provider >/dev/null || bad "scrub pass exited nonzero (named-instance fixture) - see stderr above"
if ! grep -q 'providerSection' "$TESTDIR/sections.go" \
  && ! grep -q 'case "provider"' "$TESTDIR/sections.go" \
  && ! grep -q 'defaultInstance\|foldLegacyProviders' "$TESTDIR/config.go" \
  && ! grep -q 'foldLegacyProviders()' "$TESTDIR/settings.go" \
  && ! grep -q '\.defaultInstance()' "$TESTDIR/settings.go" \
  && ! grep -q 'pp.SetConfig' "$TESTDIR/settings.go" \
  && grep -q 'SetRunTimeout(d int)' "$TESTDIR/settings.go" \
  && grep -q 'rt.SetRunTimeout(cfg.Server)' "$TESTDIR/settings.go" \
  && grep -q 'type Config struct' "$TESTDIR/config.go" \
  && grep -q 'func section(c Config)' "$TESTDIR/sections.go" \
  && grep -q 'func load(c \*Config)' "$TESTDIR/settings.go"; then
  ok
else
  bad "the named-instance strands survived or a live consumer face was eaten: $(cat "$TESTDIR/sections.go" "$TESTDIR/settings.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/sections.go" "$TESTDIR/settings.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 17. the fixture-vocabulary strand (card t_388a2884): a `_test.go`
# double is not host vocabulary. The provider double's field is typed
# `provider.Config`, so the seed collected its NAME file-wide; the cron
# double happened to carry a field of the same name, its method body
# died as a "wire", the emptied-body rule buried the live face name
# SetRunTimeout, and the carried pass deleted the HOST interface method
# in settings.go - "rt.SetRunTimeout undefined (type runTimeoutSetter
# has no field or method SetRunTimeout)". A double's names stay in the
# double.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type string
}

type Config struct {
	Provider ProviderConfig `yaml:"provider"`
}
EOF
cat > "$TESTDIR/settings.go" <<'EOF'
package main

type runTimeoutSetter interface {
	SetRunTimeout(d int)
}

func pushRunTimeout(cfg Config) {
	if rt, ok := lookup("cron").(runTimeoutSetter); ok {
		rt.SetRunTimeout(5)
	}
}
EOF
cat > "$TESTDIR/settings_test.go" <<'EOF'
package main

type recordingProviderConfig struct {
	got    provider.Config
	pushed bool
}

func (r *recordingProviderConfig) SetConfig(c provider.Config) { r.got, r.pushed = c, true }

type recordingRunTimeout struct {
	got    int
	pushed bool
}

func (rr *recordingRunTimeout) SetRunTimeout(d int) {
	rr.got, rr.pushed = d, true
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,settings.go,settings_test.go" provider >/dev/null || bad "scrub pass exited nonzero (fixture-vocabulary fixture) - see stderr above"
if grep -q 'SetRunTimeout(d int)' "$TESTDIR/settings.go" \
  && grep -q 'rt.SetRunTimeout(5)' "$TESTDIR/settings.go"; then
  ok
else
  bad "a test double's field name leaked into the host vocabulary and buried a live consumer face: $(cat "$TESTDIR/settings.go" 2>/dev/null)"
fi
rm -rf "$TESTDIR" "$SCRUBPY"

# 18. the write-only local strand (card t_388a2884): applyEnv's
# `overridden` flag is only ever ASSIGNED (`overridden = true` inside
# three env branches); its one READER is the folded primary's
# setDefaultInstance push, which dies as a wire. Go refuses a local that
# is declared and never read, so the flag's declaration and its write
# sites - with the branches they headed - must go in the same cascade.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Type string
}

type ProviderInstance struct {
	Type string
}

type Config struct {
	Provider ProviderConfig `yaml:"provider"`
}

func (c Config) defaultInstance() (ProviderInstance, bool) {
	return ProviderInstance{Type: c.Provider.Type}, true
}

func (c *Config) setDefaultInstance(inst ProviderInstance) {
	c.Provider.Type = inst.Type
}
EOF
cat > "$TESTDIR/env.go" <<'EOF'
package main

import "os"

func applyEnv(cfg *Config) {
	primary, _ := cfg.defaultInstance()
	envProvider := primary
	overridden := false
	if v := os.Getenv("OMEGA_PROVIDER"); v != "" {
		envProvider.Type = v
		overridden = true
	}
	if overridden {
		cfg.setDefaultInstance(envProvider)
	}
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,env.go" provider >/dev/null || bad "scrub pass exited nonzero (write-only fixture) - see stderr above"
if ! grep -q 'overridden' "$TESTDIR/env.go" \
  && ! grep -q 'envProvider' "$TESTDIR/env.go" \
  && ! grep -q '\bprimary\b' "$TESTDIR/env.go" \
  && ! grep -q 'OMEGA_PROVIDER' "$TESTDIR/env.go"; then
  ok
else
  bad "a write-only local outlived its reader (declared and not used): $(cat "$TESTDIR/env.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/env.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 19. an emptied host STRUCT keeps its name (the teeth of 16's class,
# card t_388a2884). The capsule-typed field under `type Config struct`
# dies as module vocabulary; the struct itself is host vocabulary and an
# empty struct body is legal Go. The emptied-declaration rule is for a
# nil-bodied func ("missing return") and a hollow interface (an empty
# `interface {}` any value satisfies) - applied to a struct it deletes
# the aggregate name, and every live signature carrying it follows.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type MemoryConfig struct {
	Enabled bool
}

type Config struct {
	Memory MemoryConfig
}
EOF
cat > "$TESTDIR/knobs.go" <<'EOF'
package main

func knobs(cfg *Config) []int {
	_ = cfg
	return nil
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,knobs.go" memory >/dev/null || bad "scrub pass exited nonzero (emptied-struct fixture) - see stderr above"
if ! grep -q 'MemoryConfig' "$TESTDIR/config.go" \
  && grep -q 'type Config struct' "$TESTDIR/config.go"; then
  ok
else
  bad "the emptied host struct lost its name: $(cat "$TESTDIR/config.go" 2>/dev/null)"
fi
# the live caller survives whole (the aggregate kept its name); a chunk
# that empties out with its dead field accesses may also leave - never a
# stranded signature, which would not compile.
if grep -q 'func knobs(cfg \*Config)' "$TESTDIR/knobs.go"; then
  ok
else
  bad "the emptied host struct pulled a live caller apart: $(cat "$TESTDIR/knobs.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/knobs.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 20. the method-name strand (this capsule's native sink): a shell type
# whose method body speaks the capsule is a genuine wire, so the method
# declaration dies whole - but a Go method name lives in its RECEIVER's
# method set, never in package scope. Filing it as package vocabulary
# made the value rule read the host interface's same-named method
# DECLARATION as a use, emptied the interface, then the field typed by
# it, then the funcs taking it - and the consumer that hands one back
# lost its terminating statement ("missing return", a position in the
# scrubbed copy that names no source line).
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/native.go" <<'EOF'
package main

import "example.com/x/harness/notify"

type toastSink interface {
	SendToast(id, title string) error
}

type wailsSink struct {
	svc *notify.Service
}

func (s wailsSink) SendToast(id, title string) error {
	return s.svc.Send(notify.Options{ID: id, Title: title})
}

type consumer struct {
	sink toastSink
}

func (c *consumer) run() bool {
	return pump(c.sink)
}

func pump(sink toastSink) bool {
	_ = sink.SendToast("1", "t")
	return true
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "native.go" notify >/dev/null || bad "scrub pass exited nonzero (method-name fixture) - see stderr above"
if ! grep -q 'func (s wailsSink) SendToast' "$TESTDIR/native.go" \
  && ! grep -q 'notify\.' "$TESTDIR/native.go" \
  && grep -q 'SendToast(id, title string) error' "$TESTDIR/native.go" \
  && grep -q 'sink toastSink' "$TESTDIR/native.go" \
  && grep -q 'func pump(sink toastSink) bool' "$TESTDIR/native.go" \
  && grep -q 'return pump(c.sink)' "$TESTDIR/native.go" \
  && grep -q 'return true' "$TESTDIR/native.go"; then
  ok
else
  bad "a removed METHOD's name read as package vocabulary and ate the host interface, its field, its consumers and a terminating return: $(cat "$TESTDIR/native.go" 2>/dev/null)"
fi
# TEETH: the method sighting is still the wire. `sink.SendToast(...)` calls
# the same-named method on ANOTHER type, but a `.name` site whose method
# died is a selector - leaving it behind compiles and proves nothing, so
# the dot site must go with the declaration.
if grep -q '\.SendToast(' "$TESTDIR/native.go"; then
  bad "the removed method's selector call site survived - dead_members lost its teeth"
else
  ok
fi
if ! gofmt -e "$TESTDIR/native.go" > /dev/null 2>"$TESTDIR/gofmt.err"; then
  bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
else
  ok
fi
rm -rf "$TESTDIR" "$SCRUBPY"

# 21. the case-ARM strand (the provider proof, the nightly red): a switch
# whose case GUARDS read the module's config is module routing. Killing
# the guard line alone left the arm's statements behind - one of them
# (`inst.Name = "default"`) carries no module word, so it survived as a
# bare statement inside the switch and the scrubbed tree refused to
# parse. The arm dies with its guard, the armless switch dies with it,
# and the dead function takes its call sites.
# TEETH: an always-empty arm is not an orphan. `case c >= 'a' ...:`
# falling through to `default:` sits next to a label by construction;
# adjacency alone must never kill it, even when orphaned prose above
# entered the chunk.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Serving   string
	Instances []ProviderInstance
}

type ProviderInstance struct {
	Name string
	Host string
}

type Config struct {
	Provider ProviderConfig
}
EOF
cat > "$TESTDIR/serving.go" <<'EOF'
package main

func (c *Config) setServing(inst ProviderInstance) {
	switch {
	case inst.Name != "" && c.Provider.instanceIndex(inst.Name) >= 0:
		c.Provider.Serving = inst.Name
	case c.Provider.Serving == "":
		c.Provider.Serving = "default"
		inst.Name = "default"
	default:
		inst.Name = c.Provider.Serving
	}
	c.Provider.setInstance(inst)
}

// provider names are free rows the operator picks: the charset check is
// host vocabulary and must survive the scrub.
func validName(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,serving.go" provider >/dev/null || bad "scrub pass exited nonzero (case-arm fixture) - see stderr above"
if [ -s "$TESTDIR/serving.go" ] \
  && [ -s "$TESTDIR/config.go" ] \
  && ! grep -q 'inst.Name = "default"' "$TESTDIR/serving.go" \
  && ! grep -q 'c.Provider' "$TESTDIR/serving.go"; then
  ok
else
  bad "a dying case guard stranded its arm's statements: $(cat "$TESTDIR/serving.go" 2>/dev/null)"
fi
if grep -q "case c >= 'a' && c <= 'z', c == '-', c == '_':" "$TESTDIR/serving.go" \
  && grep -q 'c := name\[i\]' "$TESTDIR/serving.go"; then
  ok
else
  bad "the arm rule ate a live always-empty case (adjacency read as a wire): $(cat "$TESTDIR/serving.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/serving.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 22. the body-death arm strand (the `web` purity red at the dev tip): an
# arm whose ONLY module wire is its return. The scrub deletes the return
# correctly, but the arm survives holding the local declaration that fed
# it - and the source had already blanked the other half (`serving, _ :=`),
# so the unread-name cleanup rewrote the line to `_, _ := ...`. A short
# declaration whose every left-hand name is blank declares no new
# variable: the scrubbed arm did not compile. A blank in the SOURCE is not
# a name, so the declaration dies whole with its reader, the emptied arm
# dies with its head (the dying-guard rule's twin, reached from the body's
# end), and the live sibling arm keeps the switch.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type WebConfig struct {
	APIKey  string
	BaseURL string
}

type Serving struct {
	Host string
}

type Config struct {
	Web    WebConfig `yaml:"web"`
	Server string    `yaml:"server"`
}
EOF
cat > "$TESTDIR/sections.go" <<'EOF'
package main

func section(c Config) (any, bool) {
	switch "web" {
	case "web":
		serving, _ := c.servingInstance()
		return web.Config{APIKey: "key", BaseURL: c.Web.BaseURL + serving.Host}, true
	case "skills":
		return skillsSection(c), true
	}
	return nil, false
}

func skillsSection(c Config) any {
	return c.Server
}

func (c Config) servingInstance() (Serving, bool) {
	return Serving{Host: "host"}, true
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,sections.go" web >/dev/null || bad "scrub pass exited nonzero (body-death arm fixture) - see stderr above"
if [ -s "$TESTDIR/sections.go" ] \
  && ! grep -q '_, _ :=' "$TESTDIR/sections.go" \
  && ! grep -q 'case "web"' "$TESTDIR/sections.go" \
  && ! grep -q 'serving, _ :=' "$TESTDIR/sections.go" \
  && grep -q 'case "skills"' "$TESTDIR/sections.go" \
  && grep -q 'func (c Config) servingInstance' "$TESTDIR/sections.go"; then
  ok
else
  bad "an arm that died by its body left an all-blank := or a bare module-named case head: $(cat "$TESTDIR/sections.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/sections.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

# 23. the stranded sentinel guard (the provider purity red at dev 1498d683):
# a wire line `inst, ok := cfg.servingInstance()` dies at the plain wire
# kill, but `ok` is reserved and never deadened - so the guard `if !ok {`
# below it survives with no binding and the scrubbed tree refuses to
# compile. The dying line's sentinel guard dies with its block; an
# unrelated `if v, ok := live(); ok {` keeps every line.
TESTDIR="$(mktemp -d)"
cat > "$TESTDIR/config.go" <<'EOF'
package main

type ProviderConfig struct {
	Serving string
}

type ProviderInstance struct {
	Name string
}

type Config struct {
	Provider ProviderConfig
}

func (c Config) servingInstance() (ProviderInstance, bool) {
	return ProviderInstance{Name: c.Provider.Serving}, c.Provider.Serving != ""
}
EOF
cat > "$TESTDIR/check.go" <<'EOF'
package main

func check(cfg Config) bool {
	inst, ok := cfg.servingInstance()
	if !ok {
		return false
	}
	return true
}

func live() (int, bool) {
	return 7, true
}

func sibling() int {
	if v, ok := live(); ok {
		return v
	}
	return 0
}
EOF
SCRUBPY="$(mktemp)"
awk '/^cat > "\$TMP\/scrub.py"/{f=1;next} /^PYEOF$/{f=0} f' "$PURITY" > "$SCRUBPY"
scrub "config.go,check.go" provider >/dev/null || bad "scrub pass exited nonzero (sentinel guard fixture) - see stderr above"
if [ -s "$TESTDIR/check.go" ] \
  && ! grep -q 'if !ok' "$TESTDIR/check.go" \
  && ! grep -q 'return false' "$TESTDIR/check.go" \
  && ! grep -q 'servingInstance' "$TESTDIR/check.go" \
  && grep -q 'return true' "$TESTDIR/check.go" \
  && grep -q 'if v, ok := live(); ok {' "$TESTDIR/check.go"; then
  ok
else
  bad "a dying wire line stranded its if !ok guard (or ate the live sibling): $(cat "$TESTDIR/check.go" 2>/dev/null)"
fi
for f in "$TESTDIR/config.go" "$TESTDIR/check.go"; do
  if ! gofmt -e "$f" > /dev/null 2>"$TESTDIR/gofmt.err"; then
    bad "scrubbed fixture does not parse: $(cat "$TESTDIR/gofmt.err")"
  else
    ok
  fi
done
rm -rf "$TESTDIR" "$SCRUBPY"

if [ "$fail" -gt 0 ]; then
  echo "nm-purity_test: $pass ok, $fail FAIL" >&2
  exit 1
fi
echo "nm-purity_test: $pass ok, 0 fail"
exit 0