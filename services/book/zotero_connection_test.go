package book

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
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

func TestLibraryListPreservesUnreadableConfig(t *testing.T) {
	for _, testCase := range []struct{ name, invalid string }{
		{"invalid JSON", `{"default_folder":"papers","api":{"api_key":"synthetic"},}`},
		{"invalid field type", `{"default_folder":"papers","api":"unexpected type"}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			home := isolateLibrarySettings(t)
			dir := home
			switch runtime.GOOS {
			case "windows":
				dir = filepath.Join(home, "hreader")
			case "darwin":
				dir = filepath.Join(home, "Library", "Application Support", "hreader")
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "config.json")
			original := []byte(testCase.invalid)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := (&BookService{}).GetLibraryList(); err == nil {
				t.Fatal("library startup should report the config error")
			}
			if err := config.GetConfig().UpdateAPISettings(func(*config.APISettings) error { return nil }); err == nil {
				t.Fatal("saving API settings must not overwrite the unreadable file")
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, original) {
				t.Fatalf("original config was not preserved: %v", err)
			}
		})
	}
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

func TestSavedLibrariesPersistIndependently(t *testing.T) {
	home := isolateLibrarySettings(t)
	service := &BookService{}
	if err := os.Mkdir(filepath.Join(home, "Papers"), 0700); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(home, "Zotero Backup")
	createZoteroCandidate(t, backup)
	defaultRoot := filepath.Join(home, "Zotero")
	storage := createZoteroCandidate(t, defaultRoot)

	ordinary, err := service.AddLibrary(folderSource, backup)
	if err != nil {
		t.Fatal(err)
	}
	papers, err := service.AddLibrary("auto", filepath.Join(home, "Papers"))
	if err != nil || papers.Kind != folderSource {
		t.Fatalf("adding a PDF folder: %+v, %v", papers, err)
	}
	zotero, err := service.AddLibrary("auto", storage)
	if err != nil || zotero.Path != defaultRoot || zotero.Kind != zoteroSource {
		t.Fatalf("adding Zotero via storage: %+v, %v", zotero, err)
	}
	duplicate, err := service.AddLibrary(zoteroSource, defaultRoot)
	if err != nil || duplicate.ID != zotero.ID {
		t.Fatalf("duplicate record: %+v, %v", duplicate, err)
	}
	if path := service.FindZoteroLibrary(); path != defaultRoot {
		t.Fatalf("saved ordinary folder affected Zotero discovery: %q", path)
	}
	if initial, err := service.GetLibraryList(); err != nil || initial.LastID != "" || !initial.NeedsOnboarding {
		t.Fatalf("adding should not update last opened: %+v, %v", initial, err)
	}
	if err := service.RememberLibrary(zotero.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveLibrary(ordinary.ID); err != nil {
		t.Fatal(err)
	}
	config.InvalidateConfigCache()
	state, err := service.GetLibraryList()
	if err != nil || len(state.Entries) != 2 || state.Entries[0].ID != papers.ID || state.LastID != zotero.ID {
		t.Fatalf("unexpected state after restart: %+v, %v", state, err)
	}
	if _, err := os.Stat(filepath.Join(backup, "zotero.sqlite")); err != nil {
		t.Fatalf("removed record affected its files: %v", err)
	}
	if err := service.RemoveLibrary(zotero.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberLibrary(zotero.ID); err == nil {
		t.Fatal("remembered a removed entry")
	}
	if state, err := service.GetLibraryList(); err != nil || state.LastID != "" || state.NeedsOnboarding {
		t.Fatalf("removing last book should clear the record: %+v, %v", state, err)
	}
}

func TestMigrateSavedLibrarySettings(t *testing.T) {
	for _, source := range []string{folderSource, zoteroSource, ""} {
		t.Run(source, func(t *testing.T) {
			home := isolateLibrarySettings(t)
			folder := filepath.Join(home, "Old Folder")
			zotero := filepath.Join(home, "Old Zotero")
			createZoteroCandidate(t, zotero)
			if source == "" {
				folder = zotero
				zotero = ""
			}
			if err := config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
				settings.Folder, settings.ZoteroDir, settings.Source = folder, zotero, source
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			a := &BookService{}
			state, err := a.GetLibraryList()
			if err != nil {
				t.Fatal(err)
			}
			index, kind, count := 0, folderSource, 2
			switch source {
			case zoteroSource:
				index, kind = 1, zoteroSource
			case "":
				kind, count = zoteroSource, 1
			}
			if len(state.Entries) != count || state.Entries[index].ID != state.LastID || state.Entries[index].Kind != kind || state.NeedsOnboarding {
				t.Fatalf("unexpected migrated state: %+v", state)
			}
			config.InvalidateConfigCache()
			reopened, err := a.GetLibraryList()
			if err != nil || reopened.LastID != state.LastID {
				t.Fatalf("migration should persist once: %+v, %v", reopened, err)
			}
		})
	}
}

func TestOfflineLegacyLibraryTypeResolvesAfterReconnect(t *testing.T) {
	for _, kind := range []string{folderSource, zoteroSource} {
		t.Run(kind, func(t *testing.T) {
			home := isolateLibrarySettings(t)
			path := filepath.Join(home, "offline-library")
			if err := config.GetConfig().UpdateLibrarySettings(func(settings *config.LibrarySettings) error {
				settings.Folder = path
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			service := &BookService{}
			state, err := service.GetLibraryList()
			if err != nil || len(state.Entries) != 1 {
				t.Fatalf("expected one migrated library: %+v, %v", state, err)
			}
			entry := state.Entries[0]
			if entry.Kind != pendingSource || entry.ID != state.LastID || entry.Path != path {
				t.Fatalf("expected retained path and unknown type: %+v", state)
			}
			if _, err := service.ResolveLibraryType(entry.ID); err == nil {
				t.Fatal("resolved a still unavailable folder")
			}
			if kind == zoteroSource {
				createZoteroCandidate(t, path)
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			resolved, err := service.ResolveLibraryType(entry.ID)
			if err != nil || resolved.ID != entry.ID || resolved.Kind != kind {
				t.Fatalf("unexpected resolved record: %+v, %v", resolved, err)
			}
			config.InvalidateConfigCache()
			state, err = service.GetLibraryList()
			if err != nil || len(state.Entries) != 1 || state.LastID != entry.ID || state.Entries[0] != resolved {
				t.Fatalf("expected the resolved kind to persist: %+v, %v", state, err)
			}
		})
	}
}
