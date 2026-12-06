package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"hreader/services/config"
)

const (
	folderSource = "folder"
	zoteroSource = "zotero"
)

type ZoteroConnection struct {
	Path        string `json:"path"`
	Active      bool   `json:"active"`
	MissingPath string `json:"missingPath"`
}

func (a *BookService) FindZoteroLibrary() ZoteroConnection {
	settings := config.GetConfig().ReadLibrarySettings()
	connection := ZoteroConnection{}
	if dir := settings.ZoteroDir; dir != "" {
		if a.HasZoteroLibrary(dir) {
			return ZoteroConnection{Path: dir, Active: settings.Source == zoteroSource}
		}
		connection.MissingPath = dir
	}
	if a.HasZoteroLibrary(settings.Folder) {
		connection.Path = settings.Folder
		// Before separate sources were saved, choosing this folder opened Zotero.
		connection.Active = settings.Source == ""
		return connection
	}
	if dir := zoteroConfiguredDataDir(zoteroProfilesRoot()); a.HasZoteroLibrary(dir) {
		connection.Path = dir
		return connection
	}
	if home, err := os.UserHomeDir(); err == nil {
		if dir := filepath.Join(home, "Zotero"); a.HasZoteroLibrary(dir) {
			connection.Path = dir
		}
	}
	return connection
}

func (a *BookService) ChooseZoteroDir() (string, error) {
	path, err := chooseLibraryDir("选择 Zotero 数据目录")
	if err != nil || path == "" {
		return "", err
	}
	return a.resolveZoteroDir(path)
}

func (a *BookService) ConnectZotero(path string) (string, error) {
	root, err := a.resolveZoteroDir(path)
	if err != nil {
		return "", err
	}
	if err := config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) {
		settings.ZoteroDir = root
		settings.Source = zoteroSource
	}); err != nil {
		return "", err
	}
	return root, nil
}

func (a *BookService) UseFolderLibrary() error {
	return a.selectFolderLibrary("")
}

func (a *BookService) selectFolderLibrary(path string) error {
	return config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) {
		if settings.Source == "" && a.HasZoteroLibrary(settings.Folder) {
			settings.ZoteroDir = settings.Folder
		}
		if path != "" {
			settings.Folder = path
		}
		settings.Source = folderSource
	})
}

func (a *BookService) resolveZoteroDir(path string) (string, error) {
	if path != "" {
		root, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		if a.HasZoteroLibrary(root) {
			return root, nil
		}
		if strings.EqualFold(filepath.Base(root), "storage") && a.HasZoteroLibrary(filepath.Dir(root)) {
			return filepath.Dir(root), nil
		}
	}
	return "", errors.New("请选择包含 zotero.sqlite 的 Zotero 数据目录")
}
