package database

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Only V1 business files participate. Providers and device settings stay JSON.
func visitFiles(dir string, visit func(string, string) error) error {
	for _, name := range []string{"books", "library"} {
		root := filepath.Join(dir, name)
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("不支持迁移符号链接 %s", path)
			}
			if d.IsDir() || strings.HasPrefix(d.Name(), ".") || !strings.HasSuffix(d.Name(), ".json") {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			return visit(path, rel)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func walkV1(dir string, imp *importer, report Reporter) (string, error) {
	digest := sha256.New()
	p := MigrationProgress{Stage: "import"}
	if imp == nil {
		p.Stage = "resume"
	}
	if report != nil {
		report.Phase("scan", 0, 0)
		if err := visitFiles(dir, func(_, _ string) error { p.Total++; return nil }); err != nil {
			return "", err
		}
		report(p)
	}
	var lastBook string
	err := visitFiles(dir, func(path, rel string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(digest, "%s\x00%x\n", rel, sha256.Sum256(data))
		if imp != nil {
			if err = imp.add(rel, data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		if report != nil {
			p.Current++
			if imp != nil {
				if rest, ok := strings.CutPrefix(rel, "books/"); ok {
					hash, _, _ := strings.Cut(rest, "/")
					if hash != lastBook {
						p.Books++
						lastBook = hash
					}
				}
				p.Progress = imp.counts["reading_progress"]
				p.Notes = imp.counts["notes"]
				p.Highlights = imp.counts["highlights"]
				p.Annotations = imp.counts["annotations"]
				p.Sessions = imp.counts["chat_sessions"]
				p.Messages = imp.counts["chat_messages"]
			}
			report(p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if report != nil && p.Current != p.Total {
		return "", errors.New("升级过程中旧文件数量发生变化，请关闭其他版本后重试")
	}
	p.Stage = "verify"
	p.Total = 0
	p.Current = 0
	if report != nil {
		report(p)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

type importer struct {
	store   *Store
	tx      *sql.Tx
	counts  map[string]int
	indexed []Session
}

func (i *importer) add(rel string, b []byte) error {
	if !json.Valid(b) {
		return errors.New("无效 JSON")
	}
	parts := strings.Split(rel, "/")
	hash := ""
	switch {
	case parts[0] == "books" && len(parts) >= 3:
		hash = parts[1]
		if _, err := hex.DecodeString(hash); err != nil || len(hash) != 40 {
			return errors.New("无效书籍哈希")
		}
		if err := ensureBook(i.tx, hash); err != nil {
			return err
		}
		parts = parts[2:]
	case parts[0] == "library" && len(parts) >= 2:
		parts = parts[1:]
	default:
		return errors.New("未知数据目录")
	}
	if len(parts) == 1 && hash != "" {
		return i.reading(hash, parts[0], b)
	}
	if strings.Join(parts, "/") == "chat/index.json" {
		var index struct {
			Sessions []struct {
				ID string `json:"session_id"`
			} `json:"sessions"`
		}
		if err := json.Unmarshal(b, &index); err != nil {
			return err
		}
		for _, entry := range index.Sessions {
			i.indexed = append(i.indexed, Session{Book: hash, ID: entry.ID})
		}
		return nil
	}
	inline := len(parts) == 2 && parts[0] == "inline" && hash != ""
	if !inline && !(len(parts) == 3 && parts[0] == "chat" && parts[1] == "sessions") {
		return errors.New("未知会话文件")
	}
	s := Session{Book: hash, Inline: inline, ID: strings.TrimSuffix(parts[len(parts)-1], ".json")}
	var doc struct {
		Version  int               `json:"version"`
		Messages []json.RawMessage `json:"messages"`
		State    string            `json:"llm_state_json"`
		Book     string            `json:"book_hash"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	if doc.Book != "" && doc.Book != hash {
		return errors.New("会话与书籍不匹配")
	}
	if inline {
		if doc.Version != 1 {
			return fmt.Errorf("未知原地问版本 %d", doc.Version)
		}
		i.counts["inline_anchors"]++
	}
	i.counts["chat_sessions"]++
	i.counts["chat_messages"] += len(doc.Messages)
	if doc.State != "" {
		i.counts["chat_states"]++
	}
	return s.save(i.store, i.tx, b, true)
}

func (i *importer) reading(hash, name string, b []byte) error {
	switch name {
	case "metadata.json":
		var meta struct {
			Hash string `json:"book_hash"`
		}
		if err := json.Unmarshal(b, &meta); err != nil {
			return err
		}
		if meta.Hash != "" && meta.Hash != hash {
			return errors.New("书籍元数据不匹配")
		}
		return metadata(i.tx, hash, b)
	case "progress.json":
		var p struct {
			Page    int    `json:"page"`
			Updated string `json:"updated_at"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		i.counts["reading_progress"]++
		return progress(i.tx, hash, p.Page, p.Updated)
	}
	c := Collection(strings.TrimSuffix(name, ".json"))
	if !c.valid() {
		return errors.New("未知阅读数据")
	}
	if c != Annotations {
		var doc document
		if err := json.Unmarshal(b, &doc); err != nil {
			return err
		}
		if string(doc["version"]) != "1" {
			return errors.New("未知阅读数据版本")
		}
		b = doc[string(c)]
	}
	var records []json.RawMessage
	if err := json.Unmarshal(b, &records); err != nil {
		return err
	}
	if records == nil {
		return errors.New("阅读记录应为数组")
	}
	i.counts[string(c)] += len(records)
	for _, record := range records {
		var item struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(record, &item); err != nil {
			return err
		}
		if err := putRecord(i.tx, c, hash, item.ID, record, true); err != nil {
			return err
		}
	}
	return nil
}

func (i *importer) verify() error {
	for table, want := range i.counts {
		var got int
		if err := i.tx.QueryRow("SELECT count(*) FROM " + table).Scan(&got); err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s 记录数量不一致: %d / %d", table, got, want)
		}
	}
	for _, s := range i.indexed {
		var id string
		if err := i.tx.QueryRow("SELECT id FROM chat_sessions WHERE key=?", s.key()).Scan(&id); err != nil {
			return fmt.Errorf("索引指向缺失会话 %s: %w", s.key(), err)
		}
	}
	return nil
}
