package memory

type Config struct {
	Enabled              bool   `yaml:"enabled"`
	UserProfileEnabled   bool   `yaml:"user_profile_enabled"`
	CharLimit            int    `yaml:"char_limit"`
	UserProfileCharLimit int    `yaml:"user_char_limit"`
	File                 string `yaml:"file"`
	UserProfileFile      string `yaml:"user_file"`
	// Home is the omega home and AgentName the folder agent the prompt read belongs to
	// (empty = main, the home root). They carry the live inherit: an agent with no file of
	// its own reads main's at each prompt build.
	Home      string `yaml:"-"`
	AgentName string `yaml:"-"`
}

func Default() Config {
	return Config{
		Enabled:              true,
		UserProfileEnabled:   true,
		CharLimit:            2200,
		UserProfileCharLimit: 2200,
		File:                 "memory.md",
		UserProfileFile:      "user.md",
	}
}
