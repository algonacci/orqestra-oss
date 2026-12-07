package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// Claude accounts: each profile is its own CLAUDE_CONFIG_DIR (login and
// sessions). A chat is pinned to one account once it has a session, because
// `claude --resume` only finds sessions under the account that made them.

// loadProfiles discovers the profiles (file reads only) and then asks each
// for its account on its own goroutine, as the model lists are loaded.
func (a *app) loadProfiles() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	a.home = home
	a.profiles = agent.ClaudeProfiles(home)
	a.refreshLimits(true)
	a.scheduleLimits()
}

func (a *app) claudeRunner() agent.Claude {
	for _, r := range a.runners {
		if c, ok := r.(agent.Claude); ok {
			return c
		}
	}
	return agent.Claude{}
}

// limitsStale is how long usage numbers are shown before the picker asks
// again. /usage costs no model quota, but each call is a process and a
// request per account.
const limitsStale = 2 * time.Minute

// refreshLimits asks each profile for its account and its 5h/7d usage, one
// goroutine per profile. Without force it skips profiles asked recently or
// still being asked.
func (a *app) refreshLimits(force bool) {
	if a.limits == nil {
		a.limits, a.limitsAt, a.limitsLoading = map[string]agent.ClaudeLimits{}, map[string]time.Time{}, map[string]bool{}
	}
	if len(a.profiles) == 0 {
		return
	}
	claude := a.claudeRunner()
	now := a.now()
	for i, p := range a.profiles {
		if a.limitsLoading[p.Name] || (!force && now.Sub(a.limitsAt[p.Name]) < limitsStale) {
			continue
		}
		a.limitsLoading[p.Name] = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			st := claude.Status(ctx, p)
			lim := agent.ClaudeLimits{Session: -1, Week: -1}
			if st.LoggedIn {
				lim, _ = claude.Limits(ctx, st)
			}
			a.host.Update(func() {
				a.limitsLoading[p.Name] = false
				a.limitsAt[p.Name] = a.now()
				if i < len(a.profiles) && a.profiles[i].Dir == st.Dir {
					a.profiles[i] = st
					a.limits[p.Name] = lim
				}
			})
		}()
	}
}

// useRoomiest moves the current chat to the account with the most room.
func (a *app) useRoomiest() {
	if name, ok := agent.Roomiest(a.profiles, a.limits); ok {
		a.setAccount(name)
	}
}

// limitText is "5j 5% · 7h 63%", or "" when unknown.
func limitText(l agent.ClaudeLimits) string {
	if !l.Known() {
		return ""
	}
	pct := func(v int) string {
		if v < 0 {
			return "?"
		}
		return fmt.Sprintf("%d%%", v)
	}
	return T("5j ") + pct(l.Session) + " · " + T("7h ") + pct(l.Week)
}

func (a *app) profile(name string) (agent.ClaudeProfile, bool) {
	for _, p := range a.profiles {
		if p.Name == name {
			return p, true
		}
	}
	return agent.ClaudeProfile{}, false
}

// configDirFor is the CLAUDE_CONFIG_DIR a chat's turn runs under.
func (a *app) configDirFor(ch *chat) (string, error) {
	if ch.account == "" || a.runnerOf(ch).ID() != "claude" {
		return "", nil
	}
	p, ok := a.profile(ch.account)
	if !ok {
		return "", fmt.Errorf(T("akun Claude %q tidak ditemukan; pilih akun lain di pemilih model"), ch.account)
	}
	return p.Dir, nil
}

func (a *app) setAccount(name string) {
	ch := a.cur()
	if a.quitting || ch.busy || ch.moving || a.runnerOf(ch).ID() != "claude" || name == ch.account {
		return
	}
	to, ok := a.profile(name)
	if !ok && name != "" {
		return
	}
	switched := func() {
		ch.account = name
		ch.updated = a.now()
		ch.focus = ch == a.cur()
		a.persist()
		a.pushChat(ch)
	}
	if ch.sessionID == "" {
		switched()
		return
	}
	from, err := a.configDirFor(ch)
	if err != nil {
		ch.add(roleError, err.Error(), "")
		a.persist()
		return
	}
	fromDir, toDir, session := claudeDir(from), claudeDir(to.Dir), ch.sessionID
	if fromDir == toDir {
		switched()
		return
	}
	ch.moving = true
	copySession := a.copyClaudeSession
	go func() {
		err := copySession(fromDir, toDir, session)
		a.host.Update(func() {
			ch.moving = false
			if a.closed || a.quitting {
				return
			}
			if _, i := a.chatByUID(ch.uid); i < 0 {
				return
			}
			if err != nil {
				ch.add(roleError, Tf("Sesi tidak bisa dipindah ke akun %s: %v", name, err), "")
				a.persist()
				return
			}
			switched()
		})
	}()
}

// accountLabel is how the pill and the picker name a chat's account.
func (a *app) accountLabel(ch *chat) string {
	if a.runnerOf(ch).ID() != "claude" || len(a.profiles) < 2 {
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
	return T("akun bawaan")
}

// accountRows lists the Claude accounts in the model popover.
// claude is runner index of Claude Code; a chat on another agent switches
// to it (with its default model) before the account is set.
func (a *app) accountRows(c *ui.Context, p *palette, ch *chat, claude int) {
	if len(a.profiles) < 2 {
		return
	}
	current := a.accountLabel(ch)
	ui.Row(c).FillWidth().Padding(8, 8, 4, 8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, T("AKUN CLAUDE")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
		ui.Spacer(c)
		if best, ok := agent.Roomiest(a.profiles, a.limits); ok && best != current {
			b := ui.ButtonBase(c).Height(22).Padding(0, 8).Radius(6).Label(T("Pakai akun paling lega: ") + best)
			b.OnClick(func() {
				a.modelMenu = false
				if a.cur().agent != claude {
					a.setModel(claude, a.defaultModel(claude))
				}
				a.useRoomiest()
			})
			if b.Hovered() {
				b.Background(p.soft)
			}
			b.Children(func() { ui.Text(c, T("paling lega: ")+best).FontSize(11).TextColor(p.accent) })
		}
	})
	for _, pr := range a.profiles {
		c.Key("account/" + pr.Name)
		detail := pr.Email
		if detail == "" {
			detail = T("memeriksa…")
		}
		lim := a.limits[pr.Name]
		b := ui.ButtonBase(c).FillWidth().Height(44).Padding(0, 8).Radius(8).Label(T("Akun ") + pr.Name)
		b.OnClick(func() {
			a.modelMenu = false
			if a.cur().agent != claude {
				a.setModel(claude, a.defaultModel(claude))
			}
			a.setAccount(pr.Name)
		})
		if b.Hovered() {
			b.Background(p.hover)
		}
		if lim.Known() {
			b.Tooltip(T("5 jam reset ") + lim.SessionReset + "\n" + T("7 hari reset ") + lim.WeekReset)
		}
		b.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, pr.Name).FontSize(13).FontWeight(600).TextColor(p.text)
						if pr.Plan != "" {
							ui.Text(c, pr.Plan).Font(monoFont).FontSize(10).TextColor(p.faint)
						}
					})
					ui.Text(c, detail).Font(monoFont).FontSize(10.5).TextColor(p.muted).SingleLine().MinWidth(0)
				})
				switch {
				case lim.Known():
					a.limitBars(c, p, lim)
				case a.limitsLoading[pr.Name]:
					ui.Text(c, "…").FontSize(11).TextColor(p.faint)
				case pr.LoggedIn:
					// /usage sometimes omits the limit lines (default profile, 23 Nov).
					ui.Text(c, T("limit tak terbaca")).FontSize(10.5).TextColor(p.faint)
				}
				// A fixed slot keeps the bars aligned whether or not a row is checked.
				ui.Row(c).Width(16).Justify(ui.End).Children(func() {
					if pr.Name == current {
						ui.Icon(c, icCheck).FontSize(14).TextColor(p.accent)
					}
				})
			})
		})
	}
}

// limitBars draws the 5-hour and 7-day use as two short bars with numbers;
// a window at 80% or more turns to the warning color.
func (a *app) limitBars(c *ui.Context, p *palette, l agent.ClaudeLimits) {
	bar := func(label string, v int) {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).Font(monoFont).FontSize(10).TextColor(p.faint)
			fill := p.ok
			switch {
			case v >= 80:
				fill = p.danger
			case v >= 50:
				fill = p.warn
			}
			ui.Row(c).Width(44).Height(5).Radius(3).Background(p.hover).Children(func() {
				if v > 0 {
					ui.Column(c).Width(44 * float32(min(v, 100)) / 100).FillHeight().Radius(3).Background(fill)
				}
			})
			txt := "?"
			if v >= 0 {
				txt = fmt.Sprintf("%d%%", v)
			}
			ui.Text(c, txt).Font(monoFont).FontSize(10).TextColor(p.muted).Width(28)
		})
	}
	ui.Column(c).Gap(3).Label(limitText(l)).Children(func() {
		bar(T("5j"), l.Session)
		bar(T("7h"), l.Week)
	})
}
