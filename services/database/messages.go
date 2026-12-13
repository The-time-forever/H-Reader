package database

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// Message order is local to a session. Existing positions keep their identity;
// rollback deletes the suffix, so a subsequent branch gets fresh IDs.
func saveMessages(tx *sql.Tx, key string, messages []json.RawMessage, a assetSet, importing bool) error {
	// Capture the old tip before removing messages. A session deletion
	// cascades separately and must not count as an explicit rollback.
	if !importing {
		if _, err := tx.Exec(`INSERT INTO chat_rollbacks(id,session_key,cutoff,old_tip)
 SELECT ?,session_key,?,id FROM chat_messages WHERE session_key=? AND position>=? ORDER BY position DESC LIMIT 1`, uuid.NewString(), len(messages), key, len(messages)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM chat_messages WHERE session_key=? AND position>=?", key, len(messages)); err != nil {
		return err
	}
	if len(messages) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`INSERT INTO chat_messages VALUES(?,?,?,?)
 ON CONFLICT(session_key,position) DO UPDATE SET payload=excluded.payload WHERE payload<>excluded.payload`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, msg := range messages {
		b, err := a.transform(msg, false)
		if err != nil {
			return err
		}
		id := uuid.NewString()
		// The same V1 backup imported independently should produce identical IDs.
		if importing {
			id = uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf("hreader:%s:%d:%s", key, i, b))).String()
		}
		if _, err = stmt.Exec(id, key, i, string(b)); err != nil {
			return err
		}
	}
	return nil
}

func loadMessages(tx *sql.Tx, key string, a assetSet) ([]json.RawMessage, error) {
	rows, err := tx.Query("SELECT payload FROM chat_messages WHERE session_key=? ORDER BY position", key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		b, err := a.transform(raw, true)
		if err != nil {
			return nil, err
		}
		messages = append(messages, b)
	}
	return messages, rows.Err()
}
