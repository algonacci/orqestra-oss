package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Asking the owner instead of denying. Claude Code's print mode can hand its
// permission prompts to the host (the protocol the Agent SDK uses):
//
//	claude -p --input-format stream-json --output-format stream-json
//	       --permission-prompts host --permission-prompt-tool stdio
//
// The prompt goes in as a user message on stdin. When a tool needs approval
// Claude prints {"type":"control_request","request":{"subtype":"can_use_tool",
// ...}} and waits; the host writes {"type":"control_response",...} back with
// "allow" or "deny". Verified 23 Nov (Claude Code 2.1.330, haiku): allow ran
// `node -e`, deny came back to the model as a tool error with our message,
// and closing stdin after the result line ends the process (exit 0).

// ApprovalRequest is one permission prompt.
type ApprovalRequest struct {
	Tool    string          // tool name, e.g. "Bash", "Edit"
	Summary string          // the command or file, one line
	Reason  string          // Claude's reason for asking
	Input   json.RawMessage // the tool input as Claude sent it
	// Rules are the permission rules Claude suggests for allowing this again
	// ("Bash(npm run e2e)"), in --allowedTools syntax.
	Rules []string
}

// Approval is the owner's answer. Always allows the suggested rules for the
// rest of this turn as well; keeping them for later turns is the caller's.
type Approval struct {
	Allow  bool
	Always bool
}

// DeniedMessage is what Claude is told when the owner refuses.
const DeniedMessage = "Denied by the owner in Orqestra. Do not try another way to do the same thing; ask first."

func (c Claude) runAsking(ctx context.Context, bin string, rest []string, req Request, emit func(Event)) {
	args := append([]string{"-p", "--input-format", "stream-json",
		"--permission-prompts", "host", "--permission-prompt-tool", "stdio"}, rest...)
	r, w, err := os.Pipe()
	if err != nil {
		emit(Event{Kind: Error, Text: err.Error()})
		return
	}
	var mu sync.Mutex
	closed := false
	send := func(v any) {
		b, _ := json.Marshal(v)
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			_, _ = w.Write(append(b, '\n'))
		}
	}
	closeIn := func() {
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			closed = true
			w.Close()
		}
	}
	defer closeIn()
	// The first message can be megabytes (base64 images): far more than a
	// pipe buffer holds before the child starts reading. Write it from its
	// own goroutine, outside the mutex, so a child that never starts cannot
	// leave closeIn waiting: closing w ends the write with an error.
	first, err := userMessage(req)
	if err != nil {
		w.Close()
		r.Close()
		emit(Event{Kind: Error, Text: err.Error()})
		return
	}
	go func() { _, _ = w.Write(append(first, '\n')) }()
	// Follow-ups go in as further user messages while input is open.
	stopFollow := make(chan struct{})
	defer close(stopFollow)
	if req.Followups != nil {
		go func() {
			for {
				select {
				case <-stopFollow:
					return
				case <-ctx.Done():
					return
				case f := <-req.Followups:
					msg, err := userMessage(Request{Prompt: f.Text, Images: f.Images})
					ok := false
					if err == nil {
						mu.Lock()
						if !closed {
							_, werr := w.Write(append(msg, '\n'))
							ok = werr == nil
						}
						mu.Unlock()
					}
					if f.Delivered != nil {
						f.Delivered <- ok
					}
				}
			}
		}()
	}

	// A follow-up that arrives while Claude writes its final answer becomes
	// a further turn with its own result (tested live 24 Nov): the run ends
	// when the process exits, not at the first result. Each result closes
	// input (messages already written are still answered); usage is summed
	// per result, total_cost_usd is already the process total.
	p := &claudeParser{}
	var final *Event
	parse := func(line []byte) ([]Event, bool) {
		if bytes.Contains(line, []byte(`"control_request"`)) {
			if resp, ok := answerControl(ctx, line, req.Approve); ok {
				send(resp)
			}
			return nil, false
		}
		events, done := p.parse(line)
		if !done {
			return events, false
		}
		closeIn() // EOF: the process exits once queued messages are answered
		last := events[len(events)-1]
		if last.Kind != Done {
			return events, true // an error ends the run at once
		}
		if final == nil {
			final = &Event{Kind: Done}
		}
		final.SessionID, final.CostUSD = last.SessionID, last.CostUSD
		final.Usage.Input += last.Usage.Input
		final.Usage.Output += last.Usage.Output
		final.Usage.CacheRead += last.Usage.CacheRead
		final.Usage.CacheWrite += last.Usage.CacheWrite
		return events[:len(events)-1], false
	}
	runLinesStdin(ctx, bin, args, req.Dir, claudeEnv(req.ConfigDir), r, func(e Event) {
		if e.Kind == Done && final != nil {
			e = *final // the clean exit after one or more results
		}
		emit(e)
	}, parse)
}

type controlRequest struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype     string          `json:"subtype"`
		ToolName    string          `json:"tool_name"`
		Input       json.RawMessage `json:"input"`
		Description string          `json:"description"`
		Reason      string          `json:"decision_reason"`
		Suggestions []suggestion    `json:"permission_suggestions"`
	} `json:"request"`
}

type suggestion struct {
	Type  string `json:"type"`
	Rules []struct {
		ToolName    string `json:"toolName"`
		RuleContent string `json:"ruleContent,omitempty"`
	} `json:"rules"`
	Behavior    string `json:"behavior"`
	Destination string `json:"destination"`
}

// answerControl turns one control_request line into its response; ok is
// false for a line that is not a request.
func answerControl(ctx context.Context, line []byte, approve func(context.Context, ApprovalRequest) Approval) (any, bool) {
	var cr controlRequest
	if json.Unmarshal(line, &cr) != nil || cr.Type != "control_request" || cr.RequestID == "" {
		return nil, false
	}
	reply := func(body map[string]any) any {
		return map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "success", "request_id": cr.RequestID, "response": body}}
	}
	if cr.Request.Subtype != "can_use_tool" {
		return map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "error", "request_id": cr.RequestID, "error": "orqestra: unsupported control request " + cr.Request.Subtype}}, true
	}
	ar := ApprovalRequest{Tool: cr.Request.ToolName, Input: cr.Request.Input, Reason: cr.Request.Reason,
		Summary: approvalSummary(cr.Request.ToolName, cr.Request.Input, cr.Request.Description)}
	var session []suggestion
	for _, s := range cr.Request.Suggestions {
		if s.Type != "addRules" || s.Behavior != "allow" {
			continue
		}
		for _, r := range s.Rules {
			rule := r.ToolName
			if r.RuleContent != "" {
				rule += "(" + r.RuleContent + ")"
			}
			ar.Rules = append(ar.Rules, rule)
		}
		s.Destination = "session" // never written to the repo's settings
		session = append(session, s)
	}
	ans := approve(ctx, ar)
	if ctx.Err() != nil || !ans.Allow {
		return reply(map[string]any{"behavior": "deny", "message": DeniedMessage}), true
	}
	input := cr.Request.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	body := map[string]any{"behavior": "allow", "updatedInput": input}
	if ans.Always && len(session) > 0 {
		body["updatedPermissions"] = session
	}
	return reply(body), true
}

// approvalSummary is the one line the owner decides on: the command for
// Bash, the file for edits, else the description or the raw input.
func approvalSummary(tool string, input json.RawMessage, description string) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	for _, k := range []string{"command", "file_path", "path", "url", "pattern"} {
		if v, ok := in[k].(string); ok && v != "" {
			return summarize(v, 400)
		}
	}
	if description != "" {
		return summarize(description, 400)
	}
	return summarize(string(input), 400)
}

// userMessage is the stream-json user message for req: the prompt alone, or
// a text block followed by one image block per image.
func userMessage(req Request) ([]byte, error) {
	var content any = req.Prompt
	if len(req.Images) > 0 {
		blocks := []map[string]any{{"type": "text", "text": req.Prompt}}
		for _, p := range req.Images {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("gambar %s: %w", filepath.Base(p), err)
			}
			mt, err := ImageType(p, b)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, map[string]any{"type": "image",
				"source": map[string]any{"type": "base64", "media_type": mt, "data": base64.StdEncoding.EncodeToString(b)}})
		}
		content = blocks
	}
	return json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
}
