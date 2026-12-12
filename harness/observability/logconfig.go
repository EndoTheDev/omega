package observability

type Config struct {
	Enabled bool   `yaml:"enabled"`
	File    string `yaml:"file"`
	// Home is the omega home the panel's approval lane reads the verdict trail from. The
	// trust capsule owns that file; nothing here writes it.
	Home string `yaml:"-"`
}

func Default() Config {
	return Config{Enabled: true, File: ""}
}
