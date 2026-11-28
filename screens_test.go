package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// TestScreens renders the main screens with fictional sample data, for
// design review and the README:
//
//	RENDER_DIR=/some/dir go test -run TestScreens .
//
// Nothing is read from the real home: accounts, models, projects and runs
// are all made up here.
func TestScreens(t *testing.T) {
	out := os.Getenv("RENDER_DIR")
	if out == "" {
		t.Skip("set RENDER_DIR to render the screens")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		theme, suffix string
		dark          bool
	}{{"dark", "dark", true}, {"light", "light", false}, {"tokyo-night", "tokyo-night", true}, {"catppuccin-latte", "catppuccin-latte", false}} {
		a, tt := sampleApp(t, v.dark)
		a.prefs.Theme = v.theme
		shot := func(name string, r route) {
			a.route, a.panelTab = r, tabInspector
			tt.Frame()
			tt.Advance(3 * time.Second)
			tt.Frame()
			f, err := os.Create(filepath.Join(out, name+"-"+v.suffix+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		shot("command-center", route{view: viewCommand})
		a.active = 1
		shot("session-panel", route{view: viewSessions})
		a.active = 2
		shot("session-approval", route{view: viewSessions})
		shot("project", route{view: viewProject, id: a.ops.projects[0].ID})
		shot("board", boardRoute(a.ops.projects[0].ID, "growth"))
		shot("runs", route{view: viewRuns})
		shot("settings", route{view: viewSettings})
		a.prefs.DefaultAgent = "claude"
		a.prefs.DefaultModels = map[string]string{"opencode": "acme/gpt-large"}
		a.prefs.PinnedModels = map[string][]string{"claude": {"opus"}, "opencode": {"acme/gpt-large"}}
		shot("agents-models", route{view: viewAgentModels})
		a.active = 1
		a.modelMenu, a.modelAgent = true, 0
		shot("model-picker", route{view: viewSessions})
		a.modelMenu = false
		a.cur().asking = &pendingAsk{q: agent.Ask{Title: "Need input", Questions: []agent.AskQuestion{
			{ID: "q1", Prompt: "Which mode should I use?", Options: []agent.AskOption{{ID: "agent", Label: "Agent"}, {ID: "plan", Label: "Plan"}}},
			{ID: "q2", Prompt: "Which files may I change?", Multiple: true, Options: []agent.AskOption{{ID: "a", Label: "api.go"}, {ID: "b", Label: "limits.go"}, {ID: "c", Label: "README.md"}}},
		}}, reply: make(chan agent.AskAnswer, 1), chosen: map[string][]string{"q1": {"plan"}, "q2": {"a", "b"}}}
		shot("agent-question", route{view: viewSessions})
		a.cur().asking = nil
		_ = a.addClient("Acme")
		acme := a.ops.clients[0].ID
		pid := a.ops.projects[0].ID
		day := startOfDay(time.Now())
		for _, tk := range []store.Task{
			{Title: "Add rate limiting to the API", Status: "in_progress", Priority: 3, Project: pid, Client: acme, Assignees: []string{a.ops.owner, store.AgentPrincipal("claude")}},
			{Title: "Write the onboarding email", Status: "todo", Client: acme, Due: day.AddDate(0, 0, 2)},
			{Title: "Fix flaky checkout test", Status: "in_review", Project: pid, Assignees: []string{store.AgentPrincipal("opencode")}},
			{Title: "Renew the SSL certificate", Status: "blocked", Priority: 4, Due: day.AddDate(0, 0, -1)},
			{Title: "Plan Q1 pricing", Status: "backlog", Client: acme},
			{Title: "Ship release notes", Status: "done", Project: pid},
		} {
			tk.ID = store.NewID()
			_ = a.saveTask(tk, "task.created", "x")
		}
		a.tasks.list = false
		shot("tasks-board", route{view: viewTasks})
		a.openTask(a.ops.tasks[len(a.ops.tasks)-1].ID)
		shot("task", route{view: viewTask, id: a.ops.tasks[len(a.ops.tasks)-1].ID})
	}
}

// sampleApp is an app in English with fictional entities, sessions, runs,
// an approval waiting, a project with checks and a board.
func sampleApp(t *testing.T, dark bool) (*app, *ui.Tester) {
	t.Helper()
	a, _ := newTestApp(agent.Runners()...)
	a.prefs.Language = langEN
	setLang(langEN) // journal and Inbox texts are written in the language of the moment
	t.Cleanup(func() { setLang(langID) })
	a.systemDark = dark
	a.now = func() time.Time { return time.Date(2026, 11, 28, 16, 40, 0, 0, time.Local) }
	now := a.now()

	// Two Claude accounts with made-up limits.
	a.profiles = []agent.ClaudeProfile{
		{Name: "default", Dir: "/home/you/.claude", Email: "you@example.com", Plan: "max", LoggedIn: true},
		{Name: "work", Dir: "/home/you/.claude-work", Email: "you@acme.example", Plan: "team", LoggedIn: true},
	}
	a.limits = map[string]agent.ClaudeLimits{"default": {Session: 24, Week: 41}, "work": {Session: 6, Week: 12}}
	a.limitsAt = map[string]time.Time{"default": now, "work": now}
	a.limitsLoading = map[string]bool{}
	a.installed(0) // fills runnerPaths; the screens show neutral paths, not this machine's
	for i, r := range a.runners {
		a.runnerPaths[i] = "/usr/local/bin/" + r.ID()
	}
	a.catalog = modelCatalog{models: map[string][]agent.Model{
		"claude": {{ID: "", Label: "Default"}, {ID: "opus", Label: "Opus"}, {ID: "sonnet", Label: "Sonnet"}},
	}, errs: map[string]string{}, loading: map[string]bool{}}

	st, err := store.Open(filepath.Join(t.TempDir(), "orqestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a.dbPath = filepath.Join(t.TempDir(), "orqestra.db")
	if err := a.loadOps(st); err != nil {
		t.Fatal(err)
	}
	a.record = func(fn func(*store.Store) error) {
		if err := fn(st); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Acme", "Northwind", "Globex"} {
		a.forms.entityName = n
		a.addEntity()
	}
	acme := a.ops.entities[0].ID
	dev, support := a.ops.domains[2].ID, a.ops.domains[7].ID

	a.chats, a.active, a.nextChat = nil, 0, 0
	add := func(agentIdx int, title, dir string, ago time.Duration) *chat {
		a.nextChat++
		ch := &chat{id: a.nextChat, uid: newUID(), agent: agentIdx, dir: dir, title: title,
			updated: now.Add(-ago), status: "Siap", entities: []string{acme}, domains: []string{dev}}
		a.chats = append(a.chats, ch)
		return ch
	}
	c1 := add(0, "Add rate limiting to the API", "~/code/acme-api", 2*time.Minute)
	c1.account, c1.model, c1.sessionID = "work", "opus", "35af6598-0a9b-4091-a9d3"
	c1.permissions = agent.Permissions{ClaudeMode: "acceptEdits", ClaudeCommands: true}
	c1.add(roleUser, "Add a per-key rate limit to /v1/orders, 60 requests a minute, with tests.", "")
	c1.add(roleTool, `{"file_path":"internal/http/router.go"}`, "Read")
	c1.add(roleTool, `{"command":"go test ./internal/http/..."}`, "Bash")
	c1.add(roleAssistant, "Done. `/v1/orders` now uses a token bucket per API key:\n\n```go\nlimiter := rate.NewLimiter(rate.Every(time.Second), 60)\n```\n\n- 429 with `Retry-After` when the bucket is empty\n- `go test ./internal/http/...` passes", "")
	c1.turns, c1.usage, c1.costUSD = 3, agent.Usage{Input: 18400, Output: 2100, CacheRead: 412000}, 0.41

	c2 := add(0, "Weekly signups", "~/notes/acme", 6*time.Minute)
	c2.domains = []string{support}
	c2.add(roleUser, "How did signups go this month?", "")
	c2.add(roleTool, `{"command":"psql -At -f queries/signups.sql"}`, "Bash")
	c2.add(roleAssistant, "From the read-only replica, last four weeks:\n\n```orq-panel\n"+sampleBoardEN+"\n```\n\nRepeat purchases picked up after the onboarding email went out on Nov 17.", "")
	c2.turns = 1

	c3 := add(0, "Fix flaky checkout test", "~/code/acme-web", 9*time.Minute)
	c3.busy, c3.status = true, "Menunggu izin: Bash"
	c3.add(roleUser, "The checkout e2e test fails one run in five. Find out why and fix it.", "")
	c3.add(roleAssistant, "The test races the payment mock. I made the mock wait for the order to exist; running the suite now.", "")
	c3.add(roleTool, `{"file_path":"e2e/checkout.spec.ts"}`, "Edit")
	c3.pending = &pendingApproval{req: agent.ApprovalRequest{Tool: "Bash", Summary: "npm run e2e -- --reporter=line", Rules: []string{"Bash(npm run e2e:*)"}}, reply: make(chan agent.Approval, 1)}

	c4 := add(1, "Review the README", "~/code/acme-web", 14*time.Minute)
	c4.busy, c4.status = true, "opencode sedang bekerja…"
	c4.add(roleUser, "Compare the README with the code and list what is out of date.", "")
	c4.add(roleTool, `{"command":"rg -n PORT"}`, "Bash")

	c5 := add(2, "Draft release notes", "~/code/acme-api", 3*time.Hour)
	c5.add(roleUser, "Draft release notes from the commits since v1.8.", "")
	c5.add(roleError, "No API key found for the selected model. Use /login to log into a provider.", "")
	c5.status = "Gagal"

	// Runs and Inbox, through the app's own code paths.
	real := a.now
	at := now.Add(-5 * time.Hour)
	for _, r := range []struct {
		ch     int
		status string
		cost   float64
		in     int
	}{{0, "done", 0.41, 18400}, {1, "done", 0.12, 6100}, {4, "error", 0, 0}, {0, "done", 0.08, 2100}, {2, "done", 0.31, 14000}, {3, "running", 0, 0}, {2, "running", 0, 0}} {
		at = at.Add(37 * time.Minute)
		a.now = func() time.Time { return at }
		ch := a.chats[r.ch]
		busy, usage, cost := ch.busy, ch.usage, ch.costUSD
		ch.usage, ch.costUSD = agent.Usage{}, 0
		a.startRun(ch, ch.title)
		if r.status != "running" {
			at = at.Add(3 * time.Minute)
			ch.usage, ch.costUSD = agent.Usage{Input: r.in, Output: r.in / 9}, r.cost
			a.finishRun(ch, r.status, map[string]string{"error": "No API key found for the selected model."}[r.status])
		}
		ch.busy, ch.usage, ch.costUSD = busy, usage, cost
	}
	a.now = real
	a.addInbox("run_failed", "session", c5.uid, c5, "pi failed · "+c5.title, "No API key found for the selected model.")
	a.addInbox("approval", "approval", "x", c3, "Claude Code asks for approval · Bash", "npm run e2e -- --reporter=line")

	// A project with a context folder, checks and a board.
	ctx := t.TempDir()
	if err := os.WriteFile(filepath.Join(ctx, manifestFile), []byte(sampleManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	a.forms.projectName, a.forms.projectEntity = "Acme Portal", acme
	a.addProject()
	pr := a.ops.projects[0]
	pr.ContextDir = ctx
	pr.Domains = []string{dev, support}
	_ = a.saveProject(pr, "project.context_dir", "Context folder set · Acme Portal")
	var m manifest
	if err := json.Unmarshal([]byte(sampleManifest), &m); err != nil {
		t.Fatal(err)
	}
	r := a.rt(pr.ID)
	r.dir, r.m = ctx, &m
	for label, out := range map[string]string{"HTTP": "200 in 0.084 s", "Queue": "3 jobs waiting · 0 failed", "Disk": "/dev/sda1   48G   29G   19G  61% /"} {
		r.checks[label] = checkResult{out: out, ok: true, at: now}
	}
	doc, err := parsePanels(sampleBoardEN)
	if err != nil {
		t.Fatal(err)
	}
	b := r.board("growth")
	b.doc, b.at, b.cacheRead = &doc, now.Add(-12*time.Minute), true

	tt := ui.NewTester(a.view, 1440, 900)
	return a, tt
}

const sampleManifest = `{
  "version": 1,
  "description": "Customer portal for Acme",
  "dev_dir": "~/code/acme-web",
  "links": [
    {"label": "Production", "url": "https://portal.example.com"},
    {"label": "Admin", "url": "https://portal.example.com/admin"},
    {"label": "Repository", "url": "https://github.com/acme/portal"}
  ],
  "checks": [
    {"label": "HTTP", "command": "curl -s -o /dev/null -w '%{http_code}' https://portal.example.com"},
    {"label": "Queue", "command": "ssh portal 'queue-status'"},
    {"label": "Disk", "command": "ssh portal 'df -h / | tail -1'"}
  ],
  "boards": [
    {"id": "growth", "title": "Growth", "description": "Signups, repeat buyers and revenue",
     "command": "sh boards/growth.sh", "refresh_minutes": 60}
  ]
}`

const sampleBoardEN = `{"title": "Growth", "subtitle": "Acme Portal · last 4 weeks", "panels": [
  {"type": "stats", "items": [
    {"label": "Revenue", "value": "$12,480", "hint": "312 purchases", "tone": "ok"},
    {"label": "New buyers", "value": "184", "hint": "+22% vs previous 4 weeks", "tone": "ok"},
    {"label": "Came back", "value": "41", "hint": "22% of buyers"},
    {"label": "Refunds", "value": "6", "tone": "warn"}]},
  {"type": "bar", "title": "Purchases per week", "stacked": true, "format": "int", "width": "half",
   "x": ["Nov 3", "Nov 10", "Nov 17", "Nov 24"],
   "series": [{"name": "New", "values": [38, 42, 51, 53]}, {"name": "Repeat", "values": [9, 11, 24, 32]}]},
  {"type": "line", "title": "Active customers per day", "format": "int", "width": "half",
   "x": ["Nov 1","Nov 4","Nov 7","Nov 10","Nov 13","Nov 16","Nov 19","Nov 22","Nov 25","Nov 28"],
   "series": [{"name": "Active", "values": [120, 126, 131, 129, 140, 152, 149, 161, 170, 176]}]},
  {"type": "table", "title": "Top plans", "columns": ["Plan", "Buyers", "Revenue"], "align": ["left", "right", "right"],
   "rows": [["Team", "96", "$7,680"], ["Pro", "142", "$3,550"], ["Starter", "74", "$1,250"]]},
  {"type": "status", "title": "Renewals", "items": [
    {"label": "Expiring in 7 days", "state": "warn", "detail": "18 customers"},
    {"label": "Payment failures", "state": "ok", "detail": "none this week"}]}
]}`
