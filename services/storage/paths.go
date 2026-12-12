// Package storage owns the on-disk layout. Only data/ is portable across devices.
package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

var bookID = regexp.MustCompile("^[0-9a-f]{40}$")

func Path(parts ...string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("配置目录必须是绝对路径: %q", dir)
	}
	return filepath.Join(filepath.Join(dir, "hreader"), filepath.Join(parts...)), nil
}
