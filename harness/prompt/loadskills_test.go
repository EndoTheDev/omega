package prompt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/observability"
	"github.com/EndoTheDev/omega/harness/skills"
)

// TestBuildPromptNoSectioners verifies the prompt builder produces a valid prompt.
func TestBuildPromptNoSectioners(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{})
	if !ok {
		t.Fatal("BuildPrompt returned false")
	}
	if prompt == "" {
		t.Fatal("BuildPrompt returned empty prompt")
	}
	// No sectioner: the posture line alone, then the parts the builder itself seats. No
	// guideline block follows the posture.
	if !strings.HasPrefix(prompt, "You are an AI coding agent with access to tools.\n") {
		t.Errorf("prompt does not open with the posture line:\n%s", prompt)
	}
	if strings.Contains(prompt, "## Guidelines") {
		t.Errorf("a prompt with no sectioner still renders a Guidelines block:\n%s", prompt)
	}
}

// TestBuildPromptWithSkillsSection verifies skills mounted through the skills plugin.
func TestBuildPromptWithSkillsSection(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The file is always SKILL.md and the folder name is the skill name - the frontmatter
	// name is retired, so the prompt must show "my-skill", never "Custom Name".
	content := "---\nname: Custom Name\ndescription: A custom description\n---\n\nBody.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := &core.Context{
		Configs: map[string]any{
			"skills":  skills.Config{Dir: dir},
			"logging": observability.Config{Enabled: false},
		},
	}
	if _, err := agent.MountAllAPI([]agent.Plugin{observability.NewPlugin(), skills.NewPlugin(), NewPlugin()}, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}
	pb, pbOK := ctx.Services().Resolve("prompt").(agent.PromptBuilder)
	if !pbOK {
		t.Fatal("prompt offer missing")
	}
	prompt, ok := pb.BuildPrompt(context.Background(), core.PromptBuildOptions{})
	if !ok {
		t.Fatal("BuildPrompt returned false")
	}
	if !strings.Contains(prompt, "my-skill") {
		t.Error("prompt missing skill name 'my-skill' (folder name is authoritative)")
	}
	if strings.Contains(prompt, "Custom Name") {
		t.Error("prompt shows retired frontmatter name 'Custom Name' - folder name must win")
	}
	if !strings.Contains(prompt, "A custom description") {
		t.Error("prompt missing skill description")
	}
}
