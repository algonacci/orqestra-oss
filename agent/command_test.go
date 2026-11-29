package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func npmFixture(t *testing.T, entry, body string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "prefix with spaces")
	target := filepath.Join(dir, "node_modules", "example", entry)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "example.cmd")
	text := `IF EXIST "%dp0%\node.exe" (echo node)` + "\r\n" + `"%_prog%" "%dp0%\node_modules\example\` + entry + `" %*`
	if err := os.WriteFile(shim, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return shim, target
}

func TestNpmShimResolution(t *testing.T) {
	shim, target := npmFixture(t, "index.js", "")
	_, prefix, ok := npmCommand(shim)
	if !ok || !reflect.DeepEqual(prefix, []string{target}) {
		t.Fatalf("npm entry: %v %v", prefix, ok)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := npmCommand(shim); ok {
		t.Fatal("resolved a missing entry point")
	}
	if err := os.WriteFile(shim, []byte(`"%dp0%\node_modules\..\..\outside.js" %*`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := npmCommand(shim); ok {
		t.Fatal("resolved a path outside the npm prefix")
	}
}

func TestWindowsNpmCommandPreservesArgsAndStdin(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows npm launchers")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node not installed")
	}
	shim, _ := npmFixture(t, "index.js", `const fs = require('node:fs'); console.log(JSON.stringify({args:process.argv.slice(2),stdin:fs.readFileSync(0,'utf8')}));`)
	args := []string{"space and \"quotes\"", "& echo injected", "$(echo injected)", "%PATH%", "", "line\nbreak"}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := newAgentCommandContext(ctx, shim, args...)
	cmd.Stdin = strings.NewReader("{\"jsonrpc\":\"2.0\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("launcher: %v: %s", err, out)
	}
	var got struct {
		Args  []string `json:"args"`
		Stdin string   `json:"stdin"`
	}
	if err := json.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got.Args, args) || got.Stdin != "{\"jsonrpc\":\"2.0\"}\n" {
		t.Fatalf("args/stdin changed: %s (%v)", out, err)
	}
}

func TestNpmNativeExecutable(t *testing.T) {
	shim, target := npmFixture(t, "opencode.exe", "")
	if err := os.WriteFile(shim, []byte(`"%dp0%\node_modules\example\opencode.exe" %*`), 0o600); err != nil {
		t.Fatal(err)
	}
	program, prefix, ok := npmCommand(shim)
	if !ok || program != target || len(prefix) != 0 {
		t.Fatalf("native npm entry: %q %v %v", program, prefix, ok)
	}
}

func TestWindowsCursorLauncher(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Cursor launcher")
	}
	dir := t.TempDir()
	shim := filepath.Join(dir, "cursor-agent.cmd")
	script := filepath.Join(dir, "cursor-agent.ps1")
	if err := os.WriteFile(script, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shim, []byte(`powershell.exe -File "%SCRIPT_DIR%\cursor-agent.ps1" %*`), 0o600); err != nil {
		t.Fatal(err)
	}
	version := filepath.Join(dir, "versions", "2026.11.22-aabbcc")
	if err := os.MkdirAll(version, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"node.exe", "index.js"} {
		if err := os.WriteFile(filepath.Join(version, file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, staged := range []string{"2026.11.23-aabbcc.new", "2026.11.24-aabbcc.previous"} {
		dir := filepath.Join(dir, "versions", staged)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"node.exe", "index.js"} {
			if err := os.WriteFile(filepath.Join(dir, file), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	program, args := agentCommandArgs(shim, []string{"acp"})
	if !strings.EqualFold(filepath.Base(program), "node.exe") || len(args) != 2 || args[0] != filepath.Join(version, "index.js") || args[1] != "acp" {
		t.Fatalf("Cursor launcher: %q %v", program, args)
	}
}

func TestMissingNativeRunnerNotInstalled(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-installed.exe")
	for _, r := range []Runner{Claude{Bin: missing}, Opencode{Bin: missing}} {
		if Installed(r) || BinaryPath(r) != "" {
			t.Fatalf("missing %s reported installed", r.ID())
		}
	}
}
