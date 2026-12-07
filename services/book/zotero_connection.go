package book

import (
	"os"
	"path/filepath"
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
