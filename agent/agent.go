// Package agent drives coding-agent CLIs (Claude Code, opencode, …) in their
// non-interactive modes and normalizes what they stream into one Event type.
//
// Orqestra does not reimplement agents. Each Runner starts one CLI turn as a
// child process, reads its JSON lines, and emits Events; continuing a
// conversation passes the agent's own session ID back on the next turn.
// Nothing here touches the UI: callers decide which thread applies Events.
package agent

import "context"

// Kind is what an Event reports.
type Kind int

const (
	// Session carries the agent's session ID, to continue the conversation.
	Session Kind = iota
	// TextDelta appends Text to the assistant message being streamed.
	TextDelta
	// Text is a complete assistant text block (agents that do not stream
	// deltas). It replaces nothing: append it as its own paragraph.
	Text
	// Tool reports a tool call: Tool is its name, Text a short summary of
	// its input or result.
	Tool
	// Denied reports a tool the agent was not permitted to run headless.
	Denied
	// Done ends the turn. Usage and Cost are filled when the agent reports them.
	Done
	// Error ends the turn with Text as the reason.
	Error
)

// Event is one normalized piece of a turn.
type Event struct {
	Kind Kind
	Text string
	Tool string
	// Path is the file a Tool event reads or writes, from its input
	// (file_path, filePath, path); empty for other tools.
	Path      string
	SessionID string
	Usage     Usage
	CostUSD   float64
	// Cumulative marks Usage and CostUSD as the session's running totals, to
	// replace earlier figures, rather than this turn's, to add to them.
	Cumulative bool
}

// Usage counts tokens the agent reported for a turn (zero when unknown).
type Usage struct {
	Input, Output, CacheRead, CacheWrite int
}

// Request is one user turn.
type Request struct {
	Prompt string
	// Images are paths of image files sent with the prompt: Claude gets them
	// as image blocks (only with Approve, the stream-json input), opencode as
	// --file, pi as @path. The caller checks type and size (CheckImage).
	Images []string
	// Followups are messages the owner sends while this turn runs (Claude
	// only, with Approve). Claude reads them at the next tool boundary or
	// answers them as a further turn in the same process; each reports on
	// Delivered whether it reached the agent (false once the agent's input is
	// closed: the caller sends it as a new turn instead).
	Followups <-chan Followup
	// Dir is the working directory the agent runs in.
	Dir string
	// SessionID continues an earlier conversation of the same agent; empty
	// starts a new one.
	SessionID string
	// Model is passed through in the agent's own syntax; empty uses its default.
	Model string
	// ConfigDir runs the agent under another account's config directory
	// (Claude: CLAUDE_CONFIG_DIR, see ClaudeProfiles); empty inherits.
	ConfigDir string
	// Permissions overrides runner defaults for this turn only. Nil keeps the
	// runner's options (used by the CLI); desktop chats always pass a value.
	Permissions *Permissions
	// AllowedTools are Claude permission rules that run without a prompt this
	// turn (--allowedTools), e.g. "Bash(go test:*)"; see DevCommands.
	AllowedTools []string
	// System is text the host adds to the agent's instructions for this
	// turn: Claude and pi get it as --append-system-prompt on every turn
	// (it is not kept with a resumed session); opencode has no such flag,
	// so it goes before the prompt of the first turn of a new session.
	System string
	// Approve answers the permission prompts the agent would otherwise deny
	// (Claude only, see claude_approve.go). It blocks until the owner decides
	// or ctx ends; nil keeps headless behaviour, where prompts are denied.
	Approve func(ctx context.Context, r ApprovalRequest) Approval
}

type Permissions struct {
	// ClaudeMode is --permission-mode: "" (manual), "acceptEdits" or "auto".
	ClaudeMode string `json:"claude_mode,omitempty"`
	// ClaudeCommands adds the owner's dev command allowlist (with acceptEdits).
	ClaudeCommands bool `json:"claude_commands,omitempty"`
	OpencodeAuto   bool `json:"opencode_auto,omitempty"`
}

// DevCommands is the default allowlist for "Edit + perintah dev": commands
// that build, test, lint or read, and nothing that deploys, pushes, deletes
// outside the repo or reaches another host. Headless Claude denies every
// other command that would prompt (verified 23 Nov: "go version" allowed,
// "node -e" in the same turn denied).
var DevCommands = []string{
	"Bash(go build:*)", "Bash(go test:*)", "Bash(go vet:*)", "Bash(go tool mygo vet:*)", "Bash(gofmt:*)",
	"Bash(npm test:*)", "Bash(npm run test:*)", "Bash(npm run lint:*)", "Bash(npm run format:*)", "Bash(npm run build:*)",
	"Bash(npx jest:*)", "Bash(npx biome:*)", "Bash(npx tsc:*)",
	"Bash(cargo build:*)", "Bash(cargo test:*)", "Bash(cargo check:*)", "Bash(cargo clippy:*)", "Bash(cargo fmt:*)",
	"Bash(pytest:*)", "Bash(python3 -m pytest:*)", "Bash(python3 scripts/lint_notes.py:*)", "Bash(python3 scripts/lint_skills.py:*)",
	"Bash(git status:*)", "Bash(git diff:*)", "Bash(git log:*)", "Bash(git show:*)", "Bash(git branch:*)",
	"Bash(ls:*)", "Bash(rg:*)", "Bash(grep:*)", "Bash(find:*)", "Bash(wc:*)",
}

// Runner runs one turn of one agent. Run returns after the turn ends or ctx
// is cancelled; it calls emit from its own goroutine, in order, and always
// emits exactly one Done or Error last.
type Runner interface {
	ID() string
	Name() string
	Run(ctx context.Context, req Request, emit func(Event))
}

// Followup is a message sent during a running turn.
type Followup struct {
	Text      string
	Images    []string
	Delivered chan<- bool // buffered by the sender; receives exactly once
}
