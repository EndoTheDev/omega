package main

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/kanban"
	"github.com/EndoTheDev/omega/harness/skills"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/trust"
)

// The per-subsystem model slots.

// slotConfig builds a config carrying the primary provider.
func slotConfig(slot string) Config {
	cfg := DefaultConfig()
	cfg.Provider.ModelName = "main-model"
	cfg.Provider.setInstance(ProviderInstance{
		Name: LegacyProviderInstance, Type: "ollama", APIKey: "default-key",
	})
	cfg.Provider.setInstance(ProviderInstance{
		Name: "big", Type: "openai", Host: "http://big.internal", APIKey: "big-key",
	})
	cfg.ApprovalsModel = slot
	return cfg
}

// primaryHost is the primary row's endpoint - the wiring a bare slot rides.
func primaryHost(c Config) string {
	inst, _ := c.servingInstance()
	return inst.Host
}

func TestApprovalSlotRoutesInstance(t *testing.T) {
	cfg := slotConfig("big:big-model")
	host, key, model := approvalSlot(cfg)
	if model != "big-model" {
		t.Errorf("model = %q, want big-model", model)
	}
	if host != "http://big.internal" {
		t.Errorf("host = %q, want the instance host", host)
	}
	if key != "big-key" {
		t.Errorf("key = %q, want the instance credential", key)
	}
}

// An instance prefix with no model part names an endpoint and no model.
func TestApprovalSlotInstanceWithoutModelFailsClosed(t *testing.T) {
	cfg := slotConfig("big:")
	host, key, model := approvalSlot(cfg)
	if model != "" {
		t.Errorf("model = %q, want the fail-closed empty model", model)
	}
	if host != "http://big.internal" || key != "big-key" {
		t.Errorf("host/key = %q %q, want the instance wiring", host, key)
	}
}

// A bare slot (and an unconfigured prefix over it) keeps the primary provider wiring.
func TestApprovalSlotBareStays(t *testing.T) {
	cfg := slotConfig("gemma3:27b")
	host, key, model := approvalSlot(cfg)
	if model != "gemma3:27b" || host != primaryHost(cfg) || key != "default-key" {
		t.Errorf("bare slot: %q %q %q (want primary wiring + a bare model)", host, key, model)
	}

	cfg = slotConfig("unknown:m")
	host, key, model = approvalSlot(cfg)
	if model != "unknown:m" || host != primaryHost(cfg) || key != "default-key" {
		t.Errorf("unconfigured prefix: %q %q %q (want primary wiring + a bare model)", host, key, model)
	}
}

// The prefix naming the primary row resolves that row's wiring and the model part.
func TestApprovalSlotPrimaryPrefix(t *testing.T) {
	cfg := slotConfig("default:main-model")
	host, key, model := approvalSlot(cfg)
	if host != primaryHost(cfg) || key != "default-key" || model != "main-model" {
		t.Errorf("primary prefix: %q %q %q", host, key, model)
	}
}

// An empty slot keeps today's fail-closed shape (no model).
func TestApprovalSlotEmpty(t *testing.T) {
	host, key, model := approvalSlot(slotConfig(""))
	if model != "" || host != primaryHost(slotConfig("")) || key != "default-key" {
		t.Errorf("empty slot: %q %q %q", host, key, model)
	}
}

func TestCompactionSectionCarrier(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CompactionModel = "big:big-model"
	got := compactionSection(cfg)
	if got.Model != "big:big-model" {
		t.Errorf("compaction section model = %q, want the top-level slot", got.Model)
	}
	if got.Enabled != cfg.Compaction.Enabled {
		t.Error("compactionSection lost the compaction knobs")
	}
}

// The ConfigSection routes carry the slots.
func TestConfigSectionSlots(t *testing.T) {
	cfg := slotConfig("big:big-model")
	cfg.CompactionModel = "big:big-model"
	cfg.SummarizerModel = "small-model"
	cfg.SkillsModel = "small-model"

	if sec, ok := cfg.ConfigSection("compactor"); !ok {
		t.Fatal("no compactor section")
	} else if cc := sec.(agent.CompactionConfig); cc.Model != "big:big-model" {
		t.Errorf("compactor section model = %q", cc.Model)
	}
	// The guard's slot rides the merged trust section: one route, one Config.
	if sec, ok := cfg.ConfigSection("trust"); !ok {
		t.Fatal("no trust section")
	} else if ac := sec.(trust.Config).Approval; ac.HTTPHost == "" {
		t.Error("the trust section lost the guard's host wiring")
	}
	if _, ok := cfg.ConfigSection("approvals"); ok {
		t.Error("a standalone approvals section still routes - the trust module owns it")
	}
	if sec, ok := cfg.ConfigSection("sessions"); !ok {
		t.Fatal("no sessions section")
	} else if hc := sec.(store.HygieneConfig); hc.SummarizerModel != "small-model" {
		t.Errorf("sessions section summarizer slot = %q", hc.SummarizerModel)
	}
	if sec, ok := cfg.ConfigSection("skills"); !ok {
		t.Fatal("no skills section")
	} else if sc := sec.(skills.Config); sc.CuratorModel != "small-model" {
		t.Errorf("skills section curator slot = %q", sc.CuratorModel)
	}
}

// TestModelSlotResolvesFromConfigFile: a config.yaml carrying only the instances list.
func TestModelSlotResolvesFromConfigFile(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: main-model
  instances:
    - name: default
      type: ollama
    - name: work
      type: openai
      host: http://work-host:9000
      api_key: sk-work
approvals_model: work:big-model
compaction_model: work:sum-model
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	host, key, model := approvalSlot(cfg)
	if host != "http://work-host:9000" || key != "sk-work" || model != "big-model" {
		t.Errorf("approval slot = %q %q %q, want the work row + big-model", host, key, model)
	}
	if got := compactionSection(cfg).Model; got != "work:sum-model" {
		t.Errorf("compaction slot = %q, want the persisted slot", got)
	}
}

// TestKanbanSectionCarriesDispatchSettings proves the host hands the module its dispatch
// settings under the module's own key, so the mount reads the operator's values.
func TestKanbanSectionCarriesDispatchSettings(t *testing.T) {
	cfg := slotConfig("big:big-model")
	cfg.Dispatch.MaxWorkers = 2
	cfg.Dispatch.MaxTurns = 40
	sec, ok := cfg.ConfigSection("kanban")
	if !ok {
		t.Fatal("no kanban section")
	}
	s, ok := sec.(kanban.Sections)
	if !ok {
		t.Fatalf("kanban section type = %T, want kanban.Sections", sec)
	}
	if s.Dispatch.MaxWorkers != 2 || s.Dispatch.MaxTurns != 40 {
		t.Errorf("dispatch section = %+v, want the operator's 2 workers and 40 turns", s.Dispatch)
	}
	if s.Store.DBPath != cfg.Kanban.DBPath {
		t.Errorf("kanban section store path = %q, want %q", s.Store.DBPath, cfg.Kanban.DBPath)
	}
}

// TestKanbanSectionOnAFreshConfigKeepsTheDefaults proves the absent-key path: a config with
// no dispatch settings in its file still answers the defaults, never a zero cap.
func TestKanbanSectionOnAFreshConfigKeepsTheDefaults(t *testing.T) {
	cfg := DefaultConfig()
	sec, ok := cfg.ConfigSection("kanban")
	if !ok {
		t.Fatal("no kanban section")
	}
	s := sec.(kanban.Sections)
	if s.Dispatch.MaxWorkers != kanban.DefaultDispatchMaxWorkers || s.Dispatch.MaxTurns != kanban.DefaultDispatchMaxTurns {
		t.Errorf("fresh config dispatch = %+v, want the defaults", s.Dispatch)
	}
}
