package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ClaudeProfile is one Claude Code account: its own CLAUDE_CONFIG_DIR, so
// its login and sessions are separate from the others'. A session started
// under one profile can only be resumed under the same profile.
type ClaudeProfile struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Email    string `json:"email,omitempty"`
	Org      string `json:"org,omitempty"`
	Plan     string `json:"plan,omitempty"`
	LoggedIn bool   `json:"logged_in"`
}

// Default reports whether the profile is ~/.claude. Claude Code must run it
// WITHOUT CLAUDE_CONFIG_DIR: set explicitly to that same path it looks up
// another credential key and reports the account as logged out.
func (p ClaudeProfile) Default(home string) bool {
	return filepath.Clean(p.Dir) == filepath.Join(home, ".claude")
}

// ClaudeProfiles lists the Claude Code accounts on this machine: ~/.claude
// is "default" and each ~/.claude-<name> directory is the profile <name>.
// Create one with `CLAUDE_CONFIG_DIR=~/.claude-work claude` and log in.
func ClaudeProfiles(home string) []ClaudeProfile {
	var out []ClaudeProfile
	seen := map[string]bool{}
	add := func(name, dir string) {
		if seen[dir] || !isDirPath(dir) {
			return
		}
		seen[dir] = true
		out = append(out, ClaudeProfile{Name: name, Dir: dir})
	}
	add("default", filepath.Join(home, ".claude"))
	dirs, _ := filepath.Glob(filepath.Join(home, ".claude-*"))
	for _, d := range dirs {
		add(strings.TrimPrefix(filepath.Base(d), ".claude-"), d)
	}
	return out
}

func isDirPath(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// claudeEnv is the environment for running Claude under a profile dir; an
// empty dir keeps the inherited environment.
func claudeEnv(dir string) []string {
	if dir == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") {
			env = append(env, kv)
		}
	}
	if (ClaudeProfile{Dir: dir}).Default(home) {
		return env
	}
	return append(env, "CLAUDE_CONFIG_DIR="+dir)
}

// Status fills in the account behind a profile from `claude auth status`
// (local, no model call). It returns the profile unchanged when that fails.
func (c Claude) Status(ctx context.Context, p ClaudeProfile) ClaudeProfile {
	bin := c.Bin
	if bin == "" {
		bin = lookPath("claude")
	}
	cmd := exec.CommandContext(ctx, bin, "auth", "status")
	cmd.Env = claudeEnv(p.Dir)
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return p
	}
	var s struct {
		LoggedIn         bool   `json:"loggedIn"`
		Email            string `json:"email"`
		OrgName          string `json:"orgName"`
		SubscriptionType string `json:"subscriptionType"`
	}
	if json.Unmarshal(out, &s) != nil {
		return p
	}
	p.LoggedIn, p.Email, p.Org, p.Plan = s.LoggedIn, s.Email, s.OrgName, s.SubscriptionType
	return p
}
