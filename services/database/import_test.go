package database

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverImportOnOpen(t *testing.T) {
	for _, committed := range []bool{false, true} {
		root := t.TempDir()
		s := openTest(t, root, true)
		if _, err := s.db.Exec("CREATE TABLE import_receipt(id INTEGER PRIMARY KEY,token TEXT NOT NULL)"); err != nil {
			t.Fatal(err)
		}
		if committed {
			if _, err := s.db.Exec("INSERT INTO import_receipt VALUES(1,'qa')"); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(s.dir, "providers.json")
		fixture(t, path, "new")
		b, _ := json.Marshal(journal{"qa", map[string][]byte{"data/providers.json": []byte("old")}})
		file := filepath.Join(s.dir, journalName)
		fixture(t, file, string(b))
		if err := Close(); err != nil {
			t.Fatal(err)
		}
		openTest(t, root, false)
		got, err := os.ReadFile(path)
		if err != nil || committed && string(got) != "new" || !committed && string(got) != "old" {
			t.Fatal(committed, string(got), err)
		}
		if _, err = os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("recovery journal not cleared")
		}
	}
}
