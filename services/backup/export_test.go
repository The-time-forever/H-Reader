package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"hreader/services/book"
	"hreader/services/config"
	"hreader/services/database"
	"hreader/services/storage"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) (string, []string) {
	t.Helper()
	root := t.TempDir()
	for _, key := range []string{"HOME", "APPDATA", "USERPROFILE", "XDG_CONFIG_HOME"} {
		t.Setenv(key, root)
	}
	t.Chdir(root)
	cfg, err := config.LoadConfig()
	must(t, err)
	t.Cleanup(func() { must(t, database.Close()) })
	must(t, cfg.UpdateAPISettings(func(api *config.APISettings) error {
		api.Profiles = []config.APIProfile{{ID: "synthetic-id", Provider: "custom", BaseURL: "http://127.0.0.1", APIKey: "synthetic-private"}}
		return nil
	}))
	prefs := &config.PreferenceService{}
	_, err = prefs.Initialize(map[string]string{"hreader.pdfReadingMode": "allowed", "theme": "dark"})
	must(t, err)
	var paths []string
	for _, name := range []string{"first", "second", "unrelated", ""} {
		hash := ""
		if name != "" {
			path := filepath.Join(root, name+".pdf")
			paths = append(paths, path)
			must(t, os.WriteFile(path, []byte("source-"+name), 0600))
			var err error
			hash, err = book.CalculateFileHash(path)
			must(t, err)
			must(t, database.SaveProgress(hash, path, 4))
			must(t, database.ChangeRecord(database.Notes, hash, "gone", func([]byte) (any, error) { return map[string]string{"text": "deleted"}, nil }))
			must(t, database.ChangeRecord(database.Notes, hash, "gone", func([]byte) (any, error) { return nil, nil }))
		} else {
			name = "library-private"
		}
		img := "data:image/png;base64,QUJD"
		if name == "unrelated" {
			img = "data:image/png;base64,REVG"
		}
		must(t, (database.Session{ID: name, Book: hash}).Save(map[string]any{"session_id": name, "messages": []any{map[string]any{"content": name, "attachments": []string{img}}}}))
	}
	return root, paths
}

func unpack(t *testing.T, path string) map[string][]byte {
	t.Helper()
	z, err := zip.OpenReader(path)
	must(t, err)
	defer z.Close()
	files := map[string][]byte{}
	for _, f := range z.File {
		if files[f.Name] != nil {
			t.Fatal("duplicate", f.Name)
		}
		r, err := f.Open()
		must(t, err)
		files[f.Name], err = io.ReadAll(r)
		must(t, err)
		must(t, r.Close())
	}
	var sums map[string]checksum
	must(t, json.Unmarshal(files["checksums.json"], &sums))
	if len(sums) != len(files)-1 {
		t.Fatal("checksum count")
	}
	for name, c := range sums {
		data := files[name]
		if data == nil || fmt.Sprintf("%x", sha256.Sum256(data)) != c.SHA256 || int64(len(data)) != c.Size {
			t.Fatal(name)
		}
	}
	return files
}

func TestExportScope(t *testing.T) {
	root, paths := fixture(t)
	for _, tc := range []struct {
		name                    string
		opt                     Options
		books, sessions, assets int
	}{
		{"single", Options{Paths: paths[:1], Providers: true, Preferences: true}, 1, 1, 1},
		{"multi", Options{Paths: []string{paths[0], paths[0], paths[1]}}, 2, 2, 1},
		{"full", Options{Full: true, Providers: true, Preferences: true}, 3, 4, 2},
		{"minimal", Options{Full: true}, 3, 4, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name+".hreader")
			must(t, Export(t.Context(), path, tc.opt, nil))
			files := unpack(t, path)
			var m Manifest
			must(t, json.Unmarshal(files["manifest.json"], &m))
			if m.Counts["books"] != int64(tc.books) || m.Counts["assets"] != int64(tc.assets) || m.Counts["chat_sessions"] != int64(tc.sessions) {
				t.Fatal(m)
			}
			if (tc.name == "full") != (files["data/providers.json"] != nil) {
				t.Fatal("provider scope")
			}
			if tc.name == "minimal" && string(files["config/preferences.json"]) != `{"hreader.pdfReadingMode":"allowed"}` {
				t.Fatal("preference filter")
			}
			if tc.name == "full" {
				if !bytes.Contains(files["data/providers.json"], []byte("synthetic-private")) || !bytes.Contains(files["config/preferences.json"], []byte("dark")) {
					t.Fatal("missing portable configuration")
				}
			} else if bytes.Contains(files["data/snapshot.db"], []byte("synthetic-id")) {
				t.Fatal("provider identity leaked")
			}
			if !tc.opt.Full {
				if len(files) != 3+tc.assets {
					t.Fatal("unexpected entry")
				}
				for name, b := range files {
					for _, secret := range []string{"unrelated", "library-private", "synthetic-private", "source-first", root} {
						if bytes.Contains(b, []byte(secret)) {
							t.Fatal(name, secret)
						}
					}
				}
			}
			dbpath := filepath.Join(t.TempDir(), "snapshot.db")
			must(t, os.WriteFile(dbpath, files["data/snapshot.db"], 0600))
			db, err := sql.Open("sqlite", dbpath)
			must(t, err)
			defer db.Close()
			var n int
			must(t, db.QueryRow("SELECT count(*) FROM record_versions WHERE entity='notes' AND operation='delete'").Scan(&n))
			if n != tc.books {
				t.Fatal("tombstones", n)
			}
			must(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' OR name IN ('sync_peers','devices','settings','change_log')").Scan(&n))
			if n != 0 {
				t.Fatal("private tables")
			}
		})
	}
}

func TestExportFailurePreservesDestination(t *testing.T) {
	root, _ := fixture(t)
	dest := filepath.Join(root, "existing.hreader")
	must(t, os.WriteFile(dest, []byte("original"), 0600))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if Export(ctx, dest, Options{Full: true}, func(stage string, _, _ int64) {
		if stage == "正在写入附件" {
			cancel()
		}
	}) == nil {
		t.Fatal("cancel ignored")
	}
	store, err := storage.Path("data", "assets", "*", "*")
	must(t, err)
	paths, err := filepath.Glob(store)
	must(t, err)
	must(t, os.WriteFile(paths[0], []byte("bad"), 0600))
	if Export(t.Context(), dest, Options{Full: true}, nil) == nil {
		t.Fatal("damaged image accepted")
	}
	if Export(t.Context(), dest, Options{}, nil) == nil {
		t.Fatal("empty selection exported everything")
	}
	b, err := os.ReadFile(dest)
	must(t, err)
	parts, err := filepath.Glob(filepath.Join(root, "*.part"))
	must(t, err)
	if string(b) != "original" || len(parts) != 0 {
		t.Fatal("partial overwrite")
	}
}
