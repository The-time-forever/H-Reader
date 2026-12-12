package book

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"hreader/services/config"
	"hreader/services/database"
)

func TestNotesFollowBookContents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", os.Getenv("HOME"))
	t.Setenv("USERPROFILE", dir)
	t.Chdir(os.Getenv("HOME"))
	if err := config.InitializeStorage(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	book := filepath.Join(dir, "original.pdf")
	if err := os.WriteFile(book, []byte("note test document"), 0600); err != nil {
		t.Fatal(err)
	}
	service := &NoteService{}
	initial, err := service.GetNotes(book)
	if err != nil || len(initial) != 0 {
		t.Fatalf("expected an empty notebook, got %+v, %v", initial, err)
	}
	note := Note{ID: "note-1", PageNum: 2, X: 0.2, Y: 0.6, Text: "初稿", Quote: "PDF excerpt", SelectionRegions: []SelectionRegion{{Page: 2, Rects: [][4]float64{{10, 12, 50, 15}}}}}
	saved, err := service.SaveNote(book, note)
	if err != nil || saved.CreatedAt == 0 || saved.UpdatedAt != saved.CreatedAt {
		t.Fatalf("save failed: %+v, %v", saved, err)
	}
	bookMoved := filepath.Join(dir, "renamed.pdf")
	if err := os.Rename(book, bookMoved); err != nil {
		t.Fatal(err)
	}
	reopened := &NoteService{}
	notes, err := reopened.GetNotes(bookMoved)
	if err != nil || len(notes) != 1 || !reflect.DeepEqual(notes[0], saved) {
		t.Fatalf("reloaded note mismatch: %+v, %v", notes, err)
	}

	regions := saved.SelectionRegions
	saved.SelectionRegions = nil
	saved.Text = "修改后的笔记"
	updated, err := reopened.SaveNote(bookMoved, saved)
	if err != nil || updated.CreatedAt != saved.CreatedAt || updated.Text != saved.Text || !reflect.DeepEqual(updated.SelectionRegions, regions) {
		t.Fatalf("update failed: %+v, %v", updated, err)
	}
	if err := reopened.RemoveNote(bookMoved, updated.ID); err != nil {
		t.Fatal(err)
	}
	notes, err = service.GetNotes(bookMoved)
	if err != nil || len(notes) != 0 {
		t.Fatalf("expected the note to be deleted, got %+v, %v", notes, err)
	}
}
