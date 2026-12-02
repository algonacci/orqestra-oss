package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// npm's Windows launchers cannot be passed to CreateProcess directly.
// Resolve their entry point and run Node (or the native executable) without
// a command shell, so prompts and ACP stdin remain literal byte streams.
var npmEntry = regexp.MustCompile(`(?i)"%dp0%\\(node_modules\\[^"\r\n]+)"\s+%\*`)

var cursorVersion = regexp.MustCompile(`^\d{4}\.\d{1,2}\.\d{1,2}(-\d{2}-\d{2}-\d{2})?-[a-f0-9]+$`)

func cursorCommand(shim string) (string, []string, bool) {
	name := strings.ToLower(filepath.Base(shim))
	if name != "cursor-agent.cmd" && name != "agent.cmd" {
		return "", nil, false
	}
	b, err := os.ReadFile(shim)
	if err != nil || !strings.Contains(string(b), `"%SCRIPT_DIR%\cursor-agent.ps1"`) {
		return "", nil, false
	}
	root := filepath.Dir(shim)
	type version struct {
		name string
		date time.Time
	}
	var versions []version
	entries, _ := os.ReadDir(filepath.Join(root, "versions"))
	for _, e := range entries {
		if !e.IsDir() || !cursorVersion.MatchString(e.Name()) {
			continue
		}
		date, err := time.Parse("2006.1.2", strings.Split(e.Name(), "-")[0])
		if err == nil {
			versions = append(versions, version{e.Name(), date})
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].date.Equal(versions[j].date) {
			return versions[i].name > versions[j].name
		}
		return versions[i].date.After(versions[j].date)
	})
	dirs := []string{root}
	for _, v := range versions {
		dirs = append(dirs, filepath.Join(root, "versions", v.name))
	}
	for _, dir := range dirs {
		node, script := filepath.Join(dir, "node.exe"), filepath.Join(dir, "index.js")
		if n, err := os.Stat(node); err == nil && !n.IsDir() {
			if s, err := os.Stat(script); err == nil && !s.IsDir() {
				return node, []string{script}, true
			}
		}
	}
	return "", nil, false
}

func npmCommand(shim string) (string, []string, bool) {
	b, err := os.ReadFile(shim)
	if err != nil {
		return "", nil, false
	}
	m := npmEntry.FindSubmatch(b)
	if len(m) != 2 {
		return "", nil, false
	}
	root := filepath.Dir(shim)
	target := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(string(m[1]), `\`, "/")))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil, false
	}
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return "", nil, false
	}
	if strings.Contains(strings.ToLower(string(b)), `%dp0%\node.exe`) {
		node := filepath.Join(root, "node.exe")
		if st, err := os.Stat(node); err != nil || st.IsDir() {
			node = lookPath("node")
		}
		return node, []string{target}, true
	}
	if strings.EqualFold(filepath.Ext(target), ".exe") {
		return target, nil, true
	}
	return "", nil, false
}

func agentCommandArgs(bin string, args []string) (string, []string) {
	bin = lookPath(bin)
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(bin), ".cmd") {
		if program, prefix, ok := npmCommand(bin); ok {
			return program, append(prefix, args...)
		}
		// Keep ACP stdin attached directly to Cursor's bundled Node process.
		// Its PowerShell wrapper can buffer stdin and keep pipes open on stop.
		if program, prefix, ok := cursorCommand(bin); ok {
			return program, append(prefix, args...)
		}
	}
	return bin, args
}

func newAgentCommand(bin string, args ...string) *exec.Cmd {
	bin, args = agentCommandArgs(bin, args)
	cmd := exec.Command(bin, args...)
	configureAgentCommand(cmd)
	return cmd
}

func newAgentCommandContext(ctx context.Context, bin string, args ...string) *exec.Cmd {
	bin, args = agentCommandArgs(bin, args)
	cmd := exec.CommandContext(ctx, bin, args...)
	configureAgentCommand(cmd)
	return cmd
}

// CommandContext starts an agent CLI the way Orqestra's own runs do, for
// callers outside this package (session sync runs opencode export/import).
func CommandContext(ctx context.Context, bin string, args ...string) *exec.Cmd {
	return newAgentCommandContext(ctx, bin, args...)
}
