package kanban

type Config struct {
	DBPath string `yaml:"db_path"`
}

func Default() Config {
	return Config{DBPath: "kanban.db"}
}

// DispatchConfig is the kanban.dispatch tool's section, handed to the module under its own key.
// MaxWorkers bounds the workers in flight at once, and MaxTurns bounds one worker's run.
type DispatchConfig struct {
	MaxWorkers int `yaml:"max_workers"`
	MaxTurns   int `yaml:"max_turns"`
}

// Sections is what the host hands the module under its own config key: the store
// path and the dispatch settings. The host fills it from its two config sections.
type Sections struct {
	Store    Config         `yaml:"kanban"`
	Dispatch DispatchConfig `yaml:"dispatch"`
}

// The dispatch defaults: three workers at once, and one worker's run bounded at 100 turns,
// the loop's own default cap.
const (
	DefaultDispatchMaxWorkers = 3
	DefaultDispatchMaxTurns   = 100
)

// DefaultDispatch returns the dispatch section's defaults.
func DefaultDispatch() DispatchConfig {
	return DispatchConfig{MaxWorkers: DefaultDispatchMaxWorkers, MaxTurns: DefaultDispatchMaxTurns}
}

// resolved takes the load's section and fills a zero from the defaults. A 0 cap read from
// the config means the default, never an uncapped worker.
func (c DispatchConfig) resolved() DispatchConfig {
	d := DefaultDispatch()
	if c.MaxWorkers <= 0 {
		c.MaxWorkers = d.MaxWorkers
	}
	if c.MaxTurns <= 0 {
		c.MaxTurns = d.MaxTurns
	}
	return c
}
