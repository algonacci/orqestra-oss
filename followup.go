package main

import (
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// Sending while the agent works, as in the Claude Code CLI. Claude gets the message at once on its open input: it reads it
// at the next tool boundary, or answers it as a further turn in the same
// process (both tested live). opencode and pi have no input during a turn, so
// their messages queue; so does a Claude message that arrived after Claude's
// input closed. A turn that ends normally sends the queue as the next turn;
// a stopped or failed one keeps it for the owner to send.

type sentFollowup struct {
	msg       *message
	delivered chan bool
}

// sendDuring shows prompt as the owner's message and hands it to the running
// turn, or queues it.
func (a *app) sendDuring(ch *chat, prompt string, images []string) {
	m := ch.add(roleUser, prompt, "")
	m.images = images
	ch.input, ch.attach, ch.attachErr = "", nil, ""
	ch.updated = a.now()
	ch.streaming = nil // the agent's next text starts a new message
	m.queued = true
	if ch.followups != nil {
		done := make(chan bool, 1)
		text, imgs := splitAttachments(prompt, images)
		select {
		case ch.followups <- agent.Followup{Text: text, Images: imgs, Delivered: done}:
			m.queued = false // optimistic; endFollowups requeues what did not arrive
			ch.sentDuring = append(ch.sentDuring, sentFollowup{msg: m, delivered: done})
		default:
		}
	}
	a.persistSoon()
}

// endFollowups closes the turn's follow-up channel; what never reached the
// agent is queued again.
func (ch *chat) endFollowups() {
	for _, s := range ch.sentDuring {
		select {
		case ok := <-s.delivered:
			if !ok {
				s.msg.queued = true
			}
		default:
			s.msg.queued = true
		}
	}
	ch.followups, ch.sentDuring = nil, nil
}

func (ch *chat) queuedMessages() []*message {
	var out []*message
	for _, m := range ch.msgs {
		if m.role == roleUser && m.queued {
			out = append(out, m)
		}
	}
	return out
}

// sendQueue sends every queued message as one turn.
func (a *app) sendQueue(ch *chat) {
	q := ch.queuedMessages()
	if len(q) == 0 || ch.busy || a.closed || a.quitting {
		return
	}
	var texts, images []string
	for _, m := range q {
		texts = append(texts, m.text)
		images = append(images, m.images...)
		m.queued = false
	}
	a.startTurn(ch, strings.Join(texts, "\n\n"), images)
}

// queueBar offers the queue after a stopped or failed turn.
func (a *app) queueBar(c *ui.Context, p *palette, ch *chat) {
	n := len(ch.queuedMessages())
	if n == 0 || ch.busy {
		return
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icAlert).FontSize(12).TextColor(p.warn)
		ui.Text(c, Tf("%s antre belum terkirim", pluralPesan(n))).FontSize(12).TextColor(p.warn).Grow(1)
		linkButton(c, p, T("Kirim antrean"), func() { a.sendQueue(ch) })
		linkButton(c, p, T("Buang"), func() {
			a.ask(T("Buang pesan yang antre?"), Tf("%s tidak akan dikirim ke agent.", pluralPesan(n)), T("Buang"), func() {
				for _, m := range ch.queuedMessages() {
					m.queued = false
					m.text += " (dibatalkan)"
				}
				a.persist()
			})
		})
	})
}

func pluralPesan(n int) string { return Tf("%d pesan", n) }
