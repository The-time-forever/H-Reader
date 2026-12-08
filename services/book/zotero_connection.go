package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (a *BookService) FindZoteroLibrary() string {
	if dir := zoteroConfiguredDataDir(zoteroProfilesRoot()); a.HasZoteroLibrary(dir) {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil {
		if dir := filepath.Join(home, "Zotero"); a.HasZoteroLibrary(dir) {
			return dir
		}
	}
	return ""
}

func (a *BookService) resolveZoteroDir(path string) (string, error) {
	if path != "" {
		root, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		if a.HasZoteroLibrary(root) {
			return root, nil
		}
		if strings.EqualFold(filepath.Base(root), "storage") && a.HasZoteroLibrary(filepath.Dir(root)) {
			return filepath.Dir(root), nil
		}
	}
	return "", errors.New("请选择包含 zotero.sqlite 的 Zotero 数据目录")
}
