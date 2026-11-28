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

type modelChoice struct {
	agent int
	model agent.Model
}

// modelChoices is what the picker lists. Without a query each agent shows
// its default, its recent models, and (Claude) its short alias list; a query
// searches every model of every agent.
func (a *app) modelChoices(query string) []modelChoice {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []modelChoice
	for i, r := range a.runners {
		if !a.installed(i) && i != a.cur().agent {
			continue // an agent this device does not have
		}
		shown := 0
		for _, m := range a.modelsOf(r) {
			name := strings.ToLower(r.Name() + " " + m.Label + " " + m.ID)
			switch {
			case q != "":
				if !strings.Contains(name, q) || shown >= 12 {
					continue
				}
			case m.ID != "" && !m.Recent && len(a.modelsOf(r)) > 8:
				continue // a long catalog (opencode): only default + recent until searched
			}
			out = append(out, modelChoice{i, m})
			shown++
		}
	}
	return out
}

// catalogTruncated reports a long catalog (opencode, pi) that modelChoices
// shortens until searched.
func (a *app) catalogTruncated() bool {
	for _, r := range a.runners {
		if len(a.modelsOf(r)) > 8 {
			return true
		}
	}
	return false
}

// modelPill is the composer's agent and model button; its popover opens
// upward over the timeline.
func (a *app) modelPill(c *ui.Context, p *palette, ch *chat) {
	label := a.runnerOf(ch).Name() + " · " + a.modelLabel(ch)
	account := a.accountLabel(ch)
	if account != "" {
		label += " · " + account
	}
	// MinWidth(0): in the narrow context panel the model name shrinks
	// before the send button is pushed out of view.
	pill := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(8).MinWidth(0).Label(T("Model: ") + label).Disabled(ch.busy || a.quitting)
	pill.OnClick(func() {
		a.modelMenu, a.modelQuery = !a.modelMenu, ""
		if a.modelMenu {
			a.loadModels()         // fills in a list that was empty or failed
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
			ui.Text(c, a.runnerOf(ch).Name()).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine()
			ui.Text(c, a.modelLabel(ch)).Font(monoFont).FontSize(11.5).TextColor(p.muted).SingleLine().MaxWidth(220).MinWidth(0)
			if account != "" {
				ui.Text(c, "@"+account).Font(monoFont).FontSize(11.5).TextColor(p.accent)
			}
			ui.Icon(c, icChevron).FontSize(12).TextColor(p.faint)
		})
	})
	ui.PopoverBase(c, pill, &a.modelMenu, func(panel ui.Element) {
		panel.AttachTo(pill, ui.AnchorTopLeft, ui.AnchorBottomLeft).MarginY(8).
			Width(360).Padding(6).Gap(2).Radius(12).Background(p.raised).Border(1, p.line).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28))
		ui.TextInputBase(c, &a.modelQuery).Label(T("Cari model")).Placeholder(T("Cari model…")).FontSize(13).
			Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).FillWidth().AutoFocus()
		choices := a.modelChoices(a.modelQuery)
		ui.Scroll(c).MaxHeight(380).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(1).Padding(4, 0).Children(func() {
				a.accountRows(c, p, ch)
				last := -1
				for _, mc := range choices {
					r := a.runners[mc.agent]
					if mc.agent != last {
						last = mc.agent
						ui.Row(c).FillWidth().Padding(8, 8, 4, 8).Children(func() {
							ui.Text(c, strings.ToUpper(r.Name())).Font(monoFont).FontSize(10.5).TextColor(p.faint)
							ui.Spacer(c)
							if e := a.catalog.errs[r.ID()]; e != "" {
								ui.Text(c, T("daftar model gagal")).FontSize(10.5).TextColor(p.warn).Tooltip(e)
							}
						})
					}
					a.modelRow(c, p, ch, mc)
				}
				if len(choices) == 0 {
					ui.Text(c, T("Tidak ada model yang cocok")).FontSize(12.5).TextColor(p.muted).Padding(8)
				}
			})
		})
		if a.modelQuery == "" && a.catalogTruncated() {
			ui.Text(c, T("Ketik untuk mencari semua model.")).FontSize(11).TextColor(p.faint).Padding(4, 8)
		}
	})
}

func (a *app) modelRow(c *ui.Context, p *palette, ch *chat, mc modelChoice) {
	r := a.runners[mc.agent]
	selected := mc.agent == ch.agent && mc.model.ID == ch.model
	c.Key(r.ID() + "/" + mc.model.ID)
	label := mc.model.Label
	b := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label(r.Name() + " · " + label)
	b.OnClick(func() {
		a.modelMenu = false
		a.setModel(mc.agent, mc.model.ID)
	})
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			t := ui.Text(c, label).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			if mc.model.ID != "" && mc.model.ID == mc.model.Label {
				t.Font(monoFont).FontSize(12)
			}
			if mc.model.Recent {
				ui.Text(c, T("terakhir")).Font(monoFont).FontSize(10).TextColor(p.faint)
			}
			if selected {
				ui.Icon(c, icCheck).FontSize(14).TextColor(p.accent)
			}
		})
	})
}

// installed reports whether runner i's command is on this device; checked
// once per launch (a stat per agent), so an agent installed while the app
// runs shows up after a restart.
func (a *app) installed(i int) bool {
	if a.installedRunners == nil {
		a.installedRunners = make([]bool, len(a.runners))
		for j, r := range a.runners {
			a.installedRunners[j] = agent.Installed(r)
		}
	}
	return i >= 0 && i < len(a.installedRunners) && a.installedRunners[i]
}
