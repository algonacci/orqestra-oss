package main

import (
	"encoding/json"

	"github.com/algonacci/orqestra-oss/agent"
	"os"
	"path/filepath"
)

// settings are the small preferences that survive a restart.
type settings struct {
	Folders          []string `json:"folders,omitempty"`
	FoldersCollapsed []string `json:"folders_collapsed,omitempty"`
	// Language is the interface language: "en" (default) or "id" (i18n.go).
	Language    string `json:"language,omitempty"`
	Theme       string `json:"theme"` // "system", "light", "dark" or a namedThemes id
	SidebarOpen bool   `json:"sidebar_open"`
	LimitsOpen  bool   `json:"limits_open"` // the sidebar's Claude limits panel is expanded
	// ClaudeDevCommands replaces agent.DevCommands for "Edit + perintah dev"
	// (Claude permission rules such as "Bash(make test:*)"); empty = default.
	ClaudeDevCommands []string `json:"claude_dev_commands,omitempty"`
	// NotificationsOff silences desktop notifications (on by default).
	NotificationsOff bool `json:"notifications_off,omitempty"`
	// PanelOpen shows the context panel (Inspector). Closed by default
	// since the rooms layout (28 Nov): it opens with ⌘I or the title bar.
	PanelOpen bool `json:"panel_open,omitempty"`
	// Scope is the entity ID every view is filtered to; "" = all entities.
	Scope string `json:"scope,omitempty"`
	// Agents & models (Sistem → Agent & model, agentprefs.go), by runner ID.
	// AgentsHidden are left out of the model picker; DefaultAgent and
	// DefaultModels are what a new session starts with ("" = as before: the
	// current session's agent, the agent's own default model); PinnedModels
	// are the favorites listed first in the picker.
	AgentsHidden  []string            `json:"agents_hidden,omitempty"`
	DefaultAgent  string              `json:"default_agent,omitempty"`
	DefaultModels map[string]string   `json:"default_models,omitempty"`
	PinnedModels  map[string][]string `json:"pinned_models,omitempty"`
}

func (s settings) notifications() bool { return !s.NotificationsOff }

// devCommands is the allowlist a chat in "Edit + perintah dev" runs with.
func (s settings) devCommands() []string {
	if len(s.ClaudeDevCommands) > 0 {
		return append([]string(nil), s.ClaudeDevCommands...)
	}
	return append([]string(nil), agent.DevCommands...)
}

var defaultSettings = settings{Theme: "system", SidebarOpen: true, LimitsOpen: true}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra", "settings.json")
}

// loadSettings returns the defaults when the file is missing or unreadable.
func loadSettings(path string) settings {
	s := defaultSettings
	if path == "" {
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(b, &s)
	if !validTheme(s.Theme) {
		s.Theme = "system"
	}
	if !validLang(s.Language) {
		s.Language = ""
	}
	return s
}

// saveSettings writes atomically: a crash mid-write cannot leave half a file.
func saveSettings(path string, s settings) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
