package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

func ensureBook(tx *sql.Tx, hash string) error {
	_, err := tx.Exec("INSERT INTO books VALUES(?, '{}') ON CONFLICT(hash) DO NOTHING", hash)
	return err
}

func metadata(tx *sql.Tx, hash string, b []byte) error {
	_, err := tx.Exec(`INSERT INTO books VALUES(?,?) ON CONFLICT(hash) DO UPDATE SET metadata=excluded.metadata WHERE metadata<>excluded.metadata`, hash, string(b))
	return err
}

func progress(tx *sql.Tx, hash string, page int, updated string) error {
	_, err := tx.Exec(`INSERT INTO reading_progress VALUES(?,?,?) ON CONFLICT(book_hash) DO UPDATE SET page=excluded.page,updated_at=excluded.updated_at`, hash, page, updated)
	return err
}

func SaveProgress(hash, path string, page int) error {
	return run(func(_ *Store, tx *sql.Tx) error {
		b, err := json.Marshal(map[string]string{"book_hash": hash, "filename": filepath.Base(path)})
		if err != nil {
			return err
		}
		if err = metadata(tx, hash, b); err != nil {
			return err
		}
		return progress(tx, hash, page, time.Now().UTC().Format(time.RFC3339Nano))
	})
}

func Progress(hash string) (int, error) {
	s, err := Current()
	if err != nil {
		return 1, err
	}
	var page int
	err = s.db.QueryRow("SELECT page FROM reading_progress WHERE book_hash=?", hash).Scan(&page)
	return page, err
}

type Collection string

const (
	Notes       Collection = "notes"
	Highlights  Collection = "highlights"
	Annotations Collection = "annotations"
)

func (c Collection) valid() bool { return c == Notes || c == Highlights || c == Annotations }

func Records[T any](c Collection, hash string) ([]T, error) {
	if !c.valid() {
		return nil, errors.New("unknown reading collection")
	}
	s, err := Current()
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT payload FROM "+string(c)+" WHERE book_hash=? ORDER BY rowid", hash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b []byte
		var item T
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func putRecord(tx *sql.Tx, c Collection, hash, id string, b []byte, insertOnly bool) error {
	if !c.valid() || id == "" {
		return fmt.Errorf("无效的阅读记录 %s/%s", c, id)
	}
	q := "INSERT INTO " + string(c) + "(book_hash,id,payload) VALUES(?,?,?)"
	if !insertOnly {
		q += " ON CONFLICT(book_hash,id) DO UPDATE SET payload=excluded.payload WHERE payload<>excluded.payload"
	}
	_, err := tx.Exec(q, hash, id, string(b))
	return err
}

// ChangeRecord reads and writes a single record under one transaction.
// Returning nil deletes the record. A missing record is passed as nil.
func ChangeRecord(c Collection, hash, id string, change func([]byte) (any, error)) error {
	if !c.valid() {
		return errors.New("unknown reading collection")
	}
	return run(func(_ *Store, tx *sql.Tx) error {
		var old []byte
		err := tx.QueryRow("SELECT payload FROM "+string(c)+" WHERE book_hash=? AND id=?", hash, id).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		next, err := change(old)
		if err != nil {
			return err
		}
		if next == nil {
			_, err = tx.Exec("DELETE FROM "+string(c)+" WHERE book_hash=? AND id=?", hash, id)
			return err
		}
		if err = ensureBook(tx, hash); err != nil {
			return err
		}
		b, err := json.Marshal(next)
		if err != nil {
			return err
		}
		return putRecord(tx, c, hash, id, b, false)
	})
}

func applyPins(tx *sql.Tx, hash, session string, from *int, pins any) error {
	if err := ensureBook(tx, hash); err != nil {
		return err
	}
	if from != nil {
		if _, err := tx.Exec(`DELETE FROM annotations WHERE book_hash=? AND json_extract(payload,'$.sessionId')=? AND json_extract(payload,'$.messageIndex')>=?`, hash, session, *from); err != nil {
			return err
		}
	}
	b, err := json.Marshal(pins)
	if err != nil {
		return err
	}
	var items []json.RawMessage
	if err = json.Unmarshal(b, &items); err != nil {
		return err
	}
	for _, raw := range items {
		var pin struct{ ID string }
		if err = json.Unmarshal(raw, &pin); err != nil {
			return err
		}
		if err = putRecord(tx, Annotations, hash, pin.ID, raw, false); err != nil {
			return err
		}
	}
	return nil
}
