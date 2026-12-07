package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hreader/services/config"
)

const (
	folderSource = "folder"
	zoteroSource = "zotero"
)

type LibraryList struct {
	Entries         []config.LibraryEntry `json:"entries"`
	LastID          string                `json:"lastId"`
	NeedsOnboarding bool                  `json:"needsOnboarding"`
}

func (a *BookService) GetLibraryList() (LibraryList, error) {
	settings, err := a.librarySettings()
	return LibraryList{
		Entries: settings.Libraries, LastID: settings.LastLibraryID,
		NeedsOnboarding: !settings.Onboarded && settings.LastLibraryID == "",
	}, err
}

func (a *BookService) librarySettings() (config.LibrarySettings, error) {
	cfg := config.GetConfig()
	legacy, err := cfg.ReadLibrarySettings()
	if err != nil || legacy.Libraries != nil {
		return legacy, err
	}

	entries := []config.LibraryEntry{}
	var folderID, zoteroID string
	if legacy.Folder != "" {
		kind := folderSource
		if legacy.Source == "" && a.HasZoteroLibrary(legacy.Folder) {
			kind = zoteroSource
		}
		entry := newLibraryEntry(kind, legacy.Folder)
		entries = append(entries, entry)
		if kind == zoteroSource {
			zoteroID = entry.ID
		} else {
			folderID = entry.ID
		}
	}
	if legacy.ZoteroDir != "" {
		if index := libraryIndex(entries, zoteroSource, legacy.ZoteroDir); index >= 0 {
			zoteroID = entries[index].ID
		} else {
			entry := newLibraryEntry(zoteroSource, legacy.ZoteroDir)
			entries = append(entries, entry)
			zoteroID = entry.ID
		}
	}
	lastID := folderID
	if legacy.Source == zoteroSource || legacy.Source == "" && folderID == "" {
		lastID = zoteroID
	}

	err = cfg.UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
		// Another call may have completed the migration while the old paths were checked.
		if settings.Libraries == nil {
			*settings = config.LibrarySettings{Libraries: entries, LastLibraryID: lastID, Onboarded: len(entries) > 0}
		}
		return nil
	})
	if err != nil {
		return config.LibrarySettings{}, err
	}
	return cfg.ReadLibrarySettings()
}

func (a *BookService) AddLibrary(kind, path string) (config.LibraryEntry, error) {
	if path == "" {
		return config.LibraryEntry{}, errors.New("请选择书库目录")
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return config.LibraryEntry{}, err
	}
	switch kind {
	case "auto":
		if zoteroRoot, zoteroErr := a.resolveZoteroDir(root); zoteroErr == nil {
			root, kind = zoteroRoot, zoteroSource
		} else {
			kind, err = folderSource, checkLibraryFolder(root)
		}
	case folderSource:
		err = checkLibraryFolder(root)
	case zoteroSource:
		root, err = a.resolveZoteroDir(root)
	default:
		err = errors.New("未知的书库类型")
	}
	if err != nil {
		return config.LibraryEntry{}, err
	}
	if _, err := a.librarySettings(); err != nil {
		return config.LibraryEntry{}, err
	}

	entry := newLibraryEntry(kind, root)
	err = config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
		if index := libraryIndex(settings.Libraries, kind, root); index >= 0 {
			entry = settings.Libraries[index]
		} else {
			settings.Libraries = append(settings.Libraries, entry)
		}
		return nil
	})
	return entry, err
}

func (a *BookService) RememberLibrary(id string) error {
	if _, err := a.librarySettings(); err != nil {
		return err
	}
	return config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
		if !slices.ContainsFunc(settings.Libraries, func(entry config.LibraryEntry) bool { return entry.ID == id }) {
			return errors.New("书库记录已移除")
		}
		settings.LastLibraryID = id
		settings.Onboarded = true
		return nil
	})
}

func (a *BookService) RemoveLibrary(id string) error {
	if _, err := a.librarySettings(); err != nil {
		return err
	}
	return config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
		settings.Libraries = slices.DeleteFunc(settings.Libraries, func(entry config.LibraryEntry) bool {
			return entry.ID == id
		})
		if settings.LastLibraryID == id {
			settings.Onboarded = true
			settings.LastLibraryID = ""
		}
		return nil
	})
}

func newLibraryEntry(kind, path string) config.LibraryEntry {
	path = filepath.Clean(path)
	name := filepath.Base(path)
	if name == "." || name == string(filepath.Separator) {
		name = path
	}
	return config.LibraryEntry{ID: uuid.NewString(), Name: name, Kind: kind, Path: path}
}

func libraryIndex(entries []config.LibraryEntry, kind, path string) int {
	path = filepath.Clean(path)
	return slices.IndexFunc(entries, func(entry config.LibraryEntry) bool {
		return entry.Kind == kind && (entry.Path == path || runtime.GOOS == "windows" && strings.EqualFold(entry.Path, path))
	})
}

func checkLibraryFolder(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("无法打开书库目录：%w", err)
	}
	if !info.IsDir() {
		return errors.New("请选择书库文件夹")
	}
	return nil
}
