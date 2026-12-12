package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// NeedsMigration only probes top-level paths. Slow enumeration and validation
// run after the upgrade window is visible. Surface probe errors in that window.
func NeedsMigration(configPaths []string) bool {
	root, err := Path()
	if err != nil {
		return true
	}
	b, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err == nil {
		var m manifest
		return json.Unmarshal(b, &m) != nil || m.Version != version
	}
	if !errors.Is(err, os.ErrNotExist) {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return true
	}
	paths := []string{filepath.Join(home, ".hreader"), filepath.Join(root, "chat_store", "scopes"), filepath.Join(root, "data", "books"), filepath.Join(root, "data", "library"), filepath.Join(root, "data", "hreader.db")}
	for _, path := range append(paths, configPaths...) {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}
