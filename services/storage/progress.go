package storage

import "path/filepath"

func WriteProgress(dir, hash, path string, page int, updated string) error {
	if path != "" {
		if err := WriteJSON(filepath.Join(dir, "metadata.json"), map[string]string{"book_hash": hash, "filename": filepath.Base(path)}); err != nil {
			return err
		}
	}
	return WriteJSON(filepath.Join(dir, "progress.json"), map[string]any{"page": page, "updated_at": updated})
}
