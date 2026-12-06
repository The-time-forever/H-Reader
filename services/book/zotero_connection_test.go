package book

import (
	"os"
	"path/filepath"
	"testing"

	"hreader/services/config"
)

func isolateLibrarySettings(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Chdir(home)
	config.InvalidateConfigCache()
	t.Cleanup(config.InvalidateConfigCache)
	return home
}

func createZoteroCandidate(t *testing.T, root string) string {
	t.Helper()
	storage := filepath.Join(root, "storage")
	if err := os.MkdirAll(storage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zotero.sqlite"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return storage
}

func TestFindAndConnectZotero(t *testing.T) {
	home := isolateLibrarySettings(t)
	service := &BookService{}
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{}) {
		t.Fatalf("unexpected initial connection: %+v", found)
	}

	defaultRoot := filepath.Join(home, "Zotero")
	createZoteroCandidate(t, defaultRoot)
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: defaultRoot}) {
		t.Fatalf("default location should be offered without activating: %+v", found)
	}

	ordinary := t.TempDir()
	if err := service.selectFolderLibrary(ordinary); err != nil {
		t.Fatal(err)
	}
	customRoot := filepath.Join(home, "Custom Zotero")
	storage := createZoteroCandidate(t, customRoot)
	if path, err := service.ConnectZotero(storage); err != nil || path != customRoot {
		t.Fatalf("connecting via storage: %q, %v", path, err)
	}
	if _, err := service.ConnectZotero(ordinary); err == nil {
		t.Fatal("accepted a folder without a Zotero database")
	}
	config.InvalidateConfigCache()
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: customRoot, Active: true}) {
		t.Fatalf("custom location should take priority and resume after restart: %+v", found)
	}
	if got := service.GetScanDir(); got != ordinary {
		t.Fatalf("folder source was overwritten: %q", got)
	}
	if err := service.UseFolderLibrary(); err != nil {
		t.Fatal(err)
	}
	config.InvalidateConfigCache()
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: customRoot}) {
		t.Fatalf("folder mode should retain the connection for later: %+v", found)
	}
	if err := os.Rename(customRoot, filepath.Join(home, "Moved Zotero")); err != nil {
		t.Fatal(err)
	}
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: defaultRoot, MissingPath: customRoot}) {
		t.Fatalf("missing path should be reported and default offered: %+v", found)
	}
}

func TestLegacyZoteroFolderRemainsAvailable(t *testing.T) {
	home := isolateLibrarySettings(t)
	legacy := filepath.Join(home, "Old Zotero")
	createZoteroCandidate(t, legacy)
	if err := config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) {
		settings.Folder = legacy
	}); err != nil {
		t.Fatal(err)
	}
	config.InvalidateConfigCache()
	service := &BookService{}
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: legacy, Active: true}) {
		t.Fatalf("old selected Zotero root should still open: %+v", found)
	}
	folder := t.TempDir()
	if err := service.selectFolderLibrary(folder); err != nil {
		t.Fatal(err)
	}
	config.InvalidateConfigCache()
	if found := service.FindZoteroLibrary(); found != (ZoteroConnection{Path: legacy}) || service.GetScanDir() != folder {
		t.Fatalf("switching should preserve both library directories: %+v", found)
	}
}
