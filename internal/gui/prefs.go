package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/flatpark/parkland/locales"
)

// Prefs are Parkland's own settings (the Settings page), kept in
// <config>/parkland/settings.json. An empty value follows the system.
type Prefs struct {
	// Lang: "" (follow the system) or a supported code: en, or a locale
	// file's name under locales/ (locales.Codes).
	Lang string `json:"lang,omitempty"`
	// Theme: "", "light" or "dark".
	Theme string `json:"theme,omitempty"`
}

func (s *Service) prefsFile() string { return filepath.Join(s.ConfigDir, "settings.json") }

// prefs reads the settings; a missing or unreadable file is the defaults.
func (s *Service) prefs() Prefs {
	var p Prefs
	data, err := os.ReadFile(s.prefsFile())
	if err != nil || json.Unmarshal(data, &p) != nil {
		return Prefs{}
	}
	if !validPrefs(p) {
		return Prefs{}
	}
	return p
}

func validPrefs(p Prefs) bool {
	return (p.Lang == "" || slices.Contains(locales.Codes(), p.Lang)) &&
		(p.Theme == "" || p.Theme == "light" || p.Theme == "dark")
}

// SetPrefs saves the settings and returns the page's Env with them.
func (s *Service) SetPrefs(p Prefs) (Env, error) {
	if !validPrefs(p) {
		return s.Env(), fmt.Errorf("invalid settings: %+v", p)
	}
	if err := os.MkdirAll(s.ConfigDir, 0o755); err != nil {
		return s.Env(), err
	}
	data, _ := json.MarshalIndent(p, "", "  ")
	tmp := s.prefsFile() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return s.Env(), err
	}
	if err := os.Rename(tmp, s.prefsFile()); err != nil {
		os.Remove(tmp)
		return s.Env(), err
	}
	return s.Env(), nil
}

// errNoRestart: the window did not set how to quit.
var errNoRestart = errors.New("restart is not available")
