package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestACPSettingsPersistWithoutTouchingAPISettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Chdir(dir)
	InvalidateConfigCache()
	t.Cleanup(InvalidateConfigCache)

	cfg := GetConfig()
	if err := cfg.UpdateAPISettings(func(settings *APISettings) error {
		settings.Profiles = []APIProfile{{ID: "profile", Name: "Synthetic", Provider: "openai", APIKey: "synthetic-key", Models: []string{"model"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.UpdateACPSettings(func(settings *ACPSettings) error {
		settings.Agents = []ACPAgentConfig{{ID: "agent", Name: "Synthetic ACP", Executable: "codex-acp.exe", Args: []string{"--stdio"}}}
		settings.DefaultAgent = "agent"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	path, err := configFilePath()
	if err != nil {
		t.Fatal(err)
	}
	reopened := &Config{}
	if err := reopened.LoadFromFile(); err != nil {
		t.Fatal(err)
	}
	acp := reopened.ReadACPSettings()
	if acp.DefaultAgent != "agent" || len(acp.Agents) != 1 ||
		acp.Agents[0].ID != "agent" || !reflect.DeepEqual(acp.Agents[0].Args, []string{"--stdio"}) {
		t.Fatalf("ACP settings were not restored: %+v", acp)
	}
	api := reopened.ReadAPISettings()
	if len(api.Profiles) != 1 || api.Profiles[0].APIKey != "synthetic-key" {
		t.Fatalf("ACP save changed API settings: %+v", api)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || filepath.Base(path) != "config.json" {
		t.Fatal("config was not written to the isolated directory")
	}
}
