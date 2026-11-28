package main

import (
	"context"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// An agent can stop mid-turn to ask the owner multiple-choice questions or
// to have a plan approved (Cursor: cursor/ask_question, cursor/create_plan,
// agent/acp.go). As with tool approvals, the agent goroutine waits on reply
// while the chat shows the card above its composer; Stop, quitting or a new
// generation answers it as cancelled, so nothing waits forever.

type pendingAsk struct {
	q      agent.Ask
	reply  chan agent.AskAnswer // buffered 1
	chosen map[string][]string  // question ID → option IDs picked so far
}

// asker is the Request.Ask of one turn of ch.
func (a *app) asker(ch *chat, gen uint64, name string) func(context.Context, agent.Ask) agent.AskAnswer {
	return func(ctx context.Context, q agent.Ask) agent.AskAnswer {
		reply := make(chan agent.AskAnswer, 1)
		a.host.Update(func() {
			if a.closed || a.quitting || gen != ch.gen || !ch.busy {
				reply <- agent.AskAnswer{Cancelled: true}
				return
			}
			ch.dropAsk() // one at a time: an earlier unanswered one is withdrawn
			ch.asking = &pendingAsk{q: q, reply: reply, chosen: map[string][]string{}}
			what, kind := T("pertanyaan"), "agent.asked"
			if q.Plan {
				what, kind = T("rencana"), "agent.plan"
			}
			ch.status = N("Menunggu jawaban")
			a.notifyChat(ch, Tf("%s menunggu %s", name, what), q.Title)
			a.logChatEvent(ch, kind, "session", ch.uid, Tf("%s menunggu %s · %s", name, what, chatTitle(ch)), "")
		})
		select {
		case ans := <-reply:
			return ans
		case <-ctx.Done():
			a.host.Update(func() {
				if ch.asking != nil && ch.asking.reply == reply {
					ch.asking = nil
				}
			})
			return agent.AskAnswer{Cancelled: true}
		}
	}
}

// answerAsk replies to ch's open question or plan.
func (a *app) answerAsk(ch *chat, ans agent.AskAnswer) {
	pa := ch.asking
	if pa == nil {
		return
	}
	ch.asking = nil
	pa.reply <- ans
	if ch.busy {
		ch.status = a.runnerOf(ch).Name() + N(" sedang bekerja…")
	}
	ch.focus = ch == a.cur()
	a.persist()
}

// dropAsk withdraws an open question when its turn ends without an answer.
func (ch *chat) dropAsk() {
	if ch.asking != nil {
		ch.asking.reply <- agent.AskAnswer{Cancelled: true}
		ch.asking = nil
	}
}

// pick toggles option o of question q: one choice replaces the other unless
// the question allows several.
func (pa *pendingAsk) pick(q agent.AskQuestion, o string) {
	cur := pa.chosen[q.ID]
	if !q.Multiple {
		pa.chosen[q.ID] = []string{o}
		return
	}
	var next []string
	found := false
	for _, v := range cur {
		if v == o {
			found = true
			continue
		}
		next = append(next, v)
	}
	if !found {
		next = append(next, o)
	}
	pa.chosen[q.ID] = next
}

// complete reports whether every question has an answer.
func (pa *pendingAsk) complete() bool {
	for _, q := range pa.q.Questions {
		if len(pa.chosen[q.ID]) == 0 {
			return false
		}
	}
	return true
}

func (a *app) askCard(c *ui.Context, p *palette, ch *chat) {
	pa := ch.asking
	if pa == nil {
		return
	}
	q, name := pa.q, a.runnerOf(ch).Name()
	label := Tf("%s bertanya", name)
	if q.Plan {
		label = Tf("%s mengusulkan rencana", name)
	}
	ui.Column(c).FillWidth().Padding(10).Gap(8).Radius(10).Background(p.base).Border(1, p.accent).Label(label).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icSparkles).FontSize(13).TextColor(p.accent)
			title := label
			if q.Title != "" {
				title += " · " + q.Title
			}
			ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(p.text).Wrap().Grow(1).MinWidth(0)
		})
		if q.Plan {
			a.planBody(c, p, q)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				ghostButton(c, p, T("Tolak rencana"), func() { a.answerAsk(ch, agent.AskAnswer{}) })
				primaryButton(c, p, T("Setujui rencana"), func() { a.answerAsk(ch, agent.AskAnswer{Answered: true}) })
			})
			return
		}
		for _, qq := range q.Questions {
			c.Key("ask:" + qq.ID)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				prompt := qq.Prompt
				if qq.Multiple {
					prompt += " " + T("(boleh lebih dari satu)")
				}
				ui.Text(c, prompt).FontSize(12.5).TextColor(p.text).Wrap()
				ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
					for _, o := range qq.Options {
						c.Key("opt:" + o.ID)
						on := contains(pa.chosen[qq.ID], o.ID)
						b := ui.ButtonBase(c).Height(28).Padding(0, 12).Radius(14).Label(qq.Prompt + " · " + o.Label)
						b.OnClick(func() { pa.pick(qq, o.ID) })
						switch {
						case on:
							b.Background(p.soft).Border(1, p.accent)
						case b.Hovered():
							b.Background(p.hover).Border(1, p.line)
						default:
							b.Border(1, p.line)
						}
						b.Children(func() {
							ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
								if on {
									ui.Icon(c, icCheck).FontSize(12).TextColor(p.accent)
								}
								ui.Text(c, o.Label).FontSize(12.5).TextColor(p.text)
							})
						})
					}
				})
			})
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			ghostButton(c, p, T("Lewati"), func() { a.answerAsk(ch, agent.AskAnswer{}) })
			send := primaryButton(c, p, T("Kirim jawaban"), func() {
				if pa.complete() {
					a.answerAsk(ch, agent.AskAnswer{Answered: true, Selected: pa.chosen})
				}
			})
			if !pa.complete() {
				send.Disabled(true)
			}
		})
	})
}

// planBody shows a proposed plan: its overview, the markdown, the todos.
func (a *app) planBody(c *ui.Context, p *palette, q agent.Ask) {
	if q.Overview != "" {
		ui.Text(c, q.Overview).FontSize(12.5).TextColor(p.muted).Wrap()
	}
	ui.Scroll(c).MaxHeight(260).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(6, 8).Gap(6).Radius(6).Background(p.raised).Children(func() {
			markdown.View(c, q.Body, a.markdown()).FillWidth()
			for i, td := range q.Todos {
				c.Key(i)
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "○").Font(monoFont).FontSize(12).TextColor(p.faint)
					ui.Text(c, td).FontSize(12.5).TextColor(p.text).Wrap().Grow(1).MinWidth(0)
				})
			}
		})
	})
}
