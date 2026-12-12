package book

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hreader/services/config"
	"hreader/services/database"
)

func writeZoteroProfileFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFindZoteroUsingConfiguredDataDirectory(t *testing.T) {
	home := isolateLibrarySettings(t)
	profileRoot := zoteroProfilesRoot()
	if profileRoot == "" {
		t.Skip("no standard Zotero profile directory for this platform")
	}
	defaultDir := filepath.Join(home, "Zotero")
	customDir := filepath.Join(home, "自定义, Zotero 文库")
	createZoteroCandidate(t, defaultDir)
	createZoteroCandidate(t, customDir)
	profile := "Profiles/example.default"
	writeZoteroProfileFile(t, filepath.Join(profileRoot, "profiles.ini"),
		"\uFEFF[Profile0]\r\nName=default\r\nIsRelative=1\r\nPath="+profile+"\r\nDefault=1\r\n")
	prefs := filepath.Join(profileRoot, filepath.FromSlash(profile), "prefs.js")
	value, err := json.Marshal(customDir)
	if err != nil {
		t.Fatal(err)
	}
	dataDirPref := `user_pref("extensions.zotero.dataDir", ` + string(value) + ");\r\n"
	writeZoteroProfileFile(t, prefs, dataDirPref+`user_pref("extensions.zotero.useDataDir", true);`)

	service := &BookService{}
	if got := service.FindZoteroLibrary(); got != customDir {
		t.Fatalf("custom location should be offered before the default, without activating: %+v", got)
	}
	writeZoteroProfileFile(t, prefs, dataDirPref+`user_pref("extensions.zotero.useDataDir", false);`)
	if got := service.FindZoteroLibrary(); got != defaultDir {
		t.Fatalf("disabled custom location should not override the default: %+v", got)
	}
	writeZoteroProfileFile(t, prefs,
		`user_pref("extensions.zotero.dataDir", "missing");`+"\n"+`user_pref("extensions.zotero.useDataDir", true);`)
	if got := service.FindZoteroLibrary(); got != defaultDir {
		t.Fatalf("an invalid custom location should fall back to the default: %+v", got)
	}
}

func TestZoteroDefaultProfile(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "profiles.ini")
	external := t.TempDir()
	profiles := "[Profile0]\nIsRelative=0\nPath=" + external + "\nDefault=1\n" +
		"[Profile1]\nIsRelative=1\nPath=Profiles/other\n"
	writeZoteroProfileFile(t, file, profiles)
	if got := zoteroDefaultProfile(root); got != external {
		t.Fatalf("profile default should use its absolute path: %q", got)
	}
	writeZoteroProfileFile(t, file, "[InstallA]\nDefault=Profiles/other\n"+profiles)
	if got := zoteroDefaultProfile(root); got != filepath.Join(root, "Profiles", "other") {
		t.Fatalf("installation default should take precedence: %q", got)
	}
	writeZoteroProfileFile(t, file, "[InstallA]\nDefault=Profiles/other\n[InstallB]\nDefault=Profiles/alternate\n"+profiles)
	if got := zoteroDefaultProfile(root); got != "" {
		t.Fatalf("conflicting installation defaults should not be guessed: %q", got)
	}
}

func isolateLibrarySettings(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { database.Close() })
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
