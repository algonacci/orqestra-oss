package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

// Pi runs pi (pi.dev) headless:
//
//	pi -p --mode json [--session <id>] [--model provider/id] -- <prompt>
//
// The stream (docs/json.md in pi's package) starts with a session header,
// then message_update text deltas, tool_execution_* events and one
// message_end per assistant message, and ends with agent_settled.
//
// pi exits 0 when the provider fails: on 23 Nov a run against a dead
// endpoint printed four assistant messages with stopReason "error"
// ("Connection error.", one per automatic retry) and exited cleanly. The
// last assistant message's stopReason, not the exit code, decides between
// Done and Error.
//
// pi has no permission prompts in print mode: read, bash, edit and write
// run without asking (the UI says so).
type Pi struct {
	// Bin is the executable; empty finds the ID's command on PATH.
	Bin string
	// IDv and NameV name a fork with pi's flags and JSON stream (omp);
	// empty is pi itself.
	IDv, NameV string
}

// Omp is oh-my-pi, a pi fork with the same -p --mode json stream and
// --append-system-prompt (omp 18.16, 28 Nov).
var Omp = Pi{IDv: "omp", NameV: "oh-my-pi"}

func (p Pi) ID() string {
	if p.IDv != "" {
		return p.IDv
	}
	return "pi"
}

func (p Pi) Name() string {
	if p.NameV != "" {
		return p.NameV
	}
	return "pi"
}

func (p Pi) Binary() string { return p.ID() }

func (p Pi) bin() string {
	if p.Bin != "" {
		return p.Bin
	}
	return lookPath(p.ID())
}

func (p Pi) Run(ctx context.Context, req Request, emit func(Event)) {
	args := []string{"-p", "--mode", "json"}
	if req.SessionID != "" {
		args = append(args, "--session", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.System != "" {
		args = append(args, "--append-system-prompt", req.System)
	}
	args = append(args, "--")
	for _, img := range req.Images {
		args = append(args, "@"+img)
	}
	args = append(args, req.Prompt)
	parser := &piParser{}
	runLines(ctx, p.bin(), args, req.Dir, nil, func(e Event) { emit(parser.finish(parser.exited(e))) }, parser.parse)
}

// exited replaces the end of a run that stopped without agent_settled
// (omp 18.16 ends with agent_end and exit 1, 28 Nov) by the last assistant
// message's error, which says more than an exit status.
func (p *piParser) exited(e Event) Event {
	if p.failure != "" && (e.Kind == Done || (e.Kind == Error && e.Text != "stopped" && strings.HasPrefix(e.Text, "exit status"))) {
		return Event{Kind: Error, Text: p.failure}
	}
	return e
}

// Models runs `pi --list-models`: a table whose first two columns are
// provider and model, from pi's logins and models.json.
func (p Pi) Models(ctx context.Context) ([]Model, error) {
	out, err := exec.CommandContext(ctx, p.bin(), "--list-models").Output()
	if err != nil {
		return nil, err
	}
	return piModels(out), nil
}

func piModels(listing []byte) []Model {
	models := []Model{{ID: "", Label: "Default (pi config)"}}
	sc := bufio.NewScanner(bytes.NewReader(listing))
	header := true
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if header {
			header = len(f) < 2 || f[0] != "provider"
			if !header {
				continue
			}
		}
		if header || len(f) < 2 {
			continue
		}
		id := f[0] + "/" + f[1]
		models = append(models, Model{ID: id, Label: id})
	}
	return models
}

type piParser struct {
	session  string
	usage    Usage
	cost     float64
	streamed bool   // the current assistant message sent text deltas
	failure  string // the last assistant message's error; "" when it ended well
}

type piLine struct {
	Type    string `json:"type"`
	ID      string `json:"id"` // session header
	Message *struct {
		Role         string          `json:"role"`
		Content      json.RawMessage `json:"content"`
		StopReason   string          `json:"stopReason"`
		ErrorMessage string          `json:"errorMessage"`
		Usage        *struct {
			Input      int `json:"input"`
			Output     int `json:"output"`
			CacheRead  int `json:"cacheRead"`
			CacheWrite int `json:"cacheWrite"`
			Cost       struct {
				Total float64 `json:"total"`
			} `json:"cost"`
		} `json:"usage"`
	} `json:"message"`
	Event *struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	} `json:"assistantMessageEvent"`
	ToolName string          `json:"toolName"`
	Args     json.RawMessage `json:"args"`
	IsError  bool            `json:"isError"`
	Result   *struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Aborted bool `json:"aborted"`
}

func (p *piParser) parse(line []byte) ([]Event, bool) {
	var l piLine
	if err := json.Unmarshal(line, &l); err != nil {
		return nil, false
	}
	switch l.Type {
	case "session":
		if l.ID != "" && p.session == "" {
			p.session = l.ID
			return []Event{{Kind: Session, SessionID: l.ID}}, false
		}
	case "message_start":
		p.streamed = false
	case "message_update":
		if l.Event != nil && l.Event.Type == "text_delta" && l.Event.Delta != "" {
			p.streamed = true
			return []Event{{Kind: TextDelta, Text: l.Event.Delta}}, false
		}
	case "message_end":
		return p.messageEnd(l), false
	case "tool_execution_start":
		return []Event{{Kind: Tool, Tool: l.ToolName, Path: toolPath(l.Args), Text: summarize(string(l.Args), 160)}}, false
	case "tool_execution_end":
		if l.IsError && l.Result != nil {
			var msg []string
			for _, c := range l.Result.Content {
				msg = append(msg, c.Text)
			}
			return []Event{{Kind: Tool, Tool: l.ToolName, Text: "error: " + summarize(strings.Join(msg, " "), 160)}}, false
		}
	case "agent_settled":
		e := Event{Kind: Done}
		if l.Aborted {
			e = Event{Kind: Error, Text: "cancelled"}
		} else if p.failure != "" {
			e = Event{Kind: Error, Text: p.failure}
		}
		return []Event{p.finish(e)}, true
	}
	return nil, false
}

// messageEnd adds an assistant message's usage and remembers how it ended;
// text that never streamed (a provider without deltas) is sent whole.
func (p *piParser) messageEnd(l piLine) []Event {
	m := l.Message
	if m == nil || m.Role != "assistant" {
		return nil
	}
	if u := m.Usage; u != nil {
		p.usage.Input += u.Input
		p.usage.Output += u.Output
		p.usage.CacheRead += u.CacheRead
		p.usage.CacheWrite += u.CacheWrite
		p.cost += u.Cost.Total
	}
	switch m.StopReason {
	case "error", "aborted":
		p.failure = m.ErrorMessage
		if p.failure == "" {
			p.failure = "pi: " + m.StopReason
		}
		return nil
	}
	p.failure = ""
	if p.streamed {
		return nil
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(m.Content, &blocks)
	var out []Event
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			out = append(out, Event{Kind: Text, Text: b.Text})
		}
	}
	return out
}

// finish gives the terminal event the session and the run's usage.
func (p *piParser) finish(e Event) Event {
	if e.Kind == Done || e.Kind == Error {
		if e.SessionID == "" {
			e.SessionID = p.session
		}
		e.Usage, e.CostUSD = p.usage, p.cost
	}
	return e
}
