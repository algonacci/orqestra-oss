package agent

import (
	"context"
	"encoding/json"
	"time"
)

// Opencode runs opencode headless:
//
//	opencode run --format json [--session <id>] [--model provider/model] <prompt>
//
// It emits whole parts (text, tool, step) rather than token deltas, so text
// arrives as Text events, one per part.
type Opencode struct {
	// Bin is the executable; empty finds "opencode" on PATH and in ~/.opencode/bin.
	Bin string
	// Auto passes --auto: approve permissions that are not explicitly denied.
	Auto bool
}

func (Opencode) ID() string   { return "opencode" }
func (Opencode) Name() string { return "opencode" }

func (o Opencode) Binary() string {
	if o.Bin != "" {
		return o.Bin
	}
	return "opencode"
}

func (o Opencode) Run(ctx context.Context, req Request, emit func(Event)) {
	bin := o.Bin
	if bin == "" {
		bin = lookPath("opencode")
	}
	args := []string{"run", "--format", "json"}
	if req.SessionID != "" {
		args = append(args, "--session", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	auto := o.Auto
	if req.Permissions != nil {
		auto = req.Permissions.OpencodeAuto
	}
	if auto {
		args = append(args, "--auto")
	}
	for _, img := range req.Images {
		args = append(args, "--file", img)
	}
	prompt := req.Prompt
	if req.System != "" && req.SessionID == "" {
		prompt = "<host-instructions>\n" + req.System + "\n</host-instructions>\n\n" + prompt
	}
	args = append(args, "--", prompt)
	p := &opencodeParser{}
	runLines(ctx, bin, args, req.Dir, nil, func(e Event) {
		e = p.finish(e)
		if e.Kind == Done && e.SessionID != "" {
			e = withExportedUsage(bin, req.Dir, e)
		}
		emit(e)
	}, p.parse)
}

// withExportedUsage replaces a turn's streamed usage with the session totals
// from `opencode session export`. `opencode run --format json` often exits
// before printing the last step_finish, the only line that carries tokens:
// on 23 Nov a one-word reply printed step_start and text only, with the
// default model and with --model alike, while the export of the same session
// had input 16663, output 2, cache read 1416. If the export fails, the
// streamed figures (possibly zero) stay.
func withExportedUsage(bin, dir string, e Event) Event {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := newAgentCommandContext(ctx, bin, "session", "export", e.SessionID)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return e
	}
	if u, cost, ok := opencodeExportUsage(out); ok {
		e.Usage, e.CostUSD, e.Cumulative = u, cost, true
	}
	return e
}

// opencodeExportUsage reads info.tokens and info.cost, the session totals,
// from an `opencode session export` document.
func opencodeExportUsage(doc []byte) (Usage, float64, bool) {
	var d struct {
		Info *struct {
			Cost   float64 `json:"cost"`
			Tokens *struct {
				Input  int `json:"input"`
				Output int `json:"output"`
				Cache  struct {
					Read  int `json:"read"`
					Write int `json:"write"`
				} `json:"cache"`
			} `json:"tokens"`
		} `json:"info"`
	}
	if err := json.Unmarshal(doc, &d); err != nil || d.Info == nil || d.Info.Tokens == nil {
		return Usage{}, 0, false
	}
	t := d.Info.Tokens
	return Usage{Input: t.Input, Output: t.Output, CacheRead: t.Cache.Read, CacheWrite: t.Cache.Write}, d.Info.Cost, true
}

type opencodeParser struct {
	session string
	usage   Usage
	cost    float64
}

type opencodeLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Error     *struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		Message string `json:"message"`
		Data    struct {
			Message string `json:"message"`
		} `json:"data"`
	} `json:"error"`
	Part struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Tool  string `json:"tool"`
		State struct {
			Status string          `json:"status"`
			Input  json.RawMessage `json:"input"`
			Error  string          `json:"error"`
		} `json:"state"`
		Cost   float64 `json:"cost"`
		Tokens struct {
			Input  int `json:"input"`
			Output int `json:"output"`
			Cache  struct {
				Read  int `json:"read"`
				Write int `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	} `json:"part"`
}

// parse never ends the turn by itself: opencode has no final "result" line,
// so the process exiting cleanly is the end (runLines then emits Done). To
// carry usage, finish attaches the accumulated totals.
func (p *opencodeParser) parse(line []byte) ([]Event, bool) {
	var l opencodeLine
	if err := json.Unmarshal(line, &l); err != nil {
		return nil, false
	}
	var out []Event
	if l.SessionID != "" && p.session == "" {
		p.session = l.SessionID
		out = append(out, Event{Kind: Session, SessionID: l.SessionID})
	}
	switch l.Type {
	case "text":
		if l.Part.Text != "" {
			out = append(out, Event{Kind: Text, Text: l.Part.Text})
		}
	case "tool_use":
		summary := summarize(string(l.Part.State.Input), 160)
		if l.Part.State.Status == "error" {
			summary = "error: " + summarize(l.Part.State.Error, 160)
		}
		out = append(out, Event{Kind: Tool, Tool: l.Part.Tool, Path: toolPath(l.Part.State.Input), Text: summary})
	case "step_finish":
		t := l.Part.Tokens
		p.usage.Input += t.Input
		p.usage.Output += t.Output
		p.usage.CacheRead += t.Cache.Read
		p.usage.CacheWrite += t.Cache.Write
		p.cost += l.Part.Cost
	case "error":
		msg := "opencode error"
		if l.Error != nil {
			switch {
			case l.Error.Data.Message != "":
				msg = l.Error.Data.Message
			case l.Error.Message != "":
				msg = l.Error.Message
			case l.Error.Name != "":
				msg = l.Error.Name
			case l.Error.Type != "":
				msg = l.Error.Type
			}
		}
		return append(out, Event{Kind: Error, Text: msg, SessionID: p.session}), true
	}
	return out, false
}

// finish turns a clean exit into Done with the usage seen in step_finish parts.
func (p *opencodeParser) finish(e Event) Event {
	if e.Kind == Done {
		e.SessionID, e.Usage, e.CostUSD = p.session, p.usage, p.cost
	}
	return e
}
