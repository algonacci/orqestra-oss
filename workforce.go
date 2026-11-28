package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// AI Workforce → Agents. In phase 1 an "agent" is a runtime adapter
// (Claude Code, opencode, pi) with its accounts and models; named agent
// profiles with roles and permission policies per execution context come
// in phase 3.

func (a *app) agentsView(c *ui.Context, p *palette) {
	page(c, p, T("Agent"), T("Runtime yang dijalankan Orqestra, akun, model, dan pemakaiannya."), func() {
		primaryButton(c, p, T("Sesi agent baru"), a.newSession)
	}, func() {
		week := a.scopedRuns(startOfDay(a.now()).AddDate(0, 0, -6))
		w, _ := c.Size()
		cols := 3
		if w < 1180 {
			cols = 1
		}
		ui.Grid(c).Columns(cols).Gap(14).FillWidth().Children(func() {
			for i, r := range a.runners {
				c.Key("runtime:" + r.ID())
				sessions, running := 0, 0
				for _, ch := range a.chats {
					if ch.agent == i && a.inScope(ch) {
						sessions++
						if ch.busy {
							running++
						}
					}
				}
				runs, failed := 0, 0
				var cost float64
				for _, run := range week {
					if run.Runtime == r.ID() {
						runs++
						cost += run.CostUSD
						if run.Status == "error" {
							failed++
						}
					}
				}
				card(c, p, "RUNTIME", func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icBot).FontSize(16).TextColor(p.accent)
						ui.Text(c, r.Name()).FontSize(15).FontWeight(650).TextColor(p.text).Grow(1)
						if running > 0 {
							pill(c, p, Tf("%d jalan", running), p.accent)
						}
					})
					models := len(a.catalog.models[r.ID()])
					modelText := T("model bawaan agent")
					switch {
					case a.catalog.loading[r.ID()]:
						modelText = T("memuat model…")
					case a.catalog.errs[r.ID()] != "":
						modelText = T("model tidak terbaca")
					case models > 0:
						modelText = Tf("%d model", models)
					}
					property(c, p, "MODEL", modelText)
					property(c, p, T("SESI"), Tf("%d sesi", sessions))
					costText := T("belum ada run")
					if runs > 0 {
						costText = Tf("%d run · %d gagal · $%.2f", runs, failed, cost)
					}
					property(c, p, T("7 HARI"), costText)
				}).FillWidth()
			}
		})
		if len(a.profiles) > 0 {
			card(c, p, T("AKUN CLAUDE"), func() {
				ui.Text(c, T("Akun dipakai per sesi; sesi terikat ke akun tempat ia dibuat. Klik akun untuk memakainya di sesi Claude yang sedang dibuka.")).
					FontSize(12).TextColor(p.muted).Wrap()
				a.limitsPanel(c, p)
			}).FillWidth()
		}
		card(c, p, T("PROFIL AGENT"), func() {
			empty(c, p, T("Belum ada profil agent"),
				T("Profil (nama, peran, runtime, model, akun, skill, dan kebijakan izin per konteks) belum dibangun. Agent tidak dimiliki satu domain: aksesnya ditentukan konteks tempat ia dijalankan."))
		}).FillWidth()
	})
}

func (a *app) runsView(c *ui.Context, p *palette) {
	runs := a.scopedRuns(a.now().Add(-runWindow))
	page(c, p, T("Run"), Tf("Setiap giliran agent selama 30 hari terakhir: %d run.", len(runs)), nil, func() {
		card(c, p, "", func() {
			if len(runs) == 0 {
				empty(c, p, T("Belum ada run"), T("Run tercatat sejak versi ini; giliran dari sebelum SQLite tidak punya catatan run."))
				return
			}
			header := func() {
				ui.Row(c).FillWidth().Gap(10).Padding(0, 8).Children(func() {
					for _, h := range []struct {
						t string
						w float32
					}{{"", 14}, {N("WAKTU"), 92}, {"AGENT", 96}, {N("SESI"), 0}, {"TOKEN", 110}, {N("BIAYA"), 64}, {N("DURASI"), 64}} {
						t := ui.Text(c, T(h.t)).Font(monoFont).FontSize(10).TextColor(p.faint)
						if h.w > 0 {
							t.Width(h.w)
						} else {
							t.Grow(1).MinWidth(0)
						}
					}
				})
			}
			header()
			for i, r := range runs {
				if i >= 300 {
					break
				}
				c.Key(r.ID)
				mark, tone := runMark(p, r.Status)
				title := r.Prompt
				ch, idx := a.chatByUID(r.SessionID)
				if ch != nil {
					title = chatTitle(ch)
				} else if strings.HasPrefix(r.SessionID, "cli:") {
					title = "orq · " + title // recorded by `orq run`, no chat in the app
				}
				b := ui.ButtonBase(c).FillWidth().Padding(5, 8).Radius(6).Label("Run " + title)
				if idx >= 0 {
					b.OnClick(func() { a.openSession(idx) })
				}
				if b.Hovered() {
					b.Background(p.hover)
				}
				if r.Error != "" {
					b.Tooltip(r.Error)
				}
				b.Children(func() {
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, mark).Font(monoFont).FontSize(12).TextColor(tone).Width(14)
						ui.Text(c, r.Started.Format("02 Jan 15:04")).Font(monoFont).FontSize(11).TextColor(p.muted).Width(92)
						ui.Text(c, strings.ToLower(runtimeName(a, r.Runtime))).Font(monoFont).FontSize(11).TextColor(p.muted).Width(96).SingleLine()
						ui.Text(c, title).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
						ui.Text(c, tokens(r.Input+r.CacheRead+r.CacheWrite)+" / "+tokens(r.Output)).Font(monoFont).FontSize(11).TextColor(p.muted).Width(110)
						ui.Text(c, fmt.Sprintf("$%.2f", r.CostUSD)).Font(monoFont).FontSize(11).TextColor(p.text).Width(64)
						dur := "…"
						if !r.Ended.IsZero() {
							dur = r.Ended.Sub(r.Started).Round(time.Second).String()
						}
						ui.Text(c, dur).Font(monoFont).FontSize(11).TextColor(p.faint).Width(64)
					})
				})
			}
		}).FillWidth()
	})
}
