package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"hreader/services/database"
	"hreader/services/storage"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
)

// Config holds the settings stored in local library settings and portable API profiles.
type Config struct {
	LibrarySettings
	API     *APISettings `json:"api,omitempty"`
	loadErr error
}

type LibrarySettings struct {
	Folder        string         `json:"default_folder,omitempty"`
	ZoteroDir     string         `json:"zotero_dir,omitempty"`
	Source        string         `json:"library_source,omitempty"`
	Libraries     []LibraryEntry `json:"libraries"`
	LastLibraryID string         `json:"last_library_id,omitempty"`
	Onboarded     bool           `json:"library_onboarded,omitempty"`
}

type LibraryEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
}

var (
	globalConfig *Config
	configMutex  sync.Mutex
	dataMutex    sync.Mutex
)

// GetConfig loads and caches the application configuration.
func GetConfig() *Config {
	configMutex.Lock()
	defer configMutex.Unlock()

	if globalConfig != nil {
		return globalConfig
	}

	cfg := &Config{}
	if err := cfg.LoadFromFile(); err == nil {
		globalConfig = cfg
	} else {
		log.Printf("load config: %v", err)
		globalConfig = &Config{loadErr: err}
	}
	return globalConfig
}

// InvalidateConfigCache clears the cached configuration for tests.
func InvalidateConfigCache() {
	configMutex.Lock()
	defer configMutex.Unlock()
	globalConfig = nil
}

const configFileName = "config.json"

func migrationPaths() ([]string, error) {
	paths := legacyConfigPaths()
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		path, err := storage.Path(configFileName)
		if err != nil {
			return nil, err
		}
		paths = append([]string{path}, paths...)
	} else if len(paths) > 1 {
		paths = paths[:1]
	}
	return paths, nil
}

func NeedsMigration() bool {
	paths, err := migrationPaths()
	return err != nil || storage.NeedsMigration(paths)
}

func InitializeStorage() error { return InitializeWithProgress(nil) }

func InitializeWithProgress(report database.Reporter) error {
	paths, err := migrationPaths()
	if err != nil {
		return err
	}
	return storage.Initialize(paths, func(b []byte) (any, any, error) {
		var c Config
		if _, err := c.decode(b); err != nil {
			return nil, nil, err
		}
		if c.API == nil {
			return c.LibrarySettings, nil, nil
		}
		return c.LibrarySettings, c.API, nil
	}, report)
}

func legacyConfigPaths() []string {
	var paths []string
	if cwd, err := os.Getwd(); err == nil {
		paths = append(paths, filepath.Join(cwd, configFileName))
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		paths = append(paths, filepath.Join(dir, configFileName))
		contents := filepath.Dir(dir)
		bundle := filepath.Dir(contents)
		if runtime.GOOS == "darwin" && filepath.Ext(bundle) == ".app" &&
			filepath.Base(dir) == "MacOS" && filepath.Base(contents) == "Contents" {
			paths = append(paths, filepath.Join(filepath.Dir(bundle), configFileName))
		}
	}
	return paths
}

// LoadConfig reads an independent configuration from disk.
func LoadConfig() (*Config, error) {
	config := &Config{}
	err := config.LoadFromFile()
	if err != nil {
		return nil, err
	}
	return config, nil
}

func readOptional(dest any, parts ...string) error {
	path, err := storage.Path(parts...)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, dest); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func (c *Config) LoadFromFile() error {
	if err := InitializeStorage(); err != nil {
		return err
	}
	var next Config
	if err := readOptional(&next.LibrarySettings, "config", "settings.json"); err != nil {
		return err
	}
	if err := readOptional(&next.API, "data", "providers.json"); err != nil {
		return err
	}
	if err := trackAPI(next.API, nil); err != nil {
		return err
	}
	*c = next
	return nil
}

func writeSettings(value any, parts ...string) error {
	path, err := storage.Path(parts...)
	if err != nil {
		return err
	}
	return storage.WriteJSON(path, value)
}

func (c *Config) ReadDefaultFolder() string {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	return c.Folder
}

func (c *Config) ReadLibrarySettings() (LibrarySettings, error) {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	return c.copyLibrarySettings(), c.loadErr
}

func (c *Config) copyLibrarySettings() LibrarySettings {
	settings := c.LibrarySettings
	settings.Libraries = slices.Clone(settings.Libraries)
	return settings
}

func (c *Config) SetDefaultFolder(path string) error {
	return c.UpdateLibrarySettings(func(settings *LibrarySettings) error {
		settings.Folder = path
		return nil
	})
}

func (c *Config) UpdateLibrarySettings(update func(*LibrarySettings) error) error {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	if c.loadErr != nil {
		return c.loadErr
	}
	next := *c
	next.LibrarySettings = c.copyLibrarySettings()
	if err := update(&next.LibrarySettings); err != nil {
		return err
	}
	if err := writeSettings(next.LibrarySettings, "config", "settings.json"); err != nil {
		return err
	}
	c.LibrarySettings = next.LibrarySettings
	return nil
}
