package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"hreader/services/config"
	"hreader/services/database"
	"hreader/services/storage"
)

const legacySessionState = `{"history":[{"role":"user","content":"saved question"},{"role":"assistant","content":"saved answer"}],"trace":"saved summary","window_size":6}`

func TestSessionMigrationPreservesOuterFieldsAndBackup(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(fmt.Sprintf("inline=%t", inline), func(t *testing.T) {
			legacyAPIConfig(t)
			dir, _ := storage.Path("data", "library", "chat", "sessions")
			hash := ""
			if inline {
				hash = strings.Repeat("a", 40)
				dir, _ = storage.Path("data", "books", hash, "inline")
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			id := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
			path := filepath.Join(dir, id+".json")
			document := map[string]any{
				"version": 1, "schema_version": 1, "id": id, "session_id": id,
				"title": "saved title", "context_budget": 32768,
				"anchor":              map[string]any{"pageNum": 3, "x": .2, "y": .4, "quote": "selection"},
				"messages":            []any{map[string]any{"role": "user", "content": "saved question", "created_at": "2026-01-01T00:00:00Z"}},
				"edited_message_pins": map[string]any{"message_index": 0, "pins": []any{}},
				"future_field":        "keep me", "llm_state_json": legacySessionState,
			}
			original, _ := json.MarshalIndent(document, "", "  ")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if err := config.InitializeStorage(); err != nil {
				t.Fatal(err)
			}
			session := database.Session{Book: hash, Inline: inline, ID: id}
			backupData, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(backupData, original) {
				t.Fatal("exact backup missing", err)
			}
			var migrated json.RawMessage
			if err = session.Load(&migrated); err != nil {
				t.Fatal(err)
			}
			var after map[string]any
			json.Unmarshal(migrated, &after)
			delete(document, "llm_state_json")

			state := after["llm_state_json"].(string)
			delete(after, "llm_state_json")
			var before map[string]any
			withoutState, _ := json.Marshal(document)
			json.Unmarshal(withoutState, &before)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("migration altered outer fields")
			}
			var parsed map[string]any
			json.Unmarshal([]byte(state), &parsed)
			if len(parsed["turns"].([]any)) != 1 || parsed["history"] != nil {
				t.Fatal("history not converted")
			}
			var restored map[string]any
			if err := session.Load(&restored); err != nil {
				t.Fatal(err)
			}
			var again json.RawMessage
			if err = session.Load(&again); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(again, migrated) {
				t.Fatal("repeated loading rewrote file")
			}
		})
	}
}

func TestSessionMigrationLeavesOriginalOnFailure(t *testing.T) {
	legacyAPIConfig(t)
	dir, _ := storage.Path("data", "library", "chat", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "s.json")
	original, _ := json.Marshal(map[string]any{"session_id": "s", "llm_state_json": `{"history":[{"role":"user","content":"incomplete"}]}`})
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.InitializeStorage(); err == nil {
		t.Fatal("expected migration failure")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("failed migration altered original")
	}
}

func TestSessionMigrationConcurrentReaders(t *testing.T) {
	legacyAPIConfig(t)
	dir, _ := storage.Path("data", "library", "chat", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "s.json")
	original, _ := json.Marshal(map[string]any{"session_id": "s", "llm_state_json": legacySessionState})
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := config.InitializeStorage(); err != nil {
				t.Error(err)
				return
			}
			var session storedChatSession
			if err := (database.Session{ID: "s"}).Load(&session); err != nil || !strings.Contains(session.LLMStateJSON, "turns") {
				t.Error("missing converted state", err)
			}
		}()
	}
	wg.Wait()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("migration altered original")
	}
}
