package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSavePreservesConfigThatFailedToLoad(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"invalid JSON", `{"default_folder":"papers",}`},
		{"invalid API settings type", `{"default_folder":"papers","api":"invalid"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("APPDATA", dir)
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			t.Setenv("XDG_CONFIG_HOME", dir)
			t.Chdir(dir)
			InvalidateConfigCache()
			t.Cleanup(InvalidateConfigCache)

			path := filepath.Join(dir, "config.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			original := []byte(tc.content)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}

			cfg := GetConfig()
			if err := cfg.SetDefaultFolder(filepath.Join(dir, "books")); err == nil {
				t.Error("saving the default folder should fail after a config load error")
			}
			if err := cfg.UpdateAPISettings(func(*APISettings) error { return nil }); err == nil {
				t.Error("saving API settings should fail after a config load error")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, original) {
				t.Error("config contents changed after a load error")
			}
		})
	}
}
