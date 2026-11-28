package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// Agents & models (owner, 28 Nov: "1 halaman khusus sendiri di pengaturan
// buat config config kek gini, pakein logo"): which agents the model picker
// offers, what a new session starts with, and the favorite models. Settings
// are saved on another goroutine, so every change builds new maps and
// slices instead of writing into the ones already handed to it.

// agentIndex is the runner with the given ID, or -1.
func (a *app) agentIndex(id string) int {
	for i, r := range a.runners {
		if r.ID() == id {
			return i
		}
	}
	return -1
}

func (a *app) agentHidden(id string) bool { return slices.Contains(a.prefs.AgentsHidden, id) }

// pickerAgents are the agents the picker's left column lists: installed and
// not hidden, plus the current chat's own agent so it is never orphaned.
func (a *app) pickerAgents(current int) []int {
	var out []int
	for i, r := range a.runners {
		if i == current || (a.installed(i) && !a.agentHidden(r.ID())) {
			out = append(out, i)
		}
	}
	return out
}

// newSessionAgent is the agent a new session starts with: the chosen
// default when it is installed, else the current chat's agent.
func (a *app) newSessionAgent() int {
	if i := a.agentIndex(a.prefs.DefaultAgent); i >= 0 && a.installed(i) {
		return i
	}
	if len(a.chats) == 0 {
		return 0
	}
	return a.cur().agent
}

// defaultModel is the model a new session of runner i starts on; "" is the
// agent's own default.
func (a *app) defaultModel(i int) string {
	if i < 0 || i >= len(a.runners) {
		return ""
	}
	return a.prefs.DefaultModels[a.runners[i].ID()]
}

func (a *app) pinned(agentID, model string) bool {
	return slices.Contains(a.prefs.PinnedModels[agentID], model)
}

func (a *app) setAgentHidden(id string, hidden bool) {
	a.changePrefs(func(s *settings) {
		out := make([]string, 0, len(s.AgentsHidden)+1)
		for _, h := range s.AgentsHidden {
			if h != id {
				out = append(out, h)
			}
		}
		if hidden {
			out = append(out, id)
		}
		s.AgentsHidden = out
	})
}

func (a *app) setDefaultAgent(id string) {
	a.changePrefs(func(s *settings) { s.DefaultAgent = id })
}

func (a *app) setDefaultModel(agentID, model string) {
	a.changePrefs(func(s *settings) {
		m := make(map[string]string, len(s.DefaultModels)+1)
		for k, v := range s.DefaultModels {
			m[k] = v
		}
		if model == "" {
			delete(m, agentID)
		} else {
			m[agentID] = model
		}
		s.DefaultModels = m
	})
}

// togglePin adds a model to the agent's favorites or takes it out.
func (a *app) togglePin(agentID, model string) {
	a.changePrefs(func(s *settings) {
		m := make(map[string][]string, len(s.PinnedModels)+1)
		for k, v := range s.PinnedModels {
			m[k] = v
		}
		cur := m[agentID]
		var next []string
		if slices.Contains(cur, model) {
			for _, id := range cur {
				if id != model {
					next = append(next, id)
				}
			}
		} else {
			next = append(append([]string(nil), cur...), model)
		}
		if len(next) == 0 {
			delete(m, agentID)
		} else {
			m[agentID] = next
		}
		s.PinnedModels = m
	})
}

// modelByID finds a model in runner i's catalog; one the catalog does not
// list (yet) is shown by its ID.
func (a *app) modelByID(i int, id string) agent.Model {
	for _, m := range a.modelsOf(a.runners[i]) {
		if m.ID == id {
			return m
		}
	}
	if id == "" {
		return agent.Model{ID: "", Label: T("Bawaan")}
	}
	return agent.Model{ID: id, Label: id}
}

// filledIcon is a one-path logo on a 24-unit grid filled with the text
// color (icon draws outlines with a stroke).
func filledIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="` + path + `"/></svg>`))
}

var (
	agentLogos = func() map[string]*ui.SVG {
		m := map[string]*ui.SVG{}
		for id, d := range agentLogoPaths {
			m[id] = filledIcon(d)
		}
		return m
	}()
	icStar     = icon(`<path d="M11.52 2.3a.53.53 0 0 1 .96 0l2.31 4.68a2.12 2.12 0 0 0 1.6 1.16l5.16.76a.53.53 0 0 1 .3.9l-3.74 3.64a2.12 2.12 0 0 0-.61 1.88l.88 5.14a.53.53 0 0 1-.77.56l-4.62-2.43a2.12 2.12 0 0 0-1.97 0L6.4 21.02a.53.53 0 0 1-.77-.56l.88-5.14a2.12 2.12 0 0 0-.61-1.88L2.16 9.8a.53.53 0 0 1 .3-.9l5.16-.76a2.12 2.12 0 0 0 1.6-1.16z"/>`)
	icStarFill = filledIcon(`M11.52 2.3a.53.53 0 0 1 .96 0l2.31 4.68a2.12 2.12 0 0 0 1.6 1.16l5.16.76a.53.53 0 0 1 .3.9l-3.74 3.64a2.12 2.12 0 0 0-.61 1.88l.88 5.14a.53.53 0 0 1-.77.56l-4.62-2.43a2.12 2.12 0 0 0-1.97 0L6.4 21.02a.53.53 0 0 1-.77-.56l.88-5.14a2.12 2.12 0 0 0-.61-1.88L2.16 9.8a.53.53 0 0 1 .3-.9l5.16-.76a2.12 2.12 0 0 0 1.6-1.16z`)
)

// badgeLetters are the agents Simple Icons has no logo for: a lettered
// badge in palette colors instead of a brand mark drawn from memory.
func badgeLetters(p *palette, id string) (letters string, bg, fg ui.Color) {
	switch id {
	case "opencode":
		return "oc", p.text, p.base
	case "pi":
		return "pi", p.accent, p.onAccent
	case "omp":
		return "om", p.warn, p.base
	case "kimi":
		return "K", p.ok, p.base
	case "qwen":
		return "Q", p.danger, p.base
	case "goose":
		return "G", p.muted, p.base
	case "agy":
		return "ag", p.soft, p.text
	case "dsh":
		return "ds", p.accent, p.onAccent
	case "cursor":
		return "cu", p.text, p.base
	case "cline":
		return "cl", p.ok, p.base
	case "commandcode":
		return "cc", p.warn, p.base
	}
	r := []rune(id)
	if len(r) == 0 {
		return "?", p.hover, p.text
	}
	return strings.ToUpper(string(r[0])), p.hover, p.text
}

// agentBadge draws runner id's logo, or its lettered badge, in a size×size
// square.
func agentBadge(c *ui.Context, p *palette, id string, size float32) {
	c.Key("badge:" + id)
	if logo, ok := agentLogos[id]; ok {
		ui.Row(c).Size(size, size).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, logo).FontSize(size * 0.86).TextColor(p.text)
		})
		return
	}
	letters, bg, fg := badgeLetters(p, id)
	fs := size * 0.56
	if len([]rune(letters)) > 1 {
		fs = size * 0.44
	}
	ui.Row(c).Size(size, size).Radius(size * 0.28).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, letters).FontSize(fs).FontWeight(700).TextColor(fg).SingleLine()
	})
}

// toggleSwitch is a small on/off switch drawn from the palette.
func toggleSwitch(c *ui.Context, p *palette, label string, on bool, set func(bool)) {
	b := ui.ButtonBase(c).Size(34, 20).Radius(10).Padding(2).Label(label)
	b.OnClick(func() { set(!on) })
	if on {
		b.Background(p.accent)
	} else {
		b.Background(p.line)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center).Justify(map[bool]ui.Align{true: ui.End, false: ui.Start}[on]).Children(func() {
			knob := p.raised
			if on {
				knob = p.onAccent
			}
			ui.Column(c).Size(16, 16).Radius(8).Background(knob)
		})
	})
}

// agentModelsView is Sistem → Agent & model.
func (a *app) agentModelsView(c *ui.Context, p *palette) {
	page(c, p, T("Agent & model"), T("Agent yang muncul di pemilih model, agent dan model untuk sesi baru, dan model favorit."), nil, func() {
		card(c, p, T("SESI BARU"), func() {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("Agent bawaan")).FontSize(13).TextColor(p.text).Width(160)
				label := T("Ikuti sesi yang sedang dibuka")
				if i := a.agentIndex(a.prefs.DefaultAgent); i >= 0 {
					label = a.runners[i].Name()
				}
				ui.PopoverMenuButton(c, label, func(m *ui.Menu) {
					if m.Item(T("Ikuti sesi yang sedang dibuka")).Radio(a.prefs.DefaultAgent == "").Chosen() {
						a.setDefaultAgent("")
					}
					m.Separator()
					for i, r := range a.runners {
						if !a.installed(i) {
							continue
						}
						if m.Item(r.Name()).Radio(a.prefs.DefaultAgent == r.ID()).Chosen() {
							a.setDefaultAgent(r.ID())
						}
					}
				})
				if i := a.agentIndex(a.prefs.DefaultAgent); i >= 0 {
					agentBadge(c, p, a.runners[i].ID(), 20)
					if !a.installed(i) {
						ui.Text(c, T("tidak terpasang di device ini")).FontSize(12).TextColor(p.warn)
					}
				}
			})
			ui.Text(c, T("Model awal sesi baru adalah model bawaan agent-nya, diatur per agent di bawah.")).FontSize(12).TextColor(p.muted).Wrap()
		}).FillWidth()
		for i, r := range a.runners {
			c.Key("agentcard:" + r.ID())
			a.agentCard(c, p, i, r)
		}
	})
}

func (a *app) agentCard(c *ui.Context, p *palette, i int, r agent.Runner) {
	id := r.ID()
	installed := a.installed(i)
	card(c, p, "", func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			agentBadge(c, p, id, 26)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, r.Name()).FontSize(15).FontWeight(650).TextColor(p.text)
					if installed {
						pill(c, p, T("terpasang"), p.ok)
					} else {
						pill(c, p, T("tidak terpasang"), p.faint)
					}
					if a.prefs.DefaultAgent == id {
						pill(c, p, T("bawaan sesi baru"), p.accent)
					}
				})
				path := a.agentPath(i)
				if path == "" {
					path = "—"
				}
				ui.Text(c, path).Font(monoFont).FontSize(11).TextColor(p.muted).SingleLine().MinWidth(0).Selectable()
			})
		})
		if !installed {
			return
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("Tampil di pemilih")).FontSize(13).TextColor(p.text).Width(160)
			shown := !a.agentHidden(id)
			toggleSwitch(c, p, Tf("Tampilkan %s di pemilih", r.Name()), shown, func(on bool) { a.setAgentHidden(id, !on) })
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("Model bawaan")).FontSize(13).TextColor(p.text).Width(160)
			cur := a.prefs.DefaultModels[id]
			label := a.modelByID(i, cur).Label
			if cur == "" {
				label = T("Bawaan agent")
			}
			ui.PopoverMenuButton(c, label, func(m *ui.Menu) {
				for _, md := range a.defaultModelChoices(i) {
					text := md.Label
					if md.ID == "" {
						text = T("Bawaan agent")
					}
					if m.Item(text).Radio(cur == md.ID).Chosen() {
						a.setDefaultModel(id, md.ID)
					}
				}
			}).Label(Tf("Model bawaan %s", r.Name()))
			if e := a.catalog.errs[id]; e != "" {
				ui.Text(c, T("daftar model gagal")).FontSize(11).TextColor(p.warn).Tooltip(e)
			}
			if _, ok := r.(agent.ModelProber); ok && len(a.catalog.models[id]) <= 1 {
				if a.catalog.loading[id] {
					ui.Text(c, T("memuat…")).FontSize(11).TextColor(p.faint)
				} else {
					link(c, p, Tf("Muat daftar model %s", r.Name()), func() { a.probeModels(i) })
				}
			}
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Text(c, T("Favorit")).FontSize(13).TextColor(p.text).Width(160)
			pins := a.prefs.PinnedModels[id]
			if len(pins) == 0 {
				ui.Text(c, T("Belum ada. Tandai ★ di pemilih model.")).FontSize(12).TextColor(p.muted)
				return
			}
			ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(6).Children(func() {
				for _, mid := range pins {
					c.Key("pin:" + mid)
					label := a.modelByID(i, mid).Label
					ui.Row(c).Height(26).Padding(0, 4, 0, 10).Gap(4).Radius(13).Background(p.hover).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icStarFill).FontSize(11).TextColor(p.accent)
						ui.Text(c, label).FontSize(12).TextColor(p.text).SingleLine()
						x := ui.ButtonBase(c).Size(20, 20).Radius(10).Label(T("Hapus favorit ") + label)
						x.OnClick(func() { a.togglePin(id, mid) })
						if x.Hovered() {
							x.Background(p.line)
						}
						x.Children(func() {
							ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
								ui.Icon(c, icX).FontSize(11).TextColor(p.muted)
							})
						})
					})
				}
			})
		})
	}).FillWidth()
}

// defaultModelChoices is what the "Model bawaan" menu offers: a short
// catalog whole; a long one (opencode, pi) only the agent's default,
// favorites, recent models and the current choice, since a menu of
// hundreds is no use; the picker's ★ adds to it.
func (a *app) defaultModelChoices(i int) []agent.Model {
	all := a.modelsOf(a.runners[i])
	if len(all) <= 25 {
		return all
	}
	id := a.runners[i].ID()
	keep := map[string]bool{"": true, a.prefs.DefaultModels[id]: true}
	for _, m := range a.prefs.PinnedModels[id] {
		keep[m] = true
	}
	var out []agent.Model
	seen := map[string]bool{}
	for _, m := range all {
		if keep[m.ID] || m.Recent {
			out = append(out, m)
			seen[m.ID] = true
		}
	}
	for _, m := range slices.Sorted(maps.Keys(keep)) { // pinned or chosen but not (yet) in the catalog
		if !seen[m] {
			out = append(out, a.modelByID(i, m))
		}
	}
	return out
}

// agentPath is where runner i's binary is on this device, looked up with
// installed (once per launch), never while drawing.
func (a *app) agentPath(i int) string {
	a.installed(i)
	if i < 0 || i >= len(a.runnerPaths) {
		return ""
	}
	return a.runnerPaths[i]
}
