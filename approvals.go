package main

import (
	"context"
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// Claude's permission prompts come to the owner instead of being denied
// (agent/claude_approve.go). The agent goroutine blocks on reply while the
// chat shows the request above its composer; Stop, quitting or another
// generation answers it with a denial so nothing waits forever.

type pendingApproval struct {
	req   agent.ApprovalRequest
	reply chan agent.Approval // buffered 1: answering never blocks the UI
	close func(status string) // records the answer or expiry; nil in some tests
}

func (pa *pendingApproval) closeAs(status string) {
	if pa.close != nil {
		pa.close(status)
	}
}

// approver is the Request.Approve of one turn of ch.
func (a *app) approver(ch *chat, gen uint64, name string) func(context.Context, agent.ApprovalRequest) agent.Approval {
	return func(ctx context.Context, r agent.ApprovalRequest) agent.Approval {
		reply := make(chan agent.Approval, 1)
		a.host.Update(func() {
			if a.closed || a.quitting || gen != ch.gen || !ch.busy {
				reply <- agent.Approval{}
				return
			}
			ch.pending = &pendingApproval{req: r, reply: reply, close: a.requestApproval(ch, r)}
			ch.status = N("Menunggu izin: ") + r.Tool
			a.notifyChat(ch, Tf("%s minta izin · %s", name, r.Tool), r.Summary)
		})
		select {
		case ans := <-reply:
			return ans
		case <-ctx.Done():
			a.host.Update(func() {
				if ch.pending != nil && ch.pending.reply == reply {
					ch.pending.closeAs("expired")
					ch.pending = nil
				}
			})
			return agent.Approval{}
		}
	}
}

// answer replies to ch's open request. Always keeps the suggested rules for
// this chat's later turns too (they go into --allowedTools).
func (a *app) answer(ch *chat, allow, always bool) {
	pa := ch.pending
	if pa == nil {
		return
	}
	ch.pending = nil
	switch {
	case allow && always:
		pa.closeAs("approved_always")
	case allow:
		pa.closeAs("approved")
	default:
		pa.closeAs("denied")
	}
	if allow && always {
		for _, rule := range pa.req.Rules {
			if !contains(ch.allowRules, rule) {
				ch.allowRules = append(ch.allowRules, rule)
			}
		}
	}
	pa.reply <- agent.Approval{Allow: allow, Always: always}
	if ch.busy {
		ch.status = a.runnerOf(ch).Name() + N(" sedang bekerja…")
	}
	ch.focus = ch == a.cur()
	a.persist()
}

// dropPending denies an open request when its turn ends without an answer.
func (ch *chat) dropPending() {
	if ch.pending != nil {
		ch.pending.closeAs("expired")
		ch.pending.reply <- agent.Approval{}
		ch.pending = nil
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (a *app) approvalCard(c *ui.Context, p *palette, ch *chat) {
	pa := ch.pending
	if pa == nil {
		return
	}
	r := pa.req
	ui.Column(c).FillWidth().Padding(10).Gap(8).Radius(10).Background(p.base).Border(1, p.warn).
		Label(Tf("Permintaan izin %s", r.Tool)).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icAlert).FontSize(13).TextColor(p.warn)
			ui.Text(c, Tf("%s minta izin · %s", a.runnerOf(ch).Name(), r.Tool)).FontSize(12.5).FontWeight(600).TextColor(p.text)
		})
		ui.Text(c, r.Summary).Font(monoFont).FontSize(12).TextColor(p.text).Wrap().Selectable().
			FillWidth().Padding(6, 8).Radius(6).Background(p.raised)
		if r.Reason != "" && r.Reason != "This command requires approval" {
			ui.Text(c, r.Reason).FontSize(11).TextColor(p.muted).Wrap()
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			ghostButton(c, p, T("Tolak"), func() { a.answer(ch, false, false) })
			if len(r.Rules) > 0 {
				ghostButton(c, p, T("Izinkan terus di chat ini"), func() { a.answer(ch, true, true) }).
					Tooltip(T("Tanpa tanya lagi di chat ini: ") + strings.Join(r.Rules, ", "))
			}
			primaryButton(c, p, T("Izinkan"), func() { a.answer(ch, true, false) })
		})
	})
}
