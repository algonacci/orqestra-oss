package cloudsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
)

// Agent session files move between devices as bytes. Claude keeps a session
// as <config dir>/projects/<slug of the working folder>/<id>.jsonl; a file
// moved under another folder's slug still resumes, so a session is restored
// under the slug of this device's folder.
// opencode has its own export/import.

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// ClaudeSlug is Claude Code's project folder name for a working directory:
// the real path with every non-alphanumeric character replaced by "-".
func ClaudeSlug(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return nonAlnum.ReplaceAllString(dir, "-")
}

// FindClaudeSession returns the session file under any project of configDir.
func FindClaudeSession(configDir, session string) (string, bool) {
	matches, _ := filepath.Glob(filepath.Join(configDir, "projects", "*", session+".jsonl"))
	if len(matches) == 0 {
		return "", false
	}
	return matches[0], true
}

// RestoreClaudeSession writes a session under workDir's slug unless the
// session already exists in this config dir (a local copy is never replaced:
// it may be newer than the uploaded one).
func RestoreClaudeSession(configDir, workDir, session string, data []byte) (string, error) {
	if p, ok := FindClaudeSession(configDir, session); ok {
		return p, nil
	}
	dir := filepath.Join(configDir, "projects", ClaudeSlug(workDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, session+".jsonl")
	tmp := p + ".part"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	return p, os.Rename(tmp, p)
}

// CopyClaudeSession copies a session from one Claude config dir to another
// under the same project folder, replacing an older copy there: the source
// is the account the chat last ran under, so it holds the newest turns.
func CopyClaudeSession(fromDir, toDir, session string) error {
	src, ok := FindClaudeSession(fromDir, session)
	if !ok {
		return fmt.Errorf("session %s is not in %s", session, fromDir)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dir := filepath.Join(toDir, "projects", filepath.Base(filepath.Dir(src)))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dst := filepath.Join(dir, session+".jsonl")
	old, _ := FindClaudeSession(toDir, session)
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	if old != "" && old != dst {
		_ = os.Remove(old)
	}
	return nil
}

// ExportOpencode returns `opencode session export <id>`.
func ExportOpencode(ctx context.Context, bin, session string) ([]byte, error) {
	return agent.CommandContext(ctx, bin, "session", "export", session).Output()
}

// ImportOpencode loads an exported session with `opencode session import`,
// unless opencode already knows it.
func ImportOpencode(ctx context.Context, bin, session string, data []byte) error {
	if agent.CommandContext(ctx, bin, "session", "export", session).Run() == nil {
		return nil // already here
	}
	f, err := os.CreateTemp("", "orqestra-session-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	f.Close()
	out, err := agent.CommandContext(ctx, bin, "session", "import", f.Name()).CombinedOutput()
	if err != nil {
		return errors.New("opencode session import: " + string(out))
	}
	return nil
}

// pi keeps a session as <agent dir>/sessions/<slug>/<timestamp>_<id>.jsonl,
// agent dir being PI_CODING_AGENT_DIR or ~/.pi/agent. A session found only
// under another folder's slug makes `pi --session` ask, interactively,
// whether to fork it (pi 1.5.0 main.js resolveSessionPath), which a headless
// run cannot answer, so a session is restored under this device's folder.

// PiAgentDir is pi's config directory.
func PiAgentDir() string {
	if d := os.Getenv("PI_CODING_AGENT_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pi", "agent")
}

var piSlugChars = regexp.MustCompile(`[/\\:]`)

// PiSlug is pi's session folder name for a working directory
// (session-manager.js getDefaultSessionDirPath): the real path without its
// leading separator, with / \ : replaced by "-", between "--" and "--".
func PiSlug(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	dir = strings.TrimLeft(dir, `/\`)
	return "--" + piSlugChars.ReplaceAllString(dir, "-") + "--"
}

// FindPiSession returns the session file under any project of agentDir.
func FindPiSession(agentDir, session string) (string, bool) {
	matches, _ := filepath.Glob(filepath.Join(agentDir, "sessions", "*", "*_"+session+".jsonl"))
	if len(matches) == 0 {
		return "", false
	}
	return matches[0], true
}

// RestorePiSession writes a session under workDir's slug unless this device
// already has it. The header's cwd becomes workDir, the folder this device
// runs it in.
func RestorePiSession(agentDir, workDir, session string, data []byte) (string, error) {
	if p, ok := FindPiSession(agentDir, session); ok {
		return p, nil
	}
	if real, err := filepath.EvalSymlinks(workDir); err == nil {
		workDir = real
	}
	header, rest, _ := bytes.Cut(data, []byte("\n"))
	var h map[string]any
	if err := json.Unmarshal(header, &h); err != nil || h["type"] != "session" {
		return "", errors.New("pi session without a header")
	}
	h["cwd"] = workDir
	stamp, _ := h["timestamp"].(string)
	if stamp == "" {
		stamp = "restored"
	}
	header, _ = json.Marshal(h)
	dir := filepath.Join(agentDir, "sessions", PiSlug(workDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, strings.NewReplacer(":", "-", ".", "-").Replace(stamp)+"_"+session+".jsonl")
	tmp := p + ".part"
	if err := os.WriteFile(tmp, append(append(header, '\n'), rest...), 0o600); err != nil {
		return "", err
	}
	return p, os.Rename(tmp, p)
}
