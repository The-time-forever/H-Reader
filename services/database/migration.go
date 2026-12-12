package database

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Build and check an isolated database before publishing. V1 remains intact.
// A crash between publication and the version switch leaves a complete DB;
// accept it only when the source fingerprint still matches.
func migrate(dir string) error { return migrateWithProgress(dir, nil) }

func migrateWithProgress(dir string, report Reporter) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	final := filepath.Join(dir, "hreader.db")
	if _, err := os.Stat(final); err == nil {
		db, err := connect(final)
		if err != nil {
			return err
		}
		defer db.Close()
		var saved string
		if err = db.QueryRow("SELECT digest FROM migration_source").Scan(&saved); err != nil {
			return fmt.Errorf("已有数据库，未覆盖 %s: %w", final, err)
		}
		actual, err := walkV1(dir, nil, report)
		if err != nil {
			return err
		}
		if saved != actual {
			return fmt.Errorf("迁移后旧数据发生变化，未覆盖 %s", final)
		}
		if err = check(db); err != nil {
			return err
		}
		return report.summary(db)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.CreateTemp(dir, ".upgrade-*.db")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err = file.Close(); err != nil {
		return err
	}
	db, err := connect(tmp)
	if err != nil {
		return err
	}
	defer db.Close()
	err = transaction(db, func(tx *sql.Tx) error {
		if err := createSchema(tx); err != nil {
			return err
		}
		imp := importer{store: &Store{dir: dir, db: db}, tx: tx, counts: map[string]int{}}
		digest, err := walkV1(dir, &imp, report)
		if err != nil {
			return err
		}
		if err = imp.verify(); err != nil {
			return err
		}
		if _, err = tx.Exec("CREATE TABLE migration_source(digest TEXT NOT NULL)"); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO migration_source VALUES(?)", digest)
		return err
	})
	if err != nil {
		return err
	}
	if err = check(db); err != nil {
		return err
	}
	if err = report.summary(db); err != nil {
		return err
	}
	if err = db.Close(); err != nil {
		return err
	}
	return os.Link(tmp, final)
}

func check(db *sql.DB) error {
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("SQLite 完整性检查失败: %s", result)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("发现 %d 处外键错误", count)
	}
	return nil
}
