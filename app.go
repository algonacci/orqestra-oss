package main

import (
	"context"
	"os"
	"sync/atomic"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
	cmdui "github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/markdown"
)

// host schedules mutations on the UI thread. Update queues work; it is NOT
// synchronous. Keep long-running I/O out of the callback and view.
// Close closes the window, which quits the app.
type host interface {
	Update(func())
	Close()
}

type app struct {
	host              host
	copyClaudeSession func(from, to, session string) error
	runners           []agent.Runner
	chats             []*chat // newest first
	active            int
	nextChat          int
	closed            bool
	now               func() time.Time

	// prefs survive restarts; systemDark is the desktop appearance, used when
	// prefs.Theme is "system". saveSettings is nil in tests.
	prefs        settings
	systemDark   bool
	saveSettings func(settings)
	applyTheme   func(source string)

	palette     cmdui.State // the command palette
	asking      confirmation
	help        bool
	primary     ui.Handle // the composer: where the keyboard goes back to
	dialogShown bool
	// fullScreen enters or leaves full screen; main sets it.
	fullScreen func()
	// confirmQuit shows "Agent masih bekerja"; allowClose lets the window's
	// OnClose through once nothing needs asking.
	confirmQuit bool
	// terminating is set from the SIGTERM watcher (main.go): the system, not
	// the owner, ends the app, so a running turn is stopped without
	// asking. Read on the UI thread, written off it.
	terminating  atomic.Bool
	allowClose   bool
	quitting     bool // final snapshot is being saved; freeze edits until ack
	quitFailed   bool // the final save failed: ask to retry or quit without it
	saveHistory  func(history, func(error))
	historyGen   uint64
	historyError string
	importError  string // the old chats.json could not be imported (file kept)
	// record queues a database write on the history writer, after everything
	// queued before it; nil in tests and when the database is unavailable.
	record func(func(*store.Store) error)
	ops    opsModel

	// Navigation (route.go). The app always opens on the Command Center.
	route         route
	back, forward []route
	panelTab      int  // tabInspector or tabAgent (on demand)
	scopeMenu     bool // the entity scope popover is open
	forms         forms
	dbPath        string // shown in Settings
	// Project workspaces (project.go): manifest and check state per project;
	// readFile and runCommand are replaced in tests.
	projectRTs map[string]*projectRT
	attachRoot string // attachments folder; "" = <config>/orqestra/attachments
	// captureRoot holds the knowledge repos; "" = ~/Documents/GitHub.
	captureRoot string
	diffText    string
	readFile    func(string) ([]byte, error)
	runCommand  func(context.Context, string) (string, error)
	runBoard    func(ctx context.Context, command, dir string) (stdout, stderr string, err error)
	// spaceRoute is the page last shown in each room (route.go spaces).
	spaceRoute map[string]route
	// installedRunners caches agent.Installed per runner (installed).
	installedRunners []bool
	runnerPaths      []string // agent.BinaryPath per runner, with installedRunners
	// Streaming text and typing save at most once per persistDelay instead of
	// rewriting the whole archive per token or keystroke. after schedules on a
	// timer goroutine; tests replace it to fire by hand.
	persistDelay   time.Duration
	persistPending bool
	after          func(time.Duration, func())

	// One Markdown options value per theme, kept for the app's life as the
	// markdown package asks: its views cache parses and layout under it.
	md            map[*palette]*markdown.Options
	chatMD        map[*palette]*markdown.Options
	oui           ouiState
	fileIndex     map[string]*fileIndex
	skills        []string
	skillsLoading bool

	catalog       modelCatalog
	profiles      []agent.ClaudeProfile // Claude accounts, see accounts.go
	limits        map[string]agent.ClaudeLimits
	limitsAt      map[string]time.Time
	limitsLoading map[string]bool
	home          string

	// Sync (sync.go, docs/sync.md): off until a server URL is set and this
	// device signed in. syncCfg is sync.json as last loaded or saved.
	sync       *cloudsync.Client // nil: this device does not sync
	syncCfg    cloudsync.Config
	syncSince  int64
	syncGen    int // bumped by each startSync: one pull loop at a time
	syncStatus string
	syncWarn   bool       // syncStatus is a failure
	rec        recordSync // records_sync.go: data that follows the account
	relay      relayLoop  // relay.go: requests from the phone
	// Account (account.go): who this device is signed in as, the sign-in in
	// progress, and the sync config folder ("" = cloudsync.ConfigDir()).
	account        *cloudsync.Account
	authChecking   bool
	accountRefresh bool // asking the server for the account again
	accountErr     string
	login          loginState
	pair           pairState // QR pairing, pair.go
	syncDir        string
	held           map[string]cloudsync.Lease // chats another device is running a turn in
	// mergedProjects is each merged duplicate project to the one it went
	// into (project_merge.go).
	mergedProjects map[string]string
	deleted        map[string]tombstone // uid -> when this device or another deleted it
	deletingAll    bool
	deleteIDs      []int
	deleting       bool // the delete confirmation is open
	deleteID       int
	modelMenu      bool   // the composer's agent/model popover is open
	modelAgent     int    // the agent the popover's right column shows
	tasks          taskUI // Pekerjaan → Task (tasks.go)
	// renaming is the chat whose title is being edited in the session list,
	// 0 for none; renameText is the edit.
	renaming    int
	renameText  string
	renameFocus bool // focus the field on its first frame (a closing menu gives the focus back to the composer)
	folders     folderState
	// browseFolder shows the native folder dialog from a goroutine; nil in
	// tests and before the window exists.
	browseFolder func(start string) (string, bool)
	// pickFiles shows the native file dialog for attachments, from a
	// goroutine; nil in tests.
	pickFiles func() []string
	// notify shows a desktop notification (notify.go); nil in tests unless a
	// test records them. windowFocused is kept by the window's focus events.
	notify        func(notice)
	windowFocused bool
	modelQuery    string
}

func newApp(h host, runners []agent.Runner) *app {
	a := &app{host: h, runners: runners, now: time.Now, copyClaudeSession: cloudsync.CopyClaudeSession, prefs: defaultSettings, readFile: os.ReadFile, runCommand: runShell, runBoard: runBoardCommand,
		persistDelay: time.Second, after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	a.openChat(0, defaultDir())
	return a
}

// dark resolves the theme preference against the desktop appearance.
func (a *app) dark() bool {
	switch a.prefs.Theme {
	case "light":
		return false
	case "dark":
		return true
	}
	if t, ok := namedTheme(a.prefs.Theme); ok {
		return t.dark
	}
	return a.systemDark
}

func (a *app) pal() *palette {
	if t, ok := namedTheme(a.prefs.Theme); ok {
		return t.p
	}
	if a.dark() {
		return &darkPalette
	}
	return &lightPalette
}

// appearance is the window chrome's source for the theme: a named theme
// pins it to its own light or dark.
func (a *app) appearance() string {
	if t, ok := namedTheme(a.prefs.Theme); ok {
		if t.dark {
			return "dark"
		}
		return "light"
	}
	return a.prefs.Theme
}

// markdown returns the options for agent replies in the current theme.
func (a *app) markdown() *markdown.Options {
	p := a.pal()
	if a.md == nil {
		a.md = map[*palette]*markdown.Options{}
	}
	o := a.md[p]
	if o == nil {
		// orq-panel blocks are panels (panel.go), drawn in the theme of the
		// moment: the options are per theme, the block reads a.pal().
		o = &markdown.Options{Theme: markdownTheme(p, a.dark()),
			Code: map[string]func(*ui.Context, *markdown.CodeBlockView){panelLang: a.panelBlock}}
		a.md[p] = o
	}
	return o
}

func (a *app) chatMarkdown() *markdown.Options {
	p := a.pal()
	if a.chatMD == nil {
		a.chatMD = map[*palette]*markdown.Options{}
	}
	if a.chatMD[p] == nil {
		options := *a.markdown()
		options.Code = map[string]func(*ui.Context, *markdown.CodeBlockView){
			panelLang: a.panelBlock, openuiLang: a.openuiBlock,
		}
		a.chatMD[p] = &options
	}
	return a.chatMD[p]
}

func (a *app) changePrefs(fn func(*settings)) {
	fn(&a.prefs)
	if a.applyTheme != nil {
		a.applyTheme(a.appearance())
	}
	if a.saveSettings != nil {
		a.saveSettings(a.prefs)
	}
}

// cycleTheme goes system → light → dark → system.
func (a *app) cycleTheme() {
	next := map[string]string{"system": "light", "light": "dark", "dark": "system"}[a.prefs.Theme]
	if next == "" {
		next = "system" // from a named theme back to the desktop's
	}
	a.changePrefs(func(s *settings) { s.Theme = next })
}

func (a *app) toggleSidebar() {
	a.changePrefs(func(s *settings) { s.SidebarOpen = !s.SidebarOpen })
}

// requestQuit is every way of closing the window: Primary+W, the window's
// close button, Cmd+Q and the window manager (main.go OnClose). It asks
// only while an agent turn runs, as quitting would stop it.
func (a *app) requestQuit() {
	if a.closed || a.allowClose || a.quitting {
		return
	}
	// SIGTERM (logout scripts, kill, a supervisor) cannot answer a dialog:
	// before, the app waited until the turn ended.
	if !a.anyBusy() || a.terminating.Load() {
		a.quit()
		return
	}
	a.palette.Open, a.help, a.confirmQuit = false, false, true
}

// terminate is the SIGTERM path: quit without asking, also when the
// question is already showing (MyGo turns the signal into a quit whose
// window close may reach requestQuit first).
func (a *app) terminate() {
	a.terminating.Store(true)
	a.requestQuit()
}

func (a *app) quit() {
	if a.quitting || a.closed {
		return
	}
	a.confirmQuit = false
	if a.saveHistory == nil {
		a.allowClose = true
		a.host.Close()
		return
	}
	// Stop all producers before taking the final snapshot. Keep Running in the
	// snapshot so an interrupted turn is explained after the next launch.
	a.quitting = true
	for _, ch := range a.chats {
		if ch.busy {
			a.finishRun(ch, "stopped", T("Dihentikan saat keluar"))
		}
		ch.gen++
		if ch.cancel != nil {
			ch.cancel()
		}
	}
	a.saveSnapshot(true)
	for _, ch := range a.chats {
		if ch.busy {
			ch.finish()
			ch.streaming = nil
			ch.status = N("Dihentikan")
			ch.add(roleNotice, T("Dihentikan saat keluar"), "")
		}
	}
}

// shutdown releases resources once the window is gone (OnClosed). Cancelling
// each context kills that agent's child process.
func (a *app) shutdown() {
	if a.closed {
		return
	}
	a.closed = true
	for _, ch := range a.chats {
		ch.gen++
		ch.finish()
	}
}
