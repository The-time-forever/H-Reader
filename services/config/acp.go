package config

import "slices"

const acpSettingsVersion = 1

// ACPAgentConfig describes a user-installed Agent Client Protocol program.
// It is started with exactly Executable and Args, without a shell.
type ACPAgentConfig struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

// ACPSettings stores external agents and the shared default for new chats.
// An empty DefaultAgent means the built-in H-Reader agent.
type ACPSettings struct {
	Version      int              `json:"version"`
	Agents       []ACPAgentConfig `json:"agents"`
	DefaultAgent string           `json:"default_agent,omitempty"`
}

func (s ACPSettings) Agent(id string) (ACPAgentConfig, bool) {
	for _, agent := range s.Agents {
		if agent.ID == id {
			return agent, true
		}
	}
	return ACPAgentConfig{}, false
}

func (c *Config) ReadACPSettings() ACPSettings {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	return c.copyACPSettings()
}

// UpdateACPSettings writes the whole change before publishing it to readers.
func (c *Config) UpdateACPSettings(update func(*ACPSettings) error) error {
	dataMutex.Lock()
	defer dataMutex.Unlock()

	settings := c.copyACPSettings()
	if err := update(&settings); err != nil {
		return err
	}
	settings.Version = acpSettingsVersion
	next := *c
	next.ACP = &settings
	if err := next.saveToFileLocked(); err != nil {
		return err
	}
	c.ACP = next.ACP
	return nil
}

func (c *Config) copyACPSettings() ACPSettings {
	if c.ACP == nil {
		return ACPSettings{}
	}
	settings := *c.ACP
	settings.Agents = slices.Clone(settings.Agents)
	for i := range settings.Agents {
		settings.Agents[i].Args = slices.Clone(settings.Agents[i].Args)
	}
	return settings
}
