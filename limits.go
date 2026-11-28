package main

import (
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// The sidebar's Claude limits panel: every account's 5-hour and 7-day use,
// always in view, so the owner sees which account still has room before
// starting a chat instead of after a turn fails on a limit. Numbers come from
// `claude -p /usage` (no model quota).

// limitsEvery is how often the panel re-asks while the app is open: four
// accounts = four short processes per tick.
const limitsEvery = 5 * time.Minute

func (a *app) scheduleLimits() {
	a.after(limitsEvery, func() {
		a.host.Update(func() {
			if a.closed {
				return
			}
			a.refreshLimits(false)
			a.scheduleLimits()
		})
	})
}

// accountOf is the profile a Claude chat runs under: its own, else the
// default profile (CLAUDE_CONFIG_DIR unset).
func (a *app) accountOf(ch *chat) string {
	if a.runnerOf(ch).ID() != "claude" {
		return ""
	}
	if ch.account != "" {
		return ch.account
	}
	for _, p := range a.profiles {
		if p.Default(a.home) {
			return p.Name
		}
	}
	return ""
}

// limitsAfterTurn marks the account a Claude turn ran under as stale and
// asks again: its numbers just changed.
func (a *app) limitsAfterTurn(ch *chat) {
	name := a.accountOf(ch)
	if name == "" || a.limitsAt == nil {
		return
	}
	delete(a.limitsAt, name)
	a.refreshLimits(false)
}

// limitsUpdated is the newest time any account answered.
func (a *app) limitsUpdated() time.Time {
	var t time.Time
	for _, at := range a.limitsAt {
		if at.After(t) {
			t = at
		}
	}
	return t
}

func (a *app) limitsPanel(c *ui.Context, p *palette) {
	if len(a.profiles) == 0 {
		return
	}
	open := a.prefs.LimitsOpen
	ui.Column(c).FillWidth().Padding(6, 8).Gap(2).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			ic := icRight
			if open {
				ic = icDown
			}
			h := ui.ButtonBase(c).Grow(1).Height(24).Padding(0, 4).Radius(6).Label(T("Limit Claude"))
			h.OnClick(func() { a.changePrefs(func(s *settings) { s.LimitsOpen = !s.LimitsOpen }) })
			if h.Hovered() {
				h.Background(p.hover)
			}
			h.Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, ic).FontSize(11).TextColor(p.faint)
					ui.Text(c, T("LIMIT CLAUDE")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
					ui.Spacer(c)
					if t := a.limitsUpdated(); !t.IsZero() {
						ui.Text(c, ago(a.now(), t)).Font(monoFont).FontSize(10).TextColor(p.faint)
					}
				})
			})
			loading := false
			for _, v := range a.limitsLoading {
				loading = loading || v
			}
			r := iconButton(c, p, icRefresh, T("Perbarui limit"), func() { a.refreshLimits(true) }).Disabled(loading)
			if loading {
				r.Tooltip(T("Memeriksa…"))
			} else {
				r.Tooltip(T("Perbarui limit (tanpa memakai kuota)"))
			}
		})
		if !open {
			return
		}
		current := a.accountOf(a.cur())
		for _, pr := range a.profiles {
			c.Key("limit/" + pr.Name)
			a.limitRow(c, p, pr, pr.Name == current)
		}
	})
}

func (a *app) limitRow(c *ui.Context, p *palette, pr agent.ClaudeProfile, current bool) {
	lim, asked := a.limits[pr.Name]
	b := ui.ButtonBase(c).FillWidth().Padding(5, 6).Radius(6).Label(T("Limit akun ") + pr.Name)
	b.OnClick(func() { a.setAccount(pr.Name) }) // only acts on an idle Claude chat
	if b.Hovered() {
		b.Background(p.hover)
	}
	var tip []string
	if lim.Known() {
		if lim.SessionReset != "" {
			tip = append(tip, T("5 jam reset ")+lim.SessionReset)
		}
		if lim.WeekReset != "" {
			tip = append(tip, T("7 hari reset ")+lim.WeekReset)
		}
	}
	if pr.Email != "" {
		tip = append(tip, pr.Email)
	}
	if a.runnerOf(a.cur()).ID() == "claude" && !current {
		tip = append(tip, T("Klik: pakai akun ini untuk chat sekarang"))
	}
	if len(tip) > 0 {
		b.Tooltip(strings.Join(tip, "\n"))
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					if current {
						ui.Column(c).Size(6, 6).Radius(3).Background(p.accent)
					}
					ui.Text(c, pr.Name).FontSize(12.5).TextColor(p.text).SingleLine().MinWidth(0)
				})
				switch {
				case lim.SignInEnds != "":
					ui.Text(c, T("login habis ")+shortDates(lim.SignInEnds)).FontSize(10).TextColor(p.warn).SingleLine().MinWidth(0)
				case asked && !pr.LoggedIn:
					ui.Text(c, T("belum login")).FontSize(10).TextColor(p.warn)
				case asked && !lim.Known():
					ui.Text(c, T("limit tak terbaca")).FontSize(10).TextColor(p.faint)
				}
			})
			switch {
			case lim.Known():
				a.limitBars(c, p, lim)
			case a.limitsLoading[pr.Name] || !asked:
				ui.Text(c, "…").FontSize(11).TextColor(p.faint)
			}
		})
	})
}

// shortDates turns "2026-11-27 – 2026-11-30" into "27–30 Nov".
func shortDates(s string) string {
	parts := strings.Split(s, " – ")
	var ds []time.Time
	for _, p := range parts {
		d, err := time.Parse("2006-01-02", strings.TrimSpace(p))
		if err != nil {
			return s
		}
		ds = append(ds, d)
	}
	switch {
	case len(ds) == 1:
		return ds[0].Format("2 Jan")
	case len(ds) == 2 && ds[0].Month() == ds[1].Month():
		return ds[0].Format("2") + "–" + ds[1].Format("2 Jan")
	case len(ds) == 2:
		return ds[0].Format("2 Jan") + "–" + ds[1].Format("2 Jan")
	}
	return s
}
