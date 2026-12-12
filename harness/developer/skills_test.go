package developer

// skills_test.go: the omega-development rule set rides the module's mount and leaves with it.

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// fakeSkills stands in for the skills service: it records the tree the developer capsule
// hands over and the withdrawal its dismount sends.
type fakeSkills struct {
	module    string
	root      fs.FS
	withdrawn []string
	offerErr  error
}

func (f *fakeSkills) ContributeSkills(module string, root fs.FS) error {
	if f.offerErr != nil {
		return f.offerErr
	}
	f.module, f.root = module, root
	return nil
}

func (f *fakeSkills) WithdrawSkills(module string) {
	f.withdrawn = append(f.withdrawn, module)
}

// stubSkillsPlugin provides the seam the developer capsule requires and offers the fake
// on it at mount.
type stubSkillsPlugin struct{ svc *fakeSkills }

func (s stubSkillsPlugin) Name() string       { return "skills" }
func (s stubSkillsPlugin) Provides() []string { return []string{"skills"} }
func (s stubSkillsPlugin) Requires() []string { return nil }
func (s stubSkillsPlugin) MountWithAPI(_ *core.Context, api *agent.ExtensionAPI) error {
	return api.Offer("skills", s.svc)
}

func mountWithSkills(t *testing.T) (*Plugin, *fakeSkills, *agent.Registry, *core.Context) {
	t.Helper()
	svc := &fakeSkills{}
	p := NewPlugin(t.TempDir())
	ctx := &core.Context{}
	reg, err := agent.MountAllAPI([]agent.Plugin{stubSkillsPlugin{svc: svc}, p}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	return p, svc, reg, ctx
}

// TestOmegaDevelopmentSetRidesTheMount pins the set the module offers: the main skill and
// its six parts, each a SKILL.md folder with a frontmatter description, under the module's
// own name.
func TestOmegaDevelopmentSetRidesTheMount(t *testing.T) {
	_, svc, _, _ := mountWithSkills(t)
	if svc.module != "developer" {
		t.Fatalf("contributed under %q, want developer", svc.module)
	}
	if svc.root == nil {
		t.Fatal("no skill tree contributed")
	}

	var names []string
	err := fs.WalkDir(svc.root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || p == "." {
			return err
		}
		raw, rerr := fs.ReadFile(svc.root, path.Join(p, "SKILL.md"))
		if rerr != nil {
			return nil
		}
		// The GitHub windows runner checks out with core.autocrlf, and no .gitattributes
		// rule pins *.md to LF: normalise so the fence check holds on a CRLF checkout.
		body := strings.ReplaceAll(string(raw), "\r\n", "\n")
		if !strings.HasPrefix(body, "---\n") || !strings.Contains(body, "description: ") {
			t.Errorf("%s: no frontmatter description", p)
		}
		names = append(names, d.Name())
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	want := []string{"omega-development", "architecture", "build-and-tests", "modules", "review-and-commits", "style", "web-interface"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("skills = %v, want %v", names, want)
	}
}

// TestOmegaDevelopmentSetLeavesWithTheModule pins the other half of the contract: the
// dismount withdraws the set, so a module that is switched off takes its skills with it.
func TestOmegaDevelopmentSetLeavesWithTheModule(t *testing.T) {
	p, svc, reg, ctx := mountWithSkills(t)
	if svc.module == "" {
		t.Fatal("the set never arrived - the withdrawal would prove nothing")
	}
	if err := agent.DismountAll(reg, ctx); err != nil {
		t.Fatalf("dismount: %v", err)
	}
	if len(svc.withdrawn) != 1 || svc.withdrawn[0] != p.Name() {
		t.Fatalf("withdrawn = %v, want [%s]", svc.withdrawn, p.Name())
	}
}

// TestSkillContributionFailureStopsTheMount pins the required seam: an offer that carries
// no contribution face fails the mount naming the seam, never a silent skip.
func TestSkillContributionFailureStopsTheMount(t *testing.T) {
	ctx := &core.Context{}
	bad := stubSkillsPlugin{svc: &fakeSkills{offerErr: fs.ErrInvalid}}
	if _, err := agent.MountAllAPI([]agent.Plugin{bad, NewPlugin(t.TempDir())}, ctx, nil, nil); err == nil {
		t.Fatal("a refused contribution mounted clean")
	}
}
