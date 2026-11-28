package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeProfilesFromConfigDirs(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".claude", ".claude-work"} {
		os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	ps := ClaudeProfiles(home)
	if len(ps) != 2 || ps[0].Name != "default" || ps[1].Name != "work" || !ps[0].Default(home) || ps[1].Default(home) {
		t.Fatalf("%+v", ps)
	}
}

// The default profile must run WITHOUT CLAUDE_CONFIG_DIR, others with it.
func TestClaudeEnv(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/elsewhere")
	home, _ := os.UserHomeDir()
	has := func(env []string, kv string) bool {
		for _, e := range env {
			if e == kv {
				return true
			}
		}
		return false
	}
	def := claudeEnv(filepath.Join(home, ".claude"))
	for _, e := range def {
		if strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			t.Fatalf("default profile kept %s", e)
		}
	}
	other := claudeEnv(filepath.Join(home, ".claude-x"))
	if !has(other, "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude-x")) || has(other, "CLAUDE_CONFIG_DIR=/elsewhere") {
		t.Fatal("profile dir not set exactly once")
	}
	if claudeEnv("") != nil {
		t.Fatal("empty dir must inherit")
	}
}
