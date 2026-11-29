package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// WireVersion is the version of the JSON event format below. Bump it when a
// field changes meaning or disappears; adding a field does not need a bump.
const WireVersion = 1

var kindNames = [...]string{
	Session:   "session",
	TextDelta: "text_delta",
	Text:      "text",
	Tool:      "tool",
	Denied:    "denied",
	Done:      "done",
	Error:     "error",
}

func (k Kind) String() string {
	if int(k) >= 0 && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// ParseKind is the inverse of Kind.String.
func ParseKind(s string) (Kind, bool) {
	for i, n := range kindNames {
		if n == s {
			return Kind(i), true
		}
	}
	return 0, false
}

// Wire is one Event as JSON: the contract for `orq run --format jsonl` and,
// later, the daemon API. Empty fields are omitted.
type Wire struct {
	V         int     `json:"v"`
	Kind      string  `json:"kind"`
	Agent     string  `json:"agent,omitempty"`
	Text      string  `json:"text,omitempty"`
	Tool      string  `json:"tool,omitempty"`
	SessionID string  `json:"session_id,omitempty"`
	Usage     *Usage  `json:"usage,omitempty"`
	CostUSD   float64 `json:"cost_usd,omitempty"`
	// Cumulative: usage and cost are session totals, not this turn's.
	Cumulative bool `json:"cumulative,omitempty"`
}

// MarshalJSON gives Usage snake_case keys in the wire format.
func (u Usage) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Input      int `json:"input"`
		Output     int `json:"output"`
		CacheRead  int `json:"cache_read"`
		CacheWrite int `json:"cache_write"`
	}{u.Input, u.Output, u.CacheRead, u.CacheWrite})
}

// UnmarshalJSON reads the wire keys back.
func (u *Usage) UnmarshalJSON(b []byte) error {
	var w struct {
		Input      int `json:"input"`
		Output     int `json:"output"`
		CacheRead  int `json:"cache_read"`
		CacheWrite int `json:"cache_write"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*u = Usage{w.Input, w.Output, w.CacheRead, w.CacheWrite}
	return nil
}

// ToWire converts an Event for one agent.
func (e Event) ToWire(agentID string) Wire {
	w := Wire{V: WireVersion, Kind: e.Kind.String(), Agent: agentID, Text: e.Text, Tool: e.Tool,
		SessionID: e.SessionID, CostUSD: e.CostUSD, Cumulative: e.Cumulative}
	if e.Usage != (Usage{}) {
		u := e.Usage
		w.Usage = &u
	}
	return w
}

// Runners lists every agent Orqestra knows, in the order the UI shows them.
// New agents go at the end; chats refer to them by ID. Installed tells
// which of them this device has.
func Runners() []Runner {
	return []Runner{Claude{}, Opencode{}, Pi{}, Omp, Gemini, Antigravity, Kimi, Codex, Qwen, Goose, DSH, Cursor, Cline, CommandCode}
}

// Installed reports whether r's command is on this device (on PATH or in
// the per-user install folders lookPath checks). Runners that do not name
// a command count as installed.
func Installed(r Runner) bool {
	if _, ok := r.(interface{ Binary() string }); !ok {
		return true
	}
	return BinaryPath(r) != ""
}

// BinaryPath is the file runner r starts on this device, found as
// Installed finds it; "" when it is missing. A runner that names no binary
// (Claude, opencode) is looked up by its ID, for display only: Installed
// still counts it as present.
func BinaryPath(r Runner) string {
	bin := r.ID()
	if b, ok := r.(interface{ Binary() string }); ok {
		bin = b.Binary()
	}
	p := lookPath(bin)
	if !strings.ContainsAny(p, `/\`) {
		return ""
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return ""
	}
	return p
}

// ByID finds a runner by its ID.
func ByID(runners []Runner, id string) (Runner, bool) {
	for _, r := range runners {
		if r.ID() == id {
			return r, true
		}
	}
	return nil, false
}
