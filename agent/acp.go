package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ACP runs any agent that speaks the Agent Client Protocol
// (agentclientprotocol.com): JSON-RPC 2.0, one message per line, over the
// agent's stdin and stdout. Orqestra is the client, as Zed is.
//
// One turn is one process, like the other runners:
//
//	initialize → session/new | session/load → [set model] → session/prompt
//
// session/update notifications stream the answer (agent_message_chunk),
// tool calls (tool_call, tool_call_update) and usage (usage_update); the
// session/prompt response ends the turn with a stopReason and, for some
// agents, token usage. session/load replays the conversation as updates
// first: those are history, not this turn, and are dropped. When a tool
// needs approval the agent sends session/request_permission and waits.
//
// Shapes verified live 28 Nov against opencode 2.0.22 (`opencode acp`, a
// shell tool call, usage in the prompt response), kimi 1.9.0 (`kimi acp`)
// and gemini-cli 0.46.0 (`gemini --acp`, initialize only: not logged in).
//
// ACP has no system-prompt field: Request.System goes before the prompt of
// the first turn of a new session, as with opencode's own runner.
type ACP struct {
	IDv, NameV string
	// Bin is the executable; Args start its ACP server. AltBins are other
	// names the same CLI is installed under (Cursor: cursor-agent or agent).
	Bin     string
	AltBins []string
	Args    []string
	// AuthMethod, when set, is sent as authenticate's methodId after
	// initialize (Cursor: cursor_login, which uses `cursor-agent login`).
	AuthMethod string
	// ModelFlag passes Request.Model on the command line (gemini -m);
	// empty sets it through the protocol after the session starts.
	ModelFlag string
	// Login is how the owner signs in when the agent reports it is not
	// authenticated, shown in the error.
	Login  string
	Titles bool
}

func (a ACP) ID() string   { return a.IDv }
func (a ACP) Name() string { return a.NameV }

// Binary is the first of Bin and AltBins found on this device, else Bin.
func (a ACP) Binary() string {
	for _, b := range append([]string{a.Bin}, a.AltBins...) {
		if strings.ContainsAny(lookPath(b), `/\`) {
			return b
		}
	}
	return a.Bin
}

// The ACP agents Orqestra knows. Each needs its CLI installed and signed
// in; the app lists only the ones on this device.
var (
	Gemini = ACP{IDv: "gemini", NameV: "Gemini CLI", Bin: "gemini", Args: []string{"--acp"}, ModelFlag: "-m", Login: "run `gemini` once in a terminal and choose how to sign in"}
	Kimi   = ACP{IDv: "kimi", NameV: "Kimi CLI", Bin: "kimi", Args: []string{"acp"}, Login: "run `kimi login` in a terminal"}
	Qwen   = ACP{IDv: "qwen", NameV: "Qwen Code", Bin: "qwen", Args: []string{"--acp"}, ModelFlag: "-m", Login: "run `qwen` once in a terminal"}
	Goose  = ACP{IDv: "goose", NameV: "Goose", Bin: "goose", Args: []string{"acp"}, Login: "run `goose configure` in a terminal"}
	// Antigravity's CLI (agy) is a separate agent from Gemini CLI, with its
	// own models.
	Antigravity = ACP{IDv: "agy", NameV: "Antigravity", Bin: "agy", Args: []string{"acp"}, Login: "run `agy` once in a terminal and sign in"}
	// DSH (DeepSeek Harness) serves ACP from its shipped "acp" profile. That
	// profile's acp plugin picks the deepseek-official provider (needs
	// DEEPSEEK_API_KEY) unless ~/.dsh/profiles/acp/cordis.patch.yml sets
	// another (docs/agents.md).
	DSH = ACP{IDv: "dsh", NameV: "DSH", Bin: "dsh", Args: []string{"--profile", "acp"}, Login: "run `dsh tui` once in a terminal and set up a provider"}
	// Cursor's CLI serves ACP with `cursor-agent acp`; its installer also
	// names it `agent` (ACP registry, cursor.com/docs/cli/acp). It wants
	// authenticate(cursor_login) after initialize, and asks the owner
	// through its blocking extensions cursor/ask_question and
	// cursor/create_plan (askQuestion, createPlan).
	Cursor = ACP{IDv: "cursor", NameV: "Cursor CLI", Bin: "cursor-agent", AltBins: []string{"agent"}, Args: []string{"acp"}, AuthMethod: "cursor_login", Login: "run `cursor-agent login` in a terminal"}
	// Cline CLI 3.x: `cline --acp` (docs.cline.bot/usage/acp); credentials
	// from `cline auth`, or CLINE_API_KEY.
	Cline = ACP{IDv: "cline", NameV: "Cline", Bin: "cline", Args: []string{"--acp"}, Login: "run `cline auth` in a terminal"}
	// Command Code (`cmd`) has no ACP server of its own: the community
	// adapter commandcode-acp (github.com/tariqwest/commandcode-acp) drives
	// `cmd -p`, as codex-acp does for Codex.
	CommandCode = ACP{IDv: "commandcode", NameV: "Command Code", Bin: "commandcode-acp", Login: "install commandcode-acp and run `cmd login` in a terminal"}
	// Codex speaks ACP through the adapter @agentclientprotocol/codex-acp
	// (it replaced @zed-industries/codex-acp; it bundles Codex and uses the
	// ChatGPT login in ~/.codex; CODEX_PATH runs another Codex binary).
	Codex = ACP{IDv: "codex", NameV: "Codex", Bin: "codex-acp", Login: "run `codex login` in a terminal", Titles: true}
)

const acpProtocolVersion = 1

func (a ACP) Run(ctx context.Context, req Request, emit func(Event)) {
	t, err := a.start(ctx, req.Dir, req.Model)
	if err != nil {
		emit(Event{Kind: Error, Text: err.Error()})
		return
	}
	defer t.close()
	t.mu.Lock()
	t.approve, t.ask, t.emit = req.Approve, req.Ask, emit
	t.mu.Unlock()
	e := t.turn(ctx, req)
	if e.Kind == Error && ctx.Err() != nil {
		e = Event{Kind: Error, Text: "stopped"}
	}
	if e.Kind == Error && !strings.Contains(e.Text, "stderr:") {
		if s := strings.TrimSpace(t.stderr.String()); s != "" && e.Text != "stopped" {
			e.Text += "\nstderr: " + summarize(s, 600)
		}
	}
	e.SessionID = t.session
	// usage_update's cost is a running session total on some agents and
	// absent on others; only the prompt response's tokens are reported.
	e.Usage = t.usage
	t.mu.Lock()
	if len(t.models) > 0 {
		acpModels.Store(t.a.IDv, append([]Model(nil), t.models...))
	}
	t.mu.Unlock()
	if a.Titles && req.SessionID == "" && e.Kind == Done {
		t.awaitTitle(ctx)
	}
	t.mu.Lock()
	t.emit = nil
	t.mu.Unlock()
	emit(e)
}

func (t *acpConn) awaitTitle(ctx context.Context) {
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-t.titleReady:
	case <-t.readDone:
	case <-ctx.Done():
	case <-timer.C:
	}
}

// acpConn is one running ACP agent.
type acpConn struct {
	a      ACP
	cmd    *exec.Cmd
	stdin  interface{ Write([]byte) (int, error) }
	stderr tail

	mu      sync.Mutex
	nextID  int
	waiting map[int]chan acpMsg
	dead    error // set when stdout ends

	session string
	loading bool // session/load is replaying history
	emit    func(Event)
	approve func(context.Context, ApprovalRequest) Approval
	ask     func(context.Context, Ask) AskAnswer
	ctx     context.Context

	caps struct {
		LoadSession bool `json:"loadSession"`
		Prompt      struct {
			Image bool `json:"image"`
		} `json:"promptCapabilities"`
		// Session.Resume (session/resume) continues a session without
		// replaying it, for agents without loadSession (DSH).
		Session struct {
			Resume *struct{} `json:"resume"`
			Close  *struct{} `json:"close"`
		} `json:"sessionCapabilities"`
	}
	authMethods []struct {
		Name string `json:"name"`
	}
	models []Model // from session/new, load or resume, or config updates, for Models
	cfgOpt string  // id of the model config option, when the agent has one
	// listed are the model IDs of models.availableModels, which take
	// session/set_model; cfgValues those of the model config option, which
	// take set_config_option. agy lists both, with different IDs
	// (gemini-3.8-flash-high vs gemini-3.8-flash).
	listed, cfgValues map[string]bool
	tools             map[string]*acpTool
	output            bool // the turn produced text or a tool call
	titleReady        chan struct{}
	readDone          chan struct{}
	titled            bool
	usage             Usage
}

type acpMsg struct {
	ID     *json.RawMessage `json:"id,omitempty"`
	Method string           `json:"method,omitempty"`
	Params json.RawMessage  `json:"params,omitempty"`
	Result json.RawMessage  `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type acpTool struct {
	title, kind string
	input       json.RawMessage
	path        string
	shown       bool
}

func (a ACP) start(ctx context.Context, dir, model string) (*acpConn, error) {
	args := append([]string(nil), a.Args...)
	if model != "" && a.ModelFlag != "" {
		args = append(args, a.ModelFlag, model)
	}
	// The process outlives ctx by a moment so a cancelled turn can send
	// session/cancel; close kills it.
	cmd := newAgentCommand(a.Binary(), args...)
	cmd.WaitDelay = 3 * time.Second
	cmd.Dir = dir
	t := &acpConn{a: a, cmd: cmd, waiting: map[int]chan acpMsg{}, tools: map[string]*acpTool{}, ctx: ctx, titleReady: make(chan struct{}), readDone: make(chan struct{})}
	cmd.Stderr = &t.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s not found on PATH", a.Bin)
		}
		return nil, err
	}
	t.stdin = in
	go t.read(out)
	return t, nil
}

func (t *acpConn) close() {
	if c, ok := t.stdin.(interface{ Close() error }); ok {
		_ = c.Close()
	}
	done := make(chan struct{})
	go func() { _ = t.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = t.cmd.Process.Kill()
		<-done
	}
}

func (t *acpConn) write(v any) {
	b, _ := json.Marshal(v)
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = t.stdin.Write(append(b, '\n'))
}

// call sends a request and waits for its response.
func (t *acpConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	t.mu.Lock()
	if t.dead != nil {
		t.mu.Unlock()
		return nil, t.dead
	}
	t.nextID++
	id := t.nextID
	ch := make(chan acpMsg, 1)
	t.waiting[id] = ch
	t.mu.Unlock()
	t.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, t.deadErr()
		}
		if m.Error != nil {
			return nil, &acpError{Code: m.Error.Code, Message: m.Error.Message}
		}
		return m.Result, nil
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.waiting, id)
		t.mu.Unlock()
		return nil, ctx.Err()
	}
}

type acpError struct {
	Code    int
	Message string
}

func (e *acpError) Error() string { return e.Message }

func (t *acpConn) deadErr() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dead
}

// read dispatches every line from the agent until its stdout ends.
func (t *acpConn) read(r interface{ Read([]byte) (int, error) }) {
	defer close(t.readDone)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var m acpMsg
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && m.ID != nil:
			go t.request(m) // may block on the owner
		case m.Method != "":
			t.notify(m)
		case m.ID != nil:
			var id int
			if json.Unmarshal(*m.ID, &id) == nil {
				t.mu.Lock()
				ch := t.waiting[id]
				delete(t.waiting, id)
				t.mu.Unlock()
				if ch != nil {
					ch <- m
				}
			}
		}
	}
	err := errors.New(t.a.NameV + " stopped")
	if s := strings.TrimSpace(t.stderr.String()); s != "" {
		err = fmt.Errorf("%s stopped\nstderr: %s", t.a.NameV, summarize(s, 600))
	}
	t.mu.Lock()
	t.dead = err
	for id, ch := range t.waiting {
		close(ch)
		delete(t.waiting, id)
	}
	t.mu.Unlock()
}

func (t *acpConn) reply(id *json.RawMessage, result any) {
	t.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// request answers the agent's requests to the client. Orqestra declares no
// file system or terminal capability, so only permission prompts arrive.
func (t *acpConn) request(m acpMsg) {
	switch m.Method {
	case "session/request_permission":
	case "cursor/ask_question":
		t.askQuestion(m)
		return
	case "cursor/create_plan":
		t.createPlan(m)
		return
	default:
		t.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
		return
	}
	var p struct {
		ToolCall struct {
			ToolCallID string          `json:"toolCallId"`
			Title      string          `json:"title"`
			Kind       string          `json:"kind"`
			RawInput   json.RawMessage `json:"rawInput"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(m.Params, &p)
	tc := p.ToolCall
	t.mu.Lock()
	if known := t.tools[tc.ToolCallID]; known != nil {
		if tc.Title == "" {
			tc.Title = known.title
		}
		if tc.Kind == "" {
			tc.Kind = known.kind
		}
		if len(tc.RawInput) == 0 {
			tc.RawInput = known.input
		}
	}
	approve := t.approve
	t.mu.Unlock()
	name := toolName(tc.Kind, tc.Title)
	var ans Approval
	if approve != nil {
		ans = approve(t.ctx, ApprovalRequest{Tool: name, Summary: acpSummary(tc.Title, tc.RawInput), Input: tc.RawInput})
	} else {
		t.mu.Lock()
		if t.emit != nil {
			t.emit(Event{Kind: Denied, Tool: name, Text: acpSummary(tc.Title, tc.RawInput)})
		}
		t.mu.Unlock()
	}
	want := []string{"reject_once", "reject_always"}
	switch {
	case ans.Allow && ans.Always:
		want = []string{"allow_always", "allow_once"}
	case ans.Allow:
		want = []string{"allow_once", "allow_always"}
	}
	for _, k := range want {
		for _, o := range p.Options {
			if o.Kind == k {
				t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.OptionID}})
				return
			}
		}
	}
	t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
}

type acpUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Content       json.RawMessage
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	RawInput      json.RawMessage `json:"rawInput"`
	Locations     []struct {
		Path string `json:"path"`
	} `json:"locations"`
	ConfigOptions json.RawMessage `json:"configOptions"`
}

func (t *acpConn) notify(m acpMsg) {
	if m.Method != "session/update" {
		return
	}
	var p struct {
		Update acpUpdate `json:"update"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	u := p.Update
	t.mu.Lock()
	defer t.mu.Unlock()
	if u.SessionUpdate == "config_option_update" {
		t.readConfig(u.ConfigOptions)
	}
	if t.loading || t.emit == nil {
		return
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		var c struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(u.Content, &c) == nil && c.Type == "text" && c.Text != "" {
			t.output = true
			t.emit(Event{Kind: TextDelta, Text: c.Text})
		}
	case "tool_call", "tool_call_update":
		t.tool(u)
	case "session_info_update":
		if title := strings.TrimSpace(u.Title); title != "" {
			t.emit(Event{Kind: Title, Text: title})
			if !t.titled {
				t.titled = true
				close(t.titleReady)
			}
		}
	}
}

// tool reports a tool call once it runs, with the input the agent filled in
// by then (opencode's first tool_call is "shell" with no command yet), and
// again when it fails.
func (t *acpConn) tool(u acpUpdate) {
	tc := t.tools[u.ToolCallID]
	if tc == nil {
		tc = &acpTool{}
		t.tools[u.ToolCallID] = tc
	}
	if u.Title != "" {
		tc.title = u.Title
	}
	if u.Kind != "" {
		tc.kind = u.Kind
	}
	if len(u.RawInput) > 0 && string(u.RawInput) != "{}" {
		tc.input = u.RawInput
	}
	if tc.path == "" {
		tc.path = toolPath(tc.input)
		if tc.path == "" && (tc.kind == "read" || tc.kind == "edit" || tc.kind == "delete" || tc.kind == "move") && len(u.Locations) > 0 {
			tc.path = u.Locations[0].Path
		}
	}
	name := toolName(tc.kind, tc.title)
	if !tc.shown && (u.Status == "in_progress" || u.Status == "completed" || u.Status == "failed") {
		tc.shown = true
		t.output = true
		t.emit(Event{Kind: Tool, Tool: name, Path: tc.path, Text: acpSummary(tc.title, tc.input)})
	}
	if u.Status == "failed" {
		t.emit(Event{Kind: Tool, Tool: name, Text: "error: " + summarize(acpText(u.Content), 160)})
	}
}

// toolName is the ACP tool kind in the words the transcript uses for
// Claude's tools; agents without a kind keep their own title.
func toolName(kind, title string) string {
	switch kind {
	case "read":
		return "Read"
	case "edit":
		return "Edit"
	case "delete":
		return "Delete"
	case "move":
		return "Move"
	case "search":
		return "Search"
	case "execute":
		return "Bash"
	case "fetch":
		return "Fetch"
	case "think":
		return "Think"
	}
	if title != "" {
		return summarize(title, 40)
	}
	return "tool"
}

// acpSummary prefers the command or file in the input over the title.
func acpSummary(title string, input json.RawMessage) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	for _, k := range []string{"command", "cmd", "file_path", "filePath", "path", "pattern", "query", "url"} {
		if s, ok := in[k].(string); ok && s != "" {
			return summarize(s, 160)
		}
	}
	if title != "" {
		return summarize(title, 160)
	}
	return summarize(string(input), 160)
}

// acpText joins the text of a tool call's content blocks.
func acpText(raw json.RawMessage) string {
	var blocks []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	_ = json.Unmarshal(raw, &blocks)
	var out []string
	for _, b := range blocks {
		if b.Text != "" {
			out = append(out, b.Text)
		} else if b.Content.Text != "" {
			out = append(out, b.Content.Text)
		}
	}
	return strings.Join(out, " ")
}

// readConfig keeps the model choices of an agent that offers them as a
// config option (opencode) instead of the models field.
func (t *acpConn) readConfig(raw json.RawMessage) {
	var opts []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Options  []struct {
			Value string `json:"value"`
			Name  string `json:"name"`
		} `json:"options"`
	}
	if json.Unmarshal(raw, &opts) != nil {
		return
	}
	for _, o := range opts {
		if o.Category != "model" && o.ID != "model" {
			continue
		}
		t.cfgOpt = o.ID
		t.cfgValues = map[string]bool{}
		for _, v := range o.Options {
			t.cfgValues[v.Value] = true
		}
		if len(t.models) == 0 {
			for _, v := range o.Options {
				if v.Value != "" {
					t.models = append(t.models, Model{ID: v.Value, Label: v.Value})
				}
			}
		}
	}
}

// open initializes the agent and starts or loads a session.
func (t *acpConn) open(ctx context.Context, dir, resume string) (newSession bool, err error) {
	res, err := t.call(ctx, "initialize", map[string]any{
		"protocolVersion": acpProtocolVersion,
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]string{"name": "orqestra", "title": "Orqestra", "version": "1"},
	})
	if err != nil {
		return false, err
	}
	if t.a.AuthMethod != "" {
		if _, err := t.call(ctx, "authenticate", map[string]any{"methodId": t.a.AuthMethod}); err != nil {
			return false, t.authHint(err)
		}
	}
	var init struct {
		Caps        json.RawMessage `json:"agentCapabilities"`
		AuthMethods json.RawMessage `json:"authMethods"`
	}
	_ = json.Unmarshal(res, &init)
	_ = json.Unmarshal(init.Caps, &t.caps)
	_ = json.Unmarshal(init.AuthMethods, &t.authMethods)

	if resume != "" && !t.caps.LoadSession && t.caps.Session.Resume != nil {
		res, err := t.call(ctx, "session/resume", map[string]any{"sessionId": resume, "cwd": dir, "mcpServers": []any{}})
		if err != nil {
			return false, t.authHint(fmt.Errorf("resuming session %s: %w", resume, err))
		}
		t.readSession(res)
		t.mu.Lock()
		t.session = resume
		t.mu.Unlock()
		return false, nil
	}
	if resume != "" {
		if !t.caps.LoadSession {
			return false, fmt.Errorf("%s cannot resume sessions over ACP; start a new chat", t.a.NameV)
		}
		t.mu.Lock()
		t.loading = true
		t.mu.Unlock()
		res, err = t.call(ctx, "session/load", map[string]any{"sessionId": resume, "cwd": dir, "mcpServers": []any{}})
		t.mu.Lock()
		t.loading = false
		t.mu.Unlock()
		if err != nil {
			return false, t.authHint(fmt.Errorf("resuming session %s: %w", resume, err))
		}
		t.readSession(res)
		t.mu.Lock()
		t.session = resume
		t.mu.Unlock()
		return false, nil
	}
	res, err = t.call(ctx, "session/new", map[string]any{"cwd": dir, "mcpServers": []any{}})
	if err != nil {
		return false, t.authHint(err)
	}
	var s struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(res, &s); err != nil || s.SessionID == "" {
		return false, fmt.Errorf("%s: session/new returned no sessionId", t.a.NameV)
	}
	t.readSession(res)
	t.mu.Lock()
	t.session = s.SessionID
	t.mu.Unlock()
	return true, nil
}

// readSession takes the models and config options a session/new, load or
// resume response lists. A loaded session lists them too: before, only
// session/new was read, so choosing a model on the second turn of an agy
// session failed with "does not accept a model".
func (t *acpConn) readSession(res json.RawMessage) {
	var s struct {
		Models *struct {
			Available []struct {
				ModelID string `json:"modelId"`
				Name    string `json:"name"`
			} `json:"availableModels"`
		} `json:"models"`
		ConfigOptions json.RawMessage `json:"configOptions"`
	}
	if json.Unmarshal(res, &s) != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.Models != nil {
		t.models, t.listed = nil, map[string]bool{}
		for _, m := range s.Models.Available {
			if m.ModelID == "" {
				continue // DSH lists one without an ID: the default, already first
			}
			label := m.ModelID
			if m.Name != "" && m.Name != m.ModelID {
				label = m.Name + " · " + m.ModelID
			}
			t.models = append(t.models, Model{ID: m.ModelID, Label: label})
			t.listed[m.ModelID] = true
		}
	}
	if len(s.ConfigOptions) > 0 {
		t.readConfig(s.ConfigOptions)
	}
}

// authHint turns "not signed in" errors into what to do about it.
func (t *acpConn) authHint(err error) error {
	var ae *acpError
	if len(t.authMethods) == 0 || !errors.As(err, &ae) {
		return err
	}
	msg := strings.ToLower(ae.Message)
	if ae.Code == -32000 || strings.Contains(msg, "auth") || strings.Contains(msg, "login") || strings.Contains(msg, "api key") || strings.Contains(msg, "credential") {
		hint := t.a.Login
		if hint == "" {
			hint = "sign in from a terminal first"
		}
		return fmt.Errorf("%s is not signed in: %s (%s)", t.a.NameV, ae.Message, hint)
	}
	return err
}

func (t *acpConn) setModel(ctx context.Context, model string) error {
	t.mu.Lock()
	cfg, listed, inCfg := t.cfgOpt, t.listed[model], t.cfgValues[model]
	t.mu.Unlock()
	// An ID goes back the way it was listed; one neither list knows (an
	// older session, a default set in Orqestra) tries set_model.
	if cfg != "" && inCfg && !listed {
		_, err := t.call(ctx, "session/set_config_option", map[string]any{"sessionId": t.session, "configId": cfg, "value": model})
		return err
	}
	_, err := t.call(ctx, "session/set_model", map[string]any{"sessionId": t.session, "modelId": model})
	if err != nil && cfg != "" && !listed {
		_, err = t.call(ctx, "session/set_config_option", map[string]any{"sessionId": t.session, "configId": cfg, "value": model})
	}
	if err != nil {
		return fmt.Errorf("%s did not accept model %q: %w", t.a.NameV, model, err)
	}
	return nil
}

// turn runs one prompt and returns the terminal event (without session
// and usage, which Run adds).
func (t *acpConn) turn(ctx context.Context, req Request) Event {
	fresh, err := t.open(ctx, req.Dir, req.SessionID)
	if err != nil {
		return Event{Kind: Error, Text: err.Error()}
	}
	if fresh {
		t.emit(Event{Kind: Session, SessionID: t.session})
	}
	if req.Model != "" && t.a.ModelFlag == "" {
		if err := t.setModel(ctx, req.Model); err != nil {
			return Event{Kind: Error, Text: "choosing model " + req.Model + ": " + err.Error()}
		}
	}
	text := req.Prompt
	if fresh && req.System != "" {
		text = "<host-instructions>\n" + req.System + "\n</host-instructions>\n\n" + text
	}
	blocks := []map[string]any{{"type": "text", "text": text}}
	for _, path := range req.Images {
		if !t.caps.Prompt.Image {
			return Event{Kind: Error, Text: t.a.NameV + " does not accept images over ACP"}
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return Event{Kind: Error, Text: err.Error()}
		}
		mt, err := ImageType(path, b)
		if err != nil {
			return Event{Kind: Error, Text: err.Error()}
		}
		blocks = append(blocks, map[string]any{"type": "image", "mimeType": mt, "data": base64.StdEncoding.EncodeToString(b)})
	}

	// Cancelling the turn asks the agent to stop (session/cancel) and
	// waits a moment for its "cancelled" answer before close kills it.
	callCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			t.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": t.session}})
			time.Sleep(3 * time.Second)
			cancel()
		case <-callCtx.Done():
		}
	}()
	res, err := t.call(callCtx, "session/prompt", map[string]any{"sessionId": t.session, "prompt": blocks})
	if err != nil {
		return Event{Kind: Error, Text: t.authHint(err).Error()}
	}
	var r struct {
		StopReason string `json:"stopReason"`
		Usage      *struct {
			Input      int `json:"inputTokens"`
			Output     int `json:"outputTokens"`
			CacheRead  int `json:"cachedReadTokens"`
			CacheWrite int `json:"cachedWriteTokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(res, &r)
	t.mu.Lock()
	defer t.mu.Unlock()
	if u := r.Usage; u != nil {
		t.usage = Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}
	}
	switch r.StopReason {
	case "cancelled":
		return Event{Kind: Error, Text: "stopped"}
	case "refusal":
		return Event{Kind: Error, Text: t.a.NameV + " refused this request"}
	}
	// kimi with an expired login ends the turn with end_turn and nothing
	// else (28 Nov); an empty turn is reported, not shown as success.
	if !t.output {
		return Event{Kind: Error, Text: t.a.NameV + " ended without an answer (check its sign-in or quota in a terminal)"}
	}
	return Event{Kind: Done}
}

// acpModels keeps the model list each agent reported in its last session:
// ACP has no listing call, and starting a session only to read it would
// leave an empty session in the agent's history at every app start.
var acpModels sync.Map // agent ID → []Model

// Models lists the models seen in this agent's last session; before the
// first turn only the agent's default is known.
func (a ACP) Models(context.Context) ([]Model, error) {
	out := []Model{{ID: "", Label: "Default (" + a.NameV + " config)"}}
	if m, ok := acpModels.Load(a.IDv); ok {
		out = append(out, m.([]Model)...)
	}
	return out, nil
}

// askQuestion answers Cursor's cursor/ask_question (cursor.com/docs/cli/acp:
// questions with options; answered with selectedOptionIds per question,
// skipped or cancelled). Without an owner (headless) the questions are
// skipped: an empty result is refused by the CLI.
func (t *acpConn) askQuestion(m acpMsg) {
	var p struct {
		Title     string `json:"title"`
		Questions []struct {
			ID      string `json:"id"`
			Prompt  string `json:"prompt"`
			Options []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"options"`
			AllowMultiple bool `json:"allowMultiple"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(m.Params, &p)
	q := Ask{Title: p.Title}
	for _, x := range p.Questions {
		aq := AskQuestion{ID: x.ID, Prompt: x.Prompt, Multiple: x.AllowMultiple}
		for _, o := range x.Options {
			aq.Options = append(aq.Options, AskOption{ID: o.ID, Label: o.Label})
		}
		q.Questions = append(q.Questions, aq)
	}
	ans := t.askOwner(q)
	switch {
	case ans.Cancelled:
		t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
	case ans.Answered:
		answers := []any{}
		for _, x := range q.Questions {
			sel := ans.Selected[x.ID]
			if sel == nil {
				sel = []string{}
			}
			answers = append(answers, map[string]any{"questionId": x.ID, "selectedOptionIds": sel})
		}
		t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "answered", "answers": answers}})
	default:
		out := map[string]any{"outcome": "skipped"}
		if ans.Reason != "" {
			out["reason"] = ans.Reason
		}
		t.reply(m.ID, map[string]any{"outcome": out})
	}
}

// createPlan answers Cursor's cursor/create_plan: accepted, rejected (with
// an optional reason) or cancelled. Headless, a plan is rejected.
func (t *acpConn) createPlan(m acpMsg) {
	var p struct {
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Plan     string `json:"plan"`
		Todos    []struct {
			Content string `json:"content"`
		} `json:"todos"`
	}
	_ = json.Unmarshal(m.Params, &p)
	q := Ask{Plan: true, Title: p.Name, Overview: p.Overview, Body: p.Plan}
	for _, td := range p.Todos {
		q.Todos = append(q.Todos, td.Content)
	}
	ans := t.askOwner(q)
	switch {
	case ans.Cancelled:
		t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
	case ans.Answered:
		t.reply(m.ID, map[string]any{"outcome": map[string]any{"outcome": "accepted"}})
	default:
		out := map[string]any{"outcome": "rejected"}
		if ans.Reason != "" {
			out["reason"] = ans.Reason
		}
		t.reply(m.ID, map[string]any{"outcome": out})
	}
}

func (t *acpConn) askOwner(q Ask) AskAnswer {
	t.mu.Lock()
	ask := t.ask
	t.mu.Unlock()
	if ask == nil {
		return AskAnswer{Reason: "no one to answer (headless)"}
	}
	ans := ask(t.ctx, q)
	if t.ctx.Err() != nil {
		ans.Cancelled = true
	}
	return ans
}

// ProbeModels opens a session in a temporary folder only to read the
// models the agent offers (an ACP agent
// knows its models only from a session), closes it where the agent can (session/close), and
// remembers the list for Models.
func (a ACP) ProbeModels(ctx context.Context) ([]Model, error) {
	dir, err := os.MkdirTemp("", "orqestra-models-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	t, err := a.start(ctx, dir, "")
	if err != nil {
		return nil, err
	}
	defer t.close()
	if _, err := t.open(ctx, dir, ""); err != nil {
		return nil, err
	}
	t.mu.Lock()
	models, session, canClose := append([]Model(nil), t.models...), t.session, t.caps.Session.Close != nil
	t.mu.Unlock()
	if canClose {
		_, _ = t.call(ctx, "session/close", map[string]any{"sessionId": session})
	}
	if len(models) > 0 {
		acpModels.Store(a.IDv, models)
	}
	return a.Models(ctx)
}
