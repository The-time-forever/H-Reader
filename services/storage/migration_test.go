package storage_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hreader/services/book"
	"hreader/services/chat"
	"hreader/services/config"
	"hreader/services/database"
	"hreader/services/storage"
)

func isolated(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Cleanup(func() { database.Close() })
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(k, home)
	}
	t.Chdir(home)
	root, err := storage.Path()
	if err != nil || !strings.HasPrefix(root, home+string(os.PathSeparator)) {
		t.Fatal(root, err)
	}
	return home, root
}

func put(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpgradeAndReopen(t *testing.T) {
	home, root := isolated(t)
	pdf := filepath.Join(home, "old.pdf")
	put(t, pdf, "synthetic content")
	hash, err := book.CalculateFileHash(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(pdf); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(home, ".hreader")
	scope := filepath.Join(root, "chat_store", "scopes")
	dest := filepath.Join(root, "data", "books", hash)
	const id = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	put(t, filepath.Join(home, "config.json"), `{"default_folder":"/local","api_key":"synthetic","provider":"aliyun"}`)
	put(t, filepath.Join(old, "reading_progress.json"), fmt.Sprintf(`{"%s":{"book_hash":"%s","book_path":"/local/old.pdf","page":9,"updated_at":"2026-01-01T00:00:00Z"}}`, hash, hash))
	put(t, filepath.Join(old, "notes_"+hash+".json"), `{"version":1,"notes":[{"id":"n","text":"saved"}]}`)
	put(t, filepath.Join(old, "annotations_"+hash+".json"), `[{"id":"a","sessionId":"s_1"}]`)
	put(t, filepath.Join(old, "highlights_"+hash+".json"), `{"version":1,"highlights":[{"id":"h"}]}`)
	for _, dir := range []string{"library", filepath.Join("books", hash)} {
		put(t, filepath.Join(scope, dir, "sessions_index.json"), `{"sessions":[{"session_id":"s_1","book_path":"/local/old.pdf"}]}`)
		put(t, filepath.Join(scope, dir, "sessions", "s_1.json"), `{"session_id":"s_1","book_path":"/local/old.pdf","messages":[]}`)
	}
	put(t, filepath.Join(scope, "books", hash, "inline_sessions", id+".json"), `{"version":1,"id":"`+id+`","anchor":{"pageNum":1},"messages":[]}`)
	if err = config.InitializeStorage(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(root, "data", "providers.json")), "synthetic") || strings.Contains(read(t, filepath.Join(root, "config", "settings.json")), "synthetic") {
		t.Fatal("provider separation")
	}
	for _, p := range []string{"metadata.json", "progress.json", "chat/index.json", "chat/sessions/s_1.json"} {
		if strings.Contains(read(t, filepath.Join(dest, p)), "/local") {
			t.Fatal(p)
		}
	}
	read(t, filepath.Join(root, "data", "library", "chat", "sessions", "s_1.json"))
	pdf = filepath.Join(home, "moved.pdf")
	put(t, pdf, "synthetic content")
	bs := &book.BookService{}
	if bs.GetReadingProgress(pdf) != 9 {
		t.Fatal("progress not restored")
	}
	notes, err := (&book.NoteService{}).GetNotes(pdf)
	if err != nil || len(notes) != 1 || notes[0].ID != "n" {
		t.Fatal(notes, err)
	}
	pins, err := (&book.AnnotationService{}).GetAnnotations(pdf)
	if err != nil || len(pins) != 1 || pins[0].SessionID != "s_1" {
		t.Fatal(pins, err)
	}
	highlights, err := (&book.HighlightService{}).GetHighlights(pdf)
	if err != nil || len(highlights) != 1 || highlights[0].ID != "h" {
		t.Fatal(highlights, err)
	}
	config.InvalidateConfigCache()
	t.Cleanup(config.InvalidateConfigCache)
	service := chat.NewChatService()
	if _, err = service.LoadInlineConversation(pdf, id); err != nil {
		t.Fatal(err)
	}
	if err = service.DeleteInlineConversation(pdf, id); err != nil {
		t.Fatal(err)
	}
	if err = bs.SaveReadingProgress(pdf, 12); err != nil {
		t.Fatal(err)
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	if err = config.InitializeStorage(); err != nil {
		t.Fatal(err)
	}
	if bs.GetReadingProgress(pdf) != 12 {
		t.Fatal("progress reverted")
	}
	if _, err = service.LoadInlineConversation(pdf, id); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("deleted conversation restored")
	}
	if read(t, filepath.Join(root, "backups", "legacy", ".hreader", "reading_progress.json")) != read(t, filepath.Join(old, "reading_progress.json")) {
		t.Fatal("backup differs")
	}
}

func TestRetryAndConflict(t *testing.T) {
	home, root := isolated(t)
	hash := strings.Repeat("a", 40)
	old := filepath.Join(home, ".hreader", "notes_"+hash+".json")
	dest := filepath.Join(root, "data", "books", hash, "notes.json")
	manifest := filepath.Join(root, "manifest.json")
	assertFailure := func() {
		t.Helper()
		if err := config.InitializeStorage(); err == nil {
			t.Fatal("unexpected migration success")
		}
		if _, err := os.Stat(manifest); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("premature commit")
		}
	}
	put(t, old, "{")
	assertFailure()
	const valid = `{"version":1,"notes":[]}`
	put(t, old, valid)
	put(t, dest, "different")
	assertFailure()
	if read(t, dest) != "different" {
		t.Fatal("conflict overwritten")
	}
	put(t, dest, valid) // simulate an interrupted publish
	if err := config.InitializeStorage(); err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(read(t, manifest))) {
		t.Fatal("invalid manifest")
	}
	put(t, manifest, `{"version":99}`)
	if err := config.InitializeStorage(); err == nil {
		t.Fatal("future format accepted")
	}
}

func TestPreferencesImportOnce(t *testing.T) {
	_, root := isolated(t)
	prefs := &config.PreferenceService{}
	legacy := map[string]string{"mode": "old"}
	if _, err := prefs.Initialize(legacy); err != nil {
		t.Fatal(err)
	}
	if err := prefs.Save(map[string]string{"mode": "new"}); err != nil {
		t.Fatal(err)
	}
	got, err := (&config.PreferenceService{}).Initialize(legacy)
	if err != nil || got["mode"] != "new" || !bytes.Contains([]byte(read(t, filepath.Join(root, "config", "preferences.json"))), []byte("new")) {
		t.Fatal(got, err)
	}
}
