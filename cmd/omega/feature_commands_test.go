package main

// feature_commands_test.go: the closing check of the one-tool-command work - every feature
// the app offers has a command on the family's list. The feature list itself is data
// (appFeatures in commandmeta.go) so the later per-agent feature switch and the generated
// skill read one list, and this test is the gate that keeps it true.

import (
	"testing"
)

// featureException is one feature with no command yet: its name, and the reason it waits.
type featureException struct {
	name   string
	reason string
}

// featureExceptions is the two known gaps, and nothing else - each with its reason:
//   web         - web comes later through an mcp server, reached by `omega mcp call`
//   chat search - chat search comes later as a skill that searches the saved chat files with the shell
var featureExceptions = []featureException{
	{name: "web", reason: "web comes later through an mcp server, reached by `omega mcp call`"},
	{name: "chat search", reason: "chat search comes later as a skill that searches the saved chat files with the shell"},
}

// TestEveryFeatureHasACommand reads the feature list and holds every entry to a command on
// the family's list: the built-in records plus the module command names. A feature whose
// command is missing fails here by name, and so does an entry that names a command the
// family does not carry.
func TestEveryFeatureHasACommand(t *testing.T) {
	if len(appFeatures) == 0 {
		t.Fatal("the feature list is empty: the check would pass on nothing")
	}
	for _, f := range appFeatures {
		if f.Command == "" {
			if _, ok := featureExceptionFor(f.Name); !ok {
				t.Errorf("feature %q has no command - give it one, or name it in featureExceptions with its reason", f.Name)
			}
			continue
		}
		if !hasFamilyCommand(f.Command) {
			t.Errorf("feature %q names command %q, which is on neither the built-in records nor the module command names", f.Name, f.Command)
		}
	}
	// The exceptions are exceptions, not orphans: each names a feature on the list, and
	// the list is what the switch and the skill read.
	for _, ex := range featureExceptions {
		if ex.reason == "" {
			t.Errorf("feature exception %q carries no reason", ex.name)
		}
		found := false
		for _, f := range appFeatures {
			if f.Name == ex.name {
				found = true
				if f.Command != "" {
					t.Errorf("feature %q is a named exception but carries command %q", ex.name, f.Command)
				}
				break
			}
		}
		if !found {
			t.Errorf("feature exception %q is not on the feature list", ex.name)
		}
	}
	named := 0
	for _, f := range appFeatures {
		if f.Command == "" {
			named++
		}
	}
	if named != len(featureExceptions) {
		t.Errorf("%d feature(s) carry no command but %d are named exceptions - the two lists disagree", named, len(featureExceptions))
	}
}

// TestTheTwoFeatureExceptionsAreWebAndChatSearch pins the two gaps by name, so an
// exception cannot be renamed into a loophole for a third feature.
func TestTheTwoFeatureExceptionsAreWebAndChatSearch(t *testing.T) {
	if len(featureExceptions) != 2 {
		t.Fatalf("featureExceptions carries %d entries, want the two (web, chat search)", len(featureExceptions))
	}
	want := map[string]bool{"web": true, "chat search": true}
	for _, ex := range featureExceptions {
		if !want[ex.name] {
			t.Errorf("feature exception %q is not one of the two (web, chat search)", ex.name)
		}
		delete(want, ex.name)
	}
	for name := range want {
		t.Errorf("feature exception %q is missing from featureExceptions", name)
	}
}

func featureExceptionFor(name string) (featureException, bool) {
	for _, ex := range featureExceptions {
		if ex.name == name {
			return ex, true
		}
	}
	return featureException{}, false
}

// hasFamilyCommand reports whether name is on the family's command list: the built-in
// records the host dispatches, plus the module command names the capsules register.
func hasFamilyCommand(name string) bool {
	if _, ok := builtinDoc(name); ok {
		return true
	}
	return isModuleCommandName(name)
}
