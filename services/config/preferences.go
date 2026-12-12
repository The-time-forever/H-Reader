package config

import "sync"

type PreferenceService struct{ mu sync.Mutex }

// Initialize imports the WebView's previous settings only on first use.
func (s *PreferenceService) Initialize(legacy map[string]string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prefs map[string]string
	if err := readOptional(&prefs, "config", "preferences.json"); err != nil {
		return nil, err
	}
	if prefs != nil {
		return prefs, nil
	}
	return legacy, writeSettings(legacy, "config", "preferences.json")
}
func (s *PreferenceService) Save(prefs map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeSettings(prefs, "config", "preferences.json")
}
