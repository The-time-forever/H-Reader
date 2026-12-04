package chat

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

const legacySessionState = `{"history":[{"role":"user","content":"saved question"},{"role":"assistant","content":"saved answer"}],"trace":"saved summary","window_size":6}`

func TestSessionMigrationPreservesOuterFieldsAndBackup(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(fmt.Sprintf("inline=%t", inline), func(t *testing.T) {
			dir := t.TempDir()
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
			if inline {
				if _, err := loadInlineConversation(path); err != nil {
					t.Fatal(err)
				}
			} else {
				scope := &chatScopeMeta{ScopeType: chatScopeLibrary, ScopeDir: dir}
				if err := os.Mkdir(filepath.Join(dir, "sessions"), 0700); err != nil {
					t.Fatal(err)
				}
				path = scope.sessionFilePath(id)
				if err := os.WriteFile(path, original, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := (&ChatService{}).loadStoredSession(scope, id); err != nil {
					t.Fatal(err)
				}
			}
			backup := fmt.Sprintf("%s.pre-turns-%x.bak", path, sha256.Sum256(original))
			backupData, err := os.ReadFile(backup)
			if err != nil || !bytes.Equal(backupData, original) {
				t.Fatal("exact backup missing", err)
			}
			migrated, _ := os.ReadFile(path)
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
			if err := readConversationFile(path, &restored); err != nil {
				t.Fatal(err)
			}
			again, _ := os.ReadFile(path)
			if !bytes.Equal(again, migrated) {
				t.Fatal("repeated loading rewrote file")
			}
		})
	}
}

func TestSessionMigrationLeavesOriginalOnFailure(t *testing.T) {
	for _, backupFailure := range []bool{false, true} {
		t.Run(fmt.Sprintf("backupFailure=%t", backupFailure), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.json")
			state := `{"history":[{"role":"user","content":"incomplete"}]}`
			if backupFailure {
				state = legacySessionState
			}
			original, _ := json.Marshal(map[string]any{"llm_state_json": state})
			os.WriteFile(path, original, 0600)
			if backupFailure {
				backup := fmt.Sprintf("%s.pre-turns-%x.bak", path, sha256.Sum256(original))
				os.WriteFile(backup, []byte("incomplete backup"), 0600)
			}
			var out map[string]any
			if err := readConversationFile(path, &out); err == nil {
				t.Fatal("expected migration failure")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(after, original) {
				t.Fatal("failed migration altered original")
			}
		})
	}
}

func TestSessionMigrationConcurrentReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	original, _ := json.Marshal(map[string]any{"llm_state_json": legacySessionState})
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out map[string]any
			if err := readConversationFile(path, &out); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	backups, _ := filepath.Glob(path + ".pre-turns-*.bak")
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %d", len(backups))
	}
}
