package database

import "database/sql"

// MigrationProgress is a snapshot of one phase. A zero total means that the
// duration of that phase is unknown, not that progress is complete.
type MigrationProgress struct {
	Stage       string `json:"stage"`
	Current     int    `json:"current"`
	Total       int    `json:"total"`
	Books       int    `json:"books"`
	Progress    int    `json:"progress"`
	Notes       int    `json:"notes"`
	Highlights  int    `json:"highlights"`
	Annotations int    `json:"annotations"`
	Sessions    int    `json:"sessions"`
	Messages    int    `json:"messages"`
	Assets      int    `json:"assets"`
}

type Reporter func(MigrationProgress)

func (r Reporter) Phase(stage string, current, total int) {
	if r != nil {
		r(MigrationProgress{Stage: stage, Current: current, Total: total})
	}
}

// Count the committed rows, including deduplicated images. This also works
// when resuming a database published before the manifest could be updated.
func (r Reporter) summary(db *sql.DB) error {
	if r == nil {
		return nil
	}
	p := MigrationProgress{Stage: "publish"}
	err := db.QueryRow(`SELECT (SELECT count(*) FROM books),(SELECT count(*) FROM reading_progress),
 (SELECT count(*) FROM notes),(SELECT count(*) FROM highlights),(SELECT count(*) FROM annotations),
 (SELECT count(*) FROM chat_sessions),(SELECT count(*) FROM chat_messages),(SELECT count(*) FROM assets)`).
		Scan(&p.Books, &p.Progress, &p.Notes, &p.Highlights, &p.Annotations, &p.Sessions, &p.Messages, &p.Assets)
	if err == nil {
		r(p)
	}
	return err
}
