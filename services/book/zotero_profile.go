package book

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func zoteroProfilesRoot() string {
	switch runtime.GOOS {
	case "windows", "darwin":
		if dir, err := os.UserConfigDir(); err == nil && filepath.IsAbs(dir) {
			if runtime.GOOS == "windows" {
				return filepath.Join(dir, "Zotero", "Zotero")
			}
			return filepath.Join(dir, "Zotero")
		}
	case "linux":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".zotero", "zotero")
		}
	}
	return ""
}

// zoteroDefaultProfile resolves Mozilla's install default, profile default or sole profile.
func zoteroDefaultProfile(root string) string {
	if root == "" {
		return ""
	}
	contents, err := os.ReadFile(filepath.Join(root, "profiles.ini"))
	if err != nil {
		return ""
	}

	sections := make(map[string]map[string]string)
	var fields map[string]string
	for line := range strings.Lines(strings.TrimPrefix(string(contents), "\uFEFF")) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			fields = make(map[string]string)
			sections[line[1:len(line)-1]] = fields
		} else if key, value, ok := strings.Cut(line, "="); ok && fields != nil {
			fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}

	installDefaults := make(map[string]struct{})
	profileDefaults := make(map[string]struct{})
	profiles := make(map[string]struct{})
	for name, fields := range sections {
		switch {
		case strings.HasPrefix(name, "Install") && fields["Default"] != "":
			path := filepath.FromSlash(fields["Default"])
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			installDefaults[filepath.Clean(path)] = struct{}{}
		case strings.HasPrefix(name, "Profile") && fields["Path"] != "":
			path := filepath.FromSlash(fields["Path"])
			if fields["IsRelative"] == "1" {
				path = filepath.Join(root, path)
			}
			if filepath.IsAbs(path) {
				path = filepath.Clean(path)
				profiles[path] = struct{}{}
				if fields["Default"] == "1" {
					profileDefaults[path] = struct{}{}
				}
			}
		}
	}

	for _, candidates := range []map[string]struct{}{installDefaults, profileDefaults, profiles} {
		if len(candidates) > 1 {
			return ""
		}
		for path := range candidates {
			return path
		}
	}
	return ""
}

func zoteroConfiguredDataDir(root string) string {
	profile := zoteroDefaultProfile(root)
	if profile == "" {
		return ""
	}
	contents, err := os.ReadFile(filepath.Join(profile, "prefs.js"))
	if err != nil {
		return ""
	}

	var enabled bool
	var dir string
	for line := range strings.Lines(strings.TrimPrefix(string(contents), "\uFEFF")) {
		arguments, ok := strings.CutPrefix(strings.TrimSpace(line), "user_pref(")
		if !ok {
			continue
		}
		arguments, ok = strings.CutSuffix(arguments, ");")
		if !ok {
			continue
		}
		key, value, ok := strings.Cut(arguments, ",")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case `"extensions.zotero.useDataDir"`:
			enabled = strings.TrimSpace(value) == "true"
		case `"extensions.zotero.dataDir"`:
			dir = ""
			_ = json.Unmarshal([]byte(value), &dir)
		}
	}
	if enabled && filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return ""
}
