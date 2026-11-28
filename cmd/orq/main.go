// Command orq drives the same agent runners as the Orqestra app from a
// terminal or another program, with a stable JSON-lines output.
//
//	orq agents [--format jsonl]
//	orq run --agent claude [--dir D] [--session ID] [--model M] [--format jsonl|text] [prompt…]
//
// The prompt is the remaining arguments, or stdin when there are none.
// Exit status: 0 the turn finished, 1 the agent reported an error,
// 2 bad usage, 130 interrupted.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
)

func main() {
	agent.ExtendPath()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, newRunner))
}

// runnerOptions are the per-agent flags; each agent reads the ones it has.
type runnerOptions struct {
	permissionMode string // claude --permission-mode
	auto           bool   // opencode --auto
}

func newRunner(id string, o runnerOptions) (agent.Runner, bool) {
	switch id {
	case "claude":
		return agent.Claude{PermissionMode: o.permissionMode}, true
	case "opencode":
		return agent.Opencode{Auto: o.auto}, true
	}
	return agent.ByID(agent.Runners(), id)
}

const usage = `orq — drive coding agents with one JSON event format

  orq agents [--format jsonl]
  orq accounts
  orq run --agent <id> [--account NAME] [--dir D] [--session ID] [--model M] [--format jsonl|text]
          [--permission-mode MODE] [--dev-commands] [--allow RULE,…] [--auto] [--no-record] [prompt…]

claude --dev-commands lets build/test/lint/read-only git commands run without a
prompt (agent.DevCommands); --allow adds Claude permission rules such as
"Bash(make test:*)". Anything else that would prompt is denied.

The prompt is the remaining arguments, or stdin. jsonl prints one event per
line: {"v":1,"kind":"session|text_delta|text|tool|denied|done|error",...}.
Continue a conversation with the session_id from the done event.
Each run is recorded in the Orqestra app's database (Run, cost, Command
Center) as session "cli:<session_id>", when the app has one on this device;
--no-record skips it.
`

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer,
	factory func(string, runnerOptions) (agent.Runner, bool)) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "agents":
		return listAgents(args[1:], stdout, stderr, factory)
	case "run":
		return runTurn(ctx, args[1:], stdin, stdout, stderr, factory)
	case "accounts":
		return listAccounts(ctx, stdout)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "orq: unknown command %q\n\n%s", args[0], usage)
	return 2
}

func listAgents(args []string, stdout, stderr io.Writer, factory func(string, runnerOptions) (agent.Runner, bool)) int {
	fs := flag.NewFlagSet("agents", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "text or jsonl")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	for _, r := range agent.Runners() {
		r, _ = factory(r.ID(), runnerOptions{})
		installed := agent.Installed(r)
		if *format == "jsonl" {
			b, _ := json.Marshal(map[string]any{"v": agent.WireVersion, "id": r.ID(), "name": r.Name(), "on_path": installed})
			fmt.Fprintln(stdout, string(b))
		} else {
			state := "on PATH"
			if !installed {
				state = "not on PATH (the app also looks in per-user install dirs)"
			}
			fmt.Fprintf(stdout, "%-10s %-12s %s\n", r.ID(), r.Name(), state)
		}
	}
	return 0
}

// listAccounts prints the Claude profiles and the account behind each.
func listAccounts(ctx context.Context, stdout io.Writer) int {
	home, _ := os.UserHomeDir()
	profiles := agent.ClaudeProfiles(home)
	type row struct {
		p   agent.ClaudeProfile
		lim agent.ClaudeLimits
	}
	rows := make([]row, len(profiles))
	done := make(chan int)
	for i, p := range profiles { // parallel: /usage costs no quota but takes seconds
		go func() {
			p = agent.Claude{}.Status(ctx, p)
			lim := agent.ClaudeLimits{Session: -1, Week: -1}
			if p.LoggedIn {
				lim, _ = agent.Claude{}.Limits(ctx, p)
			}
			rows[i] = row{p, lim}
			done <- i
		}()
	}
	for range profiles {
		<-done
	}
	limits := map[string]agent.ClaudeLimits{}
	for _, r := range rows {
		state := "not signed in"
		if r.p.LoggedIn {
			state = r.p.Email + " (" + r.p.Plan + ")"
		}
		usage := "-"
		if r.lim.Known() {
			usage = fmt.Sprintf("5h %d%% · 7d %d%%", r.lim.Session, r.lim.Week)
			limits[r.p.Name] = r.lim
		}
		fmt.Fprintf(stdout, "%-12s %-38s %s\n", r.p.Name, state, usage)
	}
	ps := make([]agent.ClaudeProfile, len(rows))
	for i, r := range rows {
		ps[i] = r.p
	}
	if best, ok := agent.Roomiest(ps, limits); ok {
		fmt.Fprintf(stdout, "\nmost room: %s\n", best)
	}
	return 0
}

func runTurn(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer,
	factory func(string, runnerOptions) (agent.Runner, bool)) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	agentID := fs.String("agent", "claude", "agent id (see orq agents)")
	dir := fs.String("dir", ".", "working directory the agent runs in")
	session := fs.String("session", "", "continue this agent session")
	model := fs.String("model", "", "model, in the agent's own syntax")
	format := fs.String("format", "jsonl", "jsonl (one event per line) or text")
	account := fs.String("account", "", "claude: profile name (see orq accounts)")
	var opts runnerOptions
	fs.StringVar(&opts.permissionMode, "permission-mode", "", "claude: --permission-mode (e.g. acceptEdits)")
	fs.BoolVar(&opts.auto, "auto", false, "opencode: auto-approve permissions not explicitly denied")
	devCommands := fs.Bool("dev-commands", false, "claude: allow build/test/lint/read-only git commands")
	allow := fs.String("allow", "", "claude: extra --allowedTools rules, comma-separated")
	noRecord := fs.Bool("no-record", false, "do not record the run in the Orqestra app's database")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "jsonl" && *format != "text" {
		fmt.Fprintf(stderr, "orq: --format must be jsonl or text\n")
		return 2
	}
	r, ok := factory(*agentID, opts)
	if !ok {
		fmt.Fprintf(stderr, "orq: unknown agent %q (see orq agents)\n", *agentID)
		return 2
	}
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		b, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
		if err != nil {
			fmt.Fprintf(stderr, "orq: reading prompt: %v\n", err)
			return 2
		}
		prompt = strings.TrimSpace(string(b))
	}
	if prompt == "" {
		fmt.Fprintf(stderr, "orq: empty prompt\n")
		return 2
	}
	abs, err := filepath.Abs(*dir)
	if err == nil {
		var st os.FileInfo
		if st, err = os.Stat(abs); err == nil && !st.IsDir() {
			err = errors.New("not a directory")
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "orq: --dir %s: %v\n", *dir, err)
		return 2
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	var last agent.Event
	tw := &textWriter{out: stdout, err: stderr}
	var configDir string
	if *account != "" {
		home, _ := os.UserHomeDir()
		for _, p := range agent.ClaudeProfiles(home) {
			if p.Name == *account {
				configDir = p.Dir
			}
		}
		if configDir == "" {
			fmt.Fprintf(stderr, "orq: unknown claude account %q (see orq accounts)\n", *account)
			return 2
		}
	}
	var allowed []string
	if *devCommands {
		allowed = append(allowed, agent.DevCommands...)
	}
	for _, rule := range strings.Split(*allow, ",") {
		if rule = strings.TrimSpace(rule); rule != "" {
			allowed = append(allowed, rule)
		}
	}
	started := time.Now()
	sessionID := *session
	r.Run(ctx, agent.Request{Prompt: prompt, Dir: abs, SessionID: *session, Model: *model, ConfigDir: configDir, AllowedTools: allowed}, func(e agent.Event) {
		last = e
		if e.SessionID != "" {
			sessionID = e.SessionID
		}
		if *format == "jsonl" {
			_ = enc.Encode(e.ToWire(r.ID()))
			return
		}
		tw.write(e)
	})
	if !*noRecord {
		if err := recordRun(ctx, r.ID(), sessionID, *model, *account, prompt, last, started); err != nil {
			fmt.Fprintf(stderr, "orq: run not recorded in Orqestra: %v\n", err)
		}
	}
	switch {
	case last.Kind == agent.Done:
		return 0
	case ctx.Err() != nil:
		return 130
	default:
		return 1
	}
}

// textWriter is the human format: assistant text on stdout, everything else
// (tools, session, usage, errors) on stderr so stdout pipes cleanly.
type textWriter struct {
	out, err io.Writer
	open     bool // streamed text without a trailing newline yet
}

func (w *textWriter) endLine() {
	if w.open {
		fmt.Fprintln(w.out)
		w.open = false
	}
}

func (w *textWriter) write(e agent.Event) {
	switch e.Kind {
	case agent.TextDelta:
		fmt.Fprint(w.out, e.Text)
		w.open = !strings.HasSuffix(e.Text, "\n")
	case agent.Text:
		w.endLine()
		fmt.Fprintln(w.out, e.Text)
	case agent.Tool:
		w.endLine()
		fmt.Fprintf(w.err, "· %s %s\n", e.Tool, e.Text)
	case agent.Denied:
		w.endLine()
		fmt.Fprintf(w.err, "· denied %s (headless)\n", e.Tool)
	case agent.Done:
		w.endLine()
		fmt.Fprintf(w.err, "· done session=%s in=%d out=%d cache_read=%d cost=$%.4f\n",
			e.SessionID, e.Usage.Input+e.Usage.CacheWrite, e.Usage.Output, e.Usage.CacheRead, e.CostUSD)
	case agent.Error:
		w.endLine()
		fmt.Fprintf(w.err, "· error: %s\n", e.Text)
	}
}
