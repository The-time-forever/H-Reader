package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"hreader/services/database"
)

type manifest struct {
	Version int `json:"version"`
}

const version = 2

var migrationMu sync.Mutex

// Initialize publishes the manifest last. An interrupted installation can be
// retried because every previously installed file must match the staged copy.
func Initialize(configPaths []string, split func([]byte) (any, any, error), report database.Reporter) error {
	migrationMu.Lock()
	defer migrationMu.Unlock()
	root, err := Path()
	if err != nil {
		return err
	}
	path := filepath.Join(root, "manifest.json")
	data, err := os.ReadFile(path)
	if err == nil {
		var m manifest
		if err = json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if m.Version == 1 {
			return upgrade(root, path, report)
		}
		if m.Version != version {
			return fmt.Errorf("不支持的存储版本 %d: %s", m.Version, path)
		}
		return database.Open(root, false)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".migration-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	report.Phase("backup", 0, 0)
	m := migration{stage: stage, root: root, report: report}
	if err = m.config(configPaths, split); err != nil {
		return err
	}
	if err = m.reading(filepath.Join(home, ".hreader")); err != nil {
		return err
	}
	if err = m.chats(filepath.Join(root, "chat_store", "scopes")); err != nil {
		return err
	}
	report.Phase("prepare", 0, 0)
	if err = m.install(); err != nil {
		return err
	}
	if err = WriteJSON(path, manifest{1}); err != nil {
		return err
	}
	return upgrade(root, path, report)
}

func upgrade(root, path string, report database.Reporter) error {
	if err := database.OpenWithProgress(root, true, report); err != nil {
		return err
	}
	if err := WriteJSON(path, manifest{version}); err != nil {
		database.Close()
		return err
	}
	return nil
}
