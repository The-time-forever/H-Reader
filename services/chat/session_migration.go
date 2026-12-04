package chat

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"hreader/llmkit"
)

var sessionMigrationMu sync.Mutex

// readConversationFile upgrades old state only after preserving the exact file.
// Keeping the outer JSON raw preserves UI messages, anchors and unknown fields.
func readConversationFile(path string, out any) error {
	sessionMigrationMu.Lock()
	defer sessionMigrationMu.Unlock()
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(original, out); err != nil {
		return err
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(original, &document); err != nil {
		return err
	}
	raw, ok := document["llm_state_json"]
	if !ok {
		return nil
	}
	var state string
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if state == "" {
		return nil
	}
	migrated, changed, err := llmkit.MigrateConversationJSON(state)
	if err != nil {
		return fmt.Errorf("迁移旧会话失败，原文件已保留：%w", err)
	}
	if !changed {
		return nil
	}
	// Validate the converted state through its normal import entry point.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(migrated), &fields); err != nil {
		return err
	}
	client := &llmkit.Client{}
	if _, windowed := fields["window_size"]; windowed {
		err = client.NewWindowConversation().ImportJSON(migrated)
	} else {
		err = client.NewTracedConversation(nil).ImportJSON(migrated)
	}
	if err != nil {
		return fmt.Errorf("迁移结果校验失败，原文件已保留：%w", err)
	}
	document["llm_state_json"], _ = json.Marshal(migrated)
	payload, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	backup := fmt.Sprintf("%s.pre-turns-%x.bak", path, sha256.Sum256(original))
	if err := preserveSessionBackup(backup, original); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".session-migration-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(payload)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	latest, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(latest, original) {
		return fmt.Errorf("会话在迁移期间发生变化，请重试")
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return json.Unmarshal(payload, out)
}

func preserveSessionBackup(path string, original []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		previous, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(previous, original) {
			return fmt.Errorf("会话备份不完整，原文件已保留")
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.Write(original)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
}
