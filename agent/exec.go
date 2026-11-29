package agent

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// maxLine bounds one JSON line from an agent. Tool results (file contents)
// can be large; a longer line is reported as an error instead of hanging.
const maxLine = 16 << 20

// runLines starts bin with args in dir, feeds each stdout line to parse, and
// guarantees a final Done or Error. parse returns the Events for one line and
// whether that line already ended the turn.
func runLines(ctx context.Context, bin string, args []string, dir string, env []string, emit func(Event),
	parse func(line []byte) (events []Event, done bool)) {
	runLinesStdin(ctx, bin, args, dir, env, nil, emit, parse)
}

// runLinesStdin is runLines with the read end of a pipe as the child's stdin
// (nil: /dev/null). The parent's copy of stdin is closed once the child has
// it, so closing the write end is what the child sees as EOF.
func runLinesStdin(ctx context.Context, bin string, args []string, dir string, env []string, stdin *os.File,
	emit func(Event), parse func(line []byte) (events []Event, done bool)) {
	cmd := newAgentCommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env // nil inherits the app's environment
	if stdin != nil {
		cmd.Stdin = stdin
		defer stdin.Close()
	} // else /dev/null: headless CLIs otherwise wait for piped input
	cmd.WaitDelay = 3 * time.Second
	var stderr tail
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		emit(Event{Kind: Error, Text: err.Error()})
		return
	}
	err = cmd.Start()
	if stdin != nil {
		stdin.Close()
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			err = fmt.Errorf("%s not found on PATH", bin)
		}
		emit(Event{Kind: Error, Text: err.Error()})
		return
	}
	finished, readErr := scan(stdout, emit, parse)
	waitErr := cmd.Wait()
	switch {
	case finished:
	case ctx.Err() != nil:
		emit(Event{Kind: Error, Text: "stopped"})
	case readErr != nil:
		emit(Event{Kind: Error, Text: "reading agent output: " + readErr.Error()})
	case waitErr != nil:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		emit(Event{Kind: Error, Text: msg})
	default:
		emit(Event{Kind: Done})
	}
}

// scan reads JSON lines until EOF; it reports whether a line ended the turn.
// Read errors return to runLines so cancellation takes precedence over a pipe
// closed by CommandContext's WaitDelay, without emitting two terminal events.
// After that it keeps draining so the child is not blocked on a full pipe.
func scan(r io.Reader, emit func(Event), parse func([]byte) ([]Event, bool)) (bool, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	finished := false
	for sc.Scan() {
		if finished {
			continue
		}
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue // banners, progress, anything that is not an event
		}
		events, done := parse(line)
		for _, e := range events {
			emit(e)
		}
		finished = done
	}
	if err := sc.Err(); err != nil && !finished {
		_, _ = io.Copy(io.Discard, r)
		return false, err
	}
	return finished, nil
}

// tail keeps the last 4 KiB written, for an error message from stderr.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.b) }

// lookPath finds bin, also in the per-user install directories a GUI app
// launched from Finder or a desktop menu does not have on its PATH.
func lookPath(bin string) string {
	if p, err := exec.LookPath(bin); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{".local/bin", "." + bin + "/bin", ".bun/bin", ".npm-global/bin", "go/bin"} {
		if p, err := exec.LookPath(filepath.Join(home, dir, bin)); err == nil {
			return p
		}
	}
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/run/current-system/sw/bin"} {
		p := dir + "/" + bin
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return bin
}

// summarize shortens a tool input or result for one line in the transcript.
func summarize(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ExtendPath adds the usual package-manager and per-user bin folders that
// exist on this device to the end of PATH. An app started from Finder or a
// desktop menu gets only /usr/bin:/bin:/usr/sbin:/sbin, and an agent that is
// a script (`#!/usr/bin/env node`: the Codex adapter, DSH, Gemini CLI,
// Cline) then cannot find its interpreter and exits at once. The
// shell's own PATH, when there is one, keeps its order in front.
func ExtendPath() {
	home, _ := os.UserHomeDir()
	path := os.Getenv("PATH")
	if userPath := installedUserPath(); userPath != "" {
		path += string(os.PathListSeparator) + userPath
	}
	os.Setenv("PATH", extendedPath(path, home, os.Getenv("USER"), func(d string) bool {
		st, err := os.Stat(d)
		return err == nil && st.IsDir()
	}))
}

func extendedPath(cur, home, user string, exists func(string) bool) string {
	have := map[string]bool{}
	parts := filepath.SplitList(cur)
	for _, p := range parts {
		have[p] = true
	}
	var dirs []string
	if home != "" {
		for _, d := range []string{".local/bin", ".bun/bin", "Library/pnpm", ".npm-global/bin", ".cargo/bin", "go/bin", ".nix-profile/bin"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
		if runtime.GOOS == "windows" {
			for _, d := range []string{"AppData/Roaming/npm", "AppData/Local/Programs/nodejs", "AppData/Local/Microsoft/WinGet/Links", "AppData/Local/cursor-agent"} {
				dirs = append(dirs, filepath.Join(home, d))
			}
		}
	}
	if user != "" {
		dirs = append(dirs, "/etc/profiles/per-user/"+user+"/bin")
	}
	dirs = append(dirs, "/run/current-system/sw/bin", "/nix/var/nix/profiles/default/bin",
		"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	for _, d := range dirs {
		if !have[d] && exists(d) {
			parts = append(parts, d)
			have[d] = true
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}
