package database

import (
	"database/sql"
	"fmt"
)

// A deletion leaves a versioned tombstone in the same transaction. The log
// tracks identity and ordering, not a copy of each message or attachment.
func createChangeTriggers(tx *sql.Tx) error {
	keys := map[string]string{
		"books": "%[1]s.hash", "reading_progress": "%[1]s.book_hash",
		"chat_sessions": "%[1]s.key", "chat_messages": "%[1]s.id",
		"inline_anchors": "%[1]s.session_key", "chat_states": "%[1]s.session_key", "assets": "%[1]s.hash",
	}
	for _, name := range []string{"notes", "annotations", "highlights"} {
		keys[name] = "%[1]s.book_hash || ':' || %[1]s.id"
	}
	for name, expr := range keys {
		for _, op := range []string{"insert", "update", "delete"} {
			row := "NEW"
			if op == "delete" {
				row = "OLD"
			}
			key := fmt.Sprintf(expr, row)
			query := fmt.Sprintf(`CREATE TRIGGER log_%[1]s_%[2]s AFTER %[2]s ON %[1]s BEGIN
 INSERT INTO change_log(change_id,device_id,entity,record_id,revision,operation,changed_ms)
 VALUES(lower(hex(randomblob(16))),(SELECT id FROM devices WHERE local=1),'%[1]s',%[3]s,
 1+coalesce((SELECT max(revision) FROM change_log WHERE entity='%[1]s' AND record_id=(%[3]s)),0),
 '%[2]s',cast(unixepoch('subsec')*1000 AS INTEGER));
 END`, name, op, key)
			if _, err := tx.Exec(query); err != nil {
				return err
			}
		}
	}
	return nil
}
