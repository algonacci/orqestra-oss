package main

import (
	"context"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// modelCatalog is what each agent reported it can run, loaded off the UI
// thread at startup. A runner without a lister, or one that failed, offers
// only its configured default.
type modelCatalog struct {
	models  map[string][]agent.Model // by runner ID
	errs    map[string]string
	loading map[string]bool
}

// loadModels asks every runner that can list models and has no list yet,
// each on its own goroutine with a timeout, and applies the answers on the UI
// thread. Opening the picker calls it again: the first `opencode models` after
// login came back empty once (23 Nov) while its background service started.
func (a *app) loadModels() {
	if a.catalog.models == nil {
		a.catalog = modelCatalog{models: map[string][]agent.Model{}, errs: map[string]string{}, loading: map[string]bool{}}
	}
	for i, r := range a.runners {
		lister, ok := r.(agent.ModelLister)
		id := r.ID()
		if !ok || !a.installed(i) || a.catalog.loading[id] || len(a.catalog.models[id]) > 1 {
			continue
		}
		a.catalog.loading[id] = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			models, err := lister.Models(ctx)
			a.host.Update(func() {
				a.catalog.loading[id] = false
				if err != nil {
					a.catalog.errs[id] = err.Error()
					return
				}
				delete(a.catalog.errs, id)
				a.catalog.models[id] = models
			})
		}()
	}
}

// probeModels asks runner i for its models by opening a session, for an
// agent that knows them only from one (ACP: Codex, agy, DSH, Gemini) and
// has not shown them yet. Only when the owner looks at that agent: it costs
// a process and an empty session in the agent's history.
func (a *app) probeModels(i int) {
	if i < 0 || i >= len(a.runners) || !a.installed(i) {
		return
	}
	r := a.runners[i]
	prober, ok := r.(agent.ModelProber)
	id := r.ID()
	if a.catalog.models == nil {
		a.catalog = modelCatalog{models: map[string][]agent.Model{}, errs: map[string]string{}, loading: map[string]bool{}}
	}
	if !ok || a.catalog.loading[id] || len(a.catalog.models[id]) > 1 {
		return
	}
	a.catalog.loading[id] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		models, err := prober.ProbeModels(ctx)
		a.host.Update(func() {
			a.catalog.loading[id] = false
			if err != nil {
				a.catalog.errs[id] = err.Error()
				return
			}
			delete(a.catalog.errs, id)
			a.catalog.models[id] = models
		})
	}()
}

// modelsOf always starts with the agent's default.
func (a *app) modelsOf(r agent.Runner) []agent.Model {
	if m := a.catalog.models[r.ID()]; len(m) > 0 {
		return m
	}
	return []agent.Model{{ID: "", Label: T("Bawaan")}}
}

func (a *app) modelLabel(ch *chat) string {
	for _, m := range a.modelsOf(a.runnerOf(ch)) {
		if m.ID == ch.model {
			if m.ID == "" {
				return T("bawaan")
			}
			return m.Label
		}
	}
	if ch.model == "" {
		return T("bawaan")
	}
	return ch.model
}

// modelSection is one group of the picker's right column.
type modelSection struct {
	title  string
	models []agent.Model
}

// modelSections are runner i's models in the picker: favorites, recent,
// the agent's default, then (after the search box) the rest: a short
// catalog whole, a long one (opencode, pi) only what the query matches.
// The second result is how many of a long catalog wait for a query.
func (a *app) modelSections(i int, query string) (top []modelSection, rest []agent.Model, hidden int) {
	r := a.runners[i]
	all := a.modelsOf(r)
	shown := map[string]bool{}
	var pins, recent, def []agent.Model
	for _, id := range a.prefs.PinnedModels[r.ID()] {
		pins = append(pins, a.modelByID(i, id))
		shown[id] = true
	}
	for _, m := range all {
		if m.Recent && !shown[m.ID] {
			recent = append(recent, m)
			shown[m.ID] = true
		}
	}
	if !shown[""] {
		def = append(def, a.modelByID(i, ""))
		shown[""] = true
	}
	for _, sec := range []modelSection{{N("FAVORIT"), pins}, {N("TERAKHIR"), recent}, {N("BAWAAN"), def}} {
		if len(sec.models) > 0 {
			top = append(top, sec)
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	long := len(all) > 8
	for _, m := range all {
		if shown[m.ID] {
			continue
		}
		switch {
		case q != "":
			if !strings.Contains(strings.ToLower(m.Label+" "+m.ID), q) {
				continue
			}
		case long:
			hidden++
			continue
		}
		if len(rest) < 40 {
			rest = append(rest, m)
		}
	}
	return top, rest, hidden
}

// modelPill is the composer's agent and model button; its popover opens
// upward over the timeline: agents on the left, the chosen agent's models
// (and Claude's accounts) on the right.
func (a *app) modelPill(c *ui.Context, p *palette, ch *chat) {
	r := a.runnerOf(ch)
	label := r.Name() + " · " + a.modelLabel(ch)
	account := a.accountLabel(ch)
	if account != "" {
		label += " · " + account
	}
	// MinWidth(0): in the narrow context panel the model name shrinks
	// before the send button is pushed out of view.
	pill := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(8).MinWidth(0).Label(T("Model: ") + label).Disabled(ch.busy || a.quitting)
	pill.OnClick(func() {
		a.modelMenu, a.modelQuery, a.modelAgent = !a.modelMenu, "", ch.agent
		if a.modelMenu {
			a.loadModels() // fills in a list that was empty or failed
			a.probeModels(ch.agent)
			a.refreshLimits(false) // account usage older than limitsStale
		}
	})
	if pill.Hovered() || a.modelMenu {
		pill.Background(p.hover)
	}
	if pill.FocusVisible() {
		pill.Border(2, p.accent)
	}
	pill.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			agentBadge(c, p, r.ID(), 15)
			ui.Text(c, r.Name()).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine()
			ui.Text(c, a.modelLabel(ch)).Font(monoFont).FontSize(11.5).TextColor(p.muted).SingleLine().MaxWidth(220).MinWidth(0)
			if account != "" {
				ui.Text(c, "@"+account).Font(monoFont).FontSize(11.5).TextColor(p.accent)
			}
			ui.Icon(c, icChevron).FontSize(12).TextColor(p.faint)
		})
	})
	ui.PopoverBase(c, pill, &a.modelMenu, func(panel ui.Element) {
		panel.AttachTo(pill, ui.AnchorTopLeft, ui.AnchorBottomLeft).MarginY(8).
			Width(580).Padding(6).Gap(4).Radius(12).Background(p.raised).Border(1, p.line).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28))
		if a.modelAgent < 0 || a.modelAgent >= len(a.runners) {
			a.modelAgent = ch.agent
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(170).Gap(1).Padding(4, 0).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Children(func() {
				ui.Text(c, T("AGENT")).Font(monoFont).FontSize(10.5).TextColor(p.faint).Padding(4, 8)
				for _, i := range a.pickerAgents(ch.agent) {
					a.agentRow(c, p, ch, i)
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() { a.modelColumn(c, p, ch) })
		})
		ui.Row(c).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(p.line).Padding(4, 2, 0, 2).Children(func() {
			b := ui.ButtonBase(c).Height(28).Padding(0, 8).Radius(6).Label(T("Atur agent & model…"))
			b.OnClick(func() {
				a.modelMenu = false
				a.navigate(route{view: viewAgentModels})
			})
			if b.Hovered() {
				b.Background(p.hover)
			}
			b.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icSettings).FontSize(13).TextColor(p.muted)
					ui.Text(c, T("Atur agent & model…")).FontSize(12).TextColor(p.muted)
				})
			})
		})
	})
}

// agentRow is one agent in the picker's left column. Choosing it switches
// the chat to that agent on its default model and shows its models on the
// right; the picker stays open to choose one.
func (a *app) agentRow(c *ui.Context, p *palette, ch *chat, i int) {
	r := a.runners[i]
	c.Key("pick-agent/" + r.ID())
	b := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label(Tf("Agent %s", r.Name()))
	b.OnClick(func() {
		a.modelAgent, a.modelQuery = i, ""
		if i != a.cur().agent {
			a.setModel(i, a.defaultModel(i))
		}
		a.probeModels(i)
	})
	switch {
	case i == a.modelAgent:
		b.Background(p.soft)
	case b.Hovered():
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			agentBadge(c, p, r.ID(), 16)
			ui.Text(c, r.Name()).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			if i == ch.agent {
				ui.Column(c).Size(6, 6).Radius(3).Background(p.accent)
			}
		})
	})
}

func (a *app) modelColumn(c *ui.Context, p *palette, ch *chat) {
	i := a.modelAgent
	r := a.runners[i]
	ui.Row(c).FillWidth().Gap(8).Padding(6, 8, 2, 8).AlignItems(ui.Center).Children(func() {
		agentBadge(c, p, r.ID(), 18)
		ui.Text(c, r.Name()).FontSize(13.5).FontWeight(650).TextColor(p.text)
		ui.Spacer(c)
		if e := a.catalog.errs[r.ID()]; e != "" {
			ui.Text(c, T("daftar model gagal")).FontSize(10.5).TextColor(p.warn).Tooltip(e)
		} else if a.catalog.loading[r.ID()] {
			ui.Text(c, T("memuat…")).FontSize(10.5).TextColor(p.faint)
		}
	})
	top, rest, hidden := a.modelSections(i, a.modelQuery)
	ui.Scroll(c).MaxHeight(400).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(1).Padding(0, 0, 4, 0).Children(func() {
			if r.ID() == "claude" && a.modelQuery == "" {
				a.accountRows(c, p, ch, i)
			}
			for _, sec := range top {
				sectionTitle(c, p, T(sec.title))
				for _, m := range sec.models {
					a.modelRow(c, p, ch, i, m)
				}
			}
			ui.Column(c).FillWidth().Padding(6, 2, 2, 2).Children(func() {
				ui.TextInputBase(c, &a.modelQuery).Label(T("Cari model")).Placeholder(Tf("Cari model %s…", r.Name())).FontSize(13).
					Height(30).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).FillWidth().AutoFocus()
			})
			for _, m := range rest {
				a.modelRow(c, p, ch, i, m)
			}
			switch {
			case a.modelQuery != "" && len(rest) == 0:
				ui.Text(c, T("Tidak ada model yang cocok")).FontSize(12.5).TextColor(p.muted).Padding(8)
			case hidden > 0:
				ui.Text(c, Tf("Ketik untuk mencari %d model lain.", hidden)).FontSize(11).TextColor(p.faint).Padding(4, 8)
			}
		})
	})
}

func sectionTitle(c *ui.Context, p *palette, title string) {
	ui.Text(c, title).Font(monoFont).FontSize(10.5).TextColor(p.faint).Padding(8, 8, 3, 8)
}

// modelRow chooses model m of runner i; its star adds the model to the
// agent's favorites or takes it out.
func (a *app) modelRow(c *ui.Context, p *palette, ch *chat, i int, m agent.Model) {
	r := a.runners[i]
	selected := i == ch.agent && m.ID == ch.model
	c.Key(r.ID() + "/" + m.ID)
	label := m.Label
	if m.ID == "" {
		label = T("Bawaan agent")
		if m.Label != "" && m.Label != T("Bawaan") {
			label = m.Label
		}
	}
	ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(32).Padding(0, 8).Radius(8).Label(r.Name() + " · " + label)
		b.OnClick(func() {
			a.modelMenu = false
			a.setModel(i, m.ID)
		})
		if b.Hovered() {
			b.Background(p.hover)
		}
		b.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				t := ui.Text(c, label).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				if m.ID != "" && m.ID == m.Label {
					t.Font(monoFont).FontSize(12)
				}
				if m.ID != "" && m.ID == a.prefs.DefaultModels[r.ID()] {
					ui.Text(c, T("bawaan sesi baru")).Font(monoFont).FontSize(10).TextColor(p.faint)
				}
				if selected {
					ui.Icon(c, icCheck).FontSize(14).TextColor(p.accent)
				}
			})
		})
		if m.ID == "" {
			ui.Column(c).Width(26)
			return
		}
		pinned := a.pinned(r.ID(), m.ID)
		star := ui.ButtonBase(c).Size(26, 26).Radius(6).Label(map[bool]string{true: T("Hapus favorit "), false: T("Favoritkan ")}[pinned] + label)
		star.OnClick(func() { a.togglePin(r.ID(), m.ID) })
		if star.Hovered() {
			star.Background(p.hover)
		}
		star.Children(func() {
			ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if pinned {
					ui.Icon(c, icStarFill).FontSize(13).TextColor(p.accent)
				} else if star.Hovered() {
					ui.Icon(c, icStar).FontSize(13).TextColor(p.muted)
				} else {
					ui.Icon(c, icStar).FontSize(13).TextColor(p.line)
				}
			})
		})
	})
}

// installed reports whether runner i's command is on this device; checked
// once per launch (a stat per agent), so an agent installed while the app
// runs shows up after a restart.
func (a *app) installed(i int) bool {
	if a.installedRunners == nil {
		a.installedRunners = make([]bool, len(a.runners))
		a.runnerPaths = make([]string, len(a.runners))
		for j, r := range a.runners {
			a.installedRunners[j] = agent.Installed(r)
			a.runnerPaths[j] = agent.BinaryPath(r)
		}
	}
	return i >= 0 && i < len(a.installedRunners) && a.installedRunners[i]
}
