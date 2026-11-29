package agent

import (
	"context"
	"encoding/json"
	"strings"
)

// Claude runs Claude Code headless:
//
//	claude -p <prompt> --output-format stream-json --verbose --include-partial-messages [--resume <id>]
//
// Without a TTY nobody can answer a permission prompt: tools that need one
// are denied and reported in permission_denials (Denied events), unless the
// request carries Approve, which routes the prompts to the host
// (claude_approve.go).
type Claude struct {
	// Bin is the executable; empty finds "claude" on PATH and in ~/.local/bin.
	Bin string
	// PermissionMode is passed as --permission-mode when set (e.g. "acceptEdits").
	PermissionMode string
}

func (Claude) ID() string   { return "claude" }
func (Claude) Name() string { return "Claude Code" }

func (c Claude) Binary() string {
	if c.Bin != "" {
		return c.Bin
	}
	return "claude"
}

func (c Claude) Run(ctx context.Context, req Request, emit func(Event)) {
	bin := c.Bin
	if bin == "" {
		bin = lookPath("claude")
	}
	args := []string{"-p", req.Prompt, "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	mode := c.PermissionMode
	if req.Permissions != nil {
		mode = req.Permissions.ClaudeMode
		if mode == "" {
			mode = "manual"
		}
	}
	if mode != "" {
		args = append(args, "--permission-mode", mode)
	}
	if len(req.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(req.AllowedTools, ","))
	}
	if req.System != "" {
		args = append(args, "--append-system-prompt", req.System)
	}
	if req.Approve != nil {
		c.runAsking(ctx, bin, args[2:], req, emit) // the prompt goes on stdin instead
		return
	}
	p := &claudeParser{}
	runLines(ctx, bin, args, req.Dir, claudeEnv(req.ConfigDir), emit, p.parse)
}

type claudeParser struct{ streamed bool }

type claudeLine struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	SessionID string `json:"session_id"`
	Event     struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	Message struct {
		Content []struct {
			Type    string          `json:"type"`
			Text    string          `json:"text"`
			Name    string          `json:"name"`
			Input   json.RawMessage `json:"input"`
			Content json.RawMessage `json:"content"`
		} `json:"content"`
	} `json:"message"`
	IsError bool    `json:"is_error"`
	Result  string  `json:"result"`
	Cost    float64 `json:"total_cost_usd"`
	Usage   struct {
		Input      int `json:"input_tokens"`
		Output     int `json:"output_tokens"`
		CacheRead  int `json:"cache_read_input_tokens"`
		CacheWrite int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	Denials []struct {
		ToolName string `json:"tool_name"`
	} `json:"permission_denials"`
}

func (p *claudeParser) parse(line []byte) ([]Event, bool) {
	var l claudeLine
	if err := json.Unmarshal(line, &l); err != nil {
		return nil, false
	}
	switch l.Type {
	case "system":
		if l.Subtype == "init" && l.SessionID != "" {
			return []Event{{Kind: Session, SessionID: l.SessionID}}, false
		}
	case "stream_event":
		if l.Event.Type == "content_block_delta" && l.Event.Delta.Type == "text_delta" {
			p.streamed = true
			return []Event{{Kind: TextDelta, Text: l.Event.Delta.Text}}, false
		}
	case "assistant":
		var out []Event
		for _, b := range l.Message.Content {
			switch b.Type {
			case "tool_use":
				out = append(out, Event{Kind: Tool, Tool: b.Name, Path: toolPath(b.Input), Text: summarize(string(b.Input), 160)})
			case "text":
				// Already shown as deltas when partial messages stream.
				if !p.streamed && b.Text != "" {
					out = append(out, Event{Kind: Text, Text: b.Text})
				}
			}
		}
		p.streamed = false
		return out, false
	case "result":
		var out []Event
		for _, d := range l.Denials {
			out = append(out, Event{Kind: Denied, Tool: d.ToolName})
		}
		if l.IsError || l.Subtype != "success" {
			msg := l.Result
			if msg == "" {
				msg = l.Subtype
			}
			return append(out, Event{Kind: Error, Text: msg, SessionID: l.SessionID}), true
		}
		return append(out, Event{Kind: Done, SessionID: l.SessionID, CostUSD: l.Cost, Usage: Usage{
			Input: l.Usage.Input, Output: l.Usage.Output, CacheRead: l.Usage.CacheRead, CacheWrite: l.Usage.CacheWrite,
		}}), true
	}
	return nil, false
}
