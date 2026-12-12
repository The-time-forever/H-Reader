package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"hreader/services/database"
)

type migration struct {
	root, stage string
	report      database.Reporter
	copied      int
}

func (m *migration) backup(path, rel string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, fmt.Errorf("JSON 已损坏: %s", path)
	}
	if err := writeAtomic(filepath.Join(m.stage, "backups", "legacy", rel), b); err != nil {
		return nil, err
	}
	m.copied++
	m.report.Phase("backup", m.copied, 0)
	return b, nil
}

func (m *migration) config(paths []string, split func([]byte) (any, any, error)) error {
	for _, p := range paths {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		b, err := m.backup(p, "config.json")
		if err != nil {
			return err
		}
		settings, providers, err := split(b)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if err = WriteJSON(filepath.Join(m.stage, "config", "settings.json"), settings); err != nil {
			return err
		}
		if providers != nil {
			return WriteJSON(filepath.Join(m.stage, "data", "providers.json"), providers)
		}
		break
	}
	return nil
}

var readingName = regexp.MustCompile(`^(notes|highlights|annotations)_([0-9a-f]{40})\.json$`)

func (m *migration) reading(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		parts := readingName.FindStringSubmatch(name)
		if parts == nil && name != "reading_progress.json" {
			continue
		}
		p := filepath.Join(dir, name)
		b, err := m.backup(p, filepath.Join(".hreader", name))
		if err != nil {
			return err
		}
		if parts != nil {
			var records []json.RawMessage
			if parts[1] == "annotations" {
				err = json.Unmarshal(b, &records)
			} else {
				var doc map[string]json.RawMessage
				if err = json.Unmarshal(b, &doc); err == nil && string(doc["version"]) == "1" {
					err = json.Unmarshal(doc[parts[1]], &records)
				}
			}
			if err != nil || records == nil {
				return fmt.Errorf("阅读数据格式错误: %s", p)
			}
			if err = writeAtomic(filepath.Join(m.stage, "data", "books", parts[2], parts[1]+".json"), b); err != nil {
				return err
			}
			continue
		}
		var all map[string]struct {
			Hash    string `json:"book_hash"`
			Path    string `json:"book_path"`
			Page    int    `json:"page"`
			Updated string `json:"updated_at"`
		}
		if err = json.Unmarshal(b, &all); err != nil || all == nil {
			return fmt.Errorf("阅读进度格式错误: %s", p)
		}
		for hash, r := range all {
			if !bookID.MatchString(hash) || r.Hash != hash || r.Page < 1 {
				return fmt.Errorf("阅读进度无效: %s (%s)", p, hash)
			}
			if err = WriteProgress(filepath.Join(m.stage, "data", "books", hash), hash, r.Path, r.Page, r.Updated); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *migration) chats(dir string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		base := filepath.Join(m.stage, "data")
		switch {
		case len(parts) >= 2 && parts[0] == "library":
			base = filepath.Join(base, "library")
			parts = parts[1:]
		case len(parts) >= 3 && parts[0] == "books" && bookID.MatchString(parts[1]):
			base = filepath.Join(base, "books", parts[1])
			parts = parts[2:]
		default:
			return fmt.Errorf("未知会话目录: %s", p)
		}
		var target string
		switch {
		case len(parts) == 1 && parts[0] == "sessions_index.json":
			target = filepath.Join(base, "chat", "index.json")
		case len(parts) == 2 && parts[0] == "sessions":
			target = filepath.Join(base, "chat", "sessions", parts[1])
		case len(parts) == 2 && parts[0] == "inline_sessions":
			target = filepath.Join(base, "inline", parts[1])
		default:
			return fmt.Errorf("未知会话文件: %s", p)
		}
		b, err := m.backup(p, filepath.Join("chat_store", "scopes", rel))
		if err != nil {
			return err
		}
		var obj map[string]json.RawMessage
		if err = json.Unmarshal(b, &obj); err != nil || obj == nil {
			return fmt.Errorf("会话格式错误: %s", p)
		}
		delete(obj, "book_path")
		if len(parts) == 1 {
			var summaries []map[string]json.RawMessage
			if err = json.Unmarshal(obj["sessions"], &summaries); err != nil {
				return fmt.Errorf("会话索引错误 %s: %w", p, err)
			}
			for _, summary := range summaries {
				delete(summary, "book_path")
				var id string
				if json.Unmarshal(summary["session_id"], &id) != nil || !filepath.IsLocal(id) || filepath.Base(id) != id {
					return fmt.Errorf("会话标识错误: %s", p)
				}
				if _, err = os.Stat(filepath.Join(filepath.Dir(p), "sessions", id+".json")); err != nil {
					return fmt.Errorf("索引关联失败: %w", err)
				}
			}
			obj["sessions"], err = json.Marshal(summaries)
			if err != nil {
				return err
			}
		} else {
			field := "session_id"
			if parts[0] == "inline_sessions" {
				field = "id"
			}
			var id string
			if json.Unmarshal(obj[field], &id) != nil || id+".json" != parts[1] {
				return fmt.Errorf("会话标识与文件名不符: %s", p)
			}
		}
		return WriteJSON(target, obj)
	})
}

// Preflight all conflicts before publishing any files. Hard links install
// complete files without replacing a concurrent writer's destination.
func (m *migration) install() error {
	var pending []string
	err := filepath.WalkDir(m.stage, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(m.stage, p)
		if err != nil {
			return err
		}
		dest := filepath.Join(m.root, rel)
		old, err := os.ReadFile(dest)
		if errors.Is(err, os.ErrNotExist) {
			pending = append(pending, rel)
			return nil
		}
		if err != nil {
			return err
		}
		next, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Equal(old, next) {
			return fmt.Errorf("新旧数据冲突，未覆盖 %s", dest)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for index, rel := range pending {
		dest := filepath.Join(m.root, rel)
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		if err = os.Link(filepath.Join(m.stage, rel), dest); err != nil {
			return err
		}
		m.report.Phase("prepare", index+1, len(pending))
	}
	return nil
}
