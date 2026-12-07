package main

import (
	"fmt"
	"strings"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

const handoffMax = 6000 // runes

type handoffTarget struct {
	label   string
	agent   int    // index into a.runners
	account string // Claude profile for a same-agent move, "" otherwise
}

func (a *app) handoffTargets(ch *chat) []handoffTarget {
	var out []handoffTarget
	if a.runnerOf(ch).ID() == "claude" {
		best, _ := agent.Roomiest(a.profiles, a.limits)
		for _, pr := range a.profiles {
			if !pr.LoggedIn || pr.Name == ch.account || pr.Name == "" {
				continue
			}
			t := handoffTarget{label: "Claude · " + pr.Name, agent: ch.agent, account: pr.Name}
			if l, ok := a.limits[pr.Name]; ok && limitText(l) != "" {
				t.label += " (" + limitText(l) + ")"
			}
			if pr.Name == best {
				out = append([]handoffTarget{t}, out...)
			} else {
				out = append(out, t)
			}
		}
	}
	for _, i := range a.pickerAgents(ch.agent) {
		if i != ch.agent {
			out = append(out, handoffTarget{label: a.runners[i].Name(), agent: i})
		}
	}
	return out
}

func (a *app) handOff(t handoffTarget) {
	ch := a.cur()
	if a.quitting || ch.busy || ch.moving {
		return
	}
	if t.account != "" && t.agent == ch.agent {
		a.setAccount(t.account)
		return
	}
	brief := handoffBrief(ch, a.runnerOf(ch).Name(), a.accountLabel(ch))
	from := ch
	a.openChat(t.agent, from.dir)
	nc := a.cur()
	nc.entities = append([]string(nil), from.entities...)
	nc.domains = append([]string(nil), from.domains...)
	nc.projects = append([]string(nil), from.projects...)
	nc.clients = append([]string(nil), from.clients...)
	nc.task = from.task
	nc.input = brief
	nc.focus = true
	from.add(roleNotice, Tf("Dilanjutkan di %s", a.runners[t.agent].Name()), "")
	a.persist()
	a.navigate(route{view: viewSessions})
}

// Keep recent turns when the transcript exceeds the brief budget.
func handoffBrief(ch *chat, agentName, account string) string {
	var head strings.Builder
	head.WriteString("# Lanjutan pekerjaan dari " + agentName)
	if account != "" {
		head.WriteString(" (" + account + ")")
	}
	head.WriteString("\n\n")
	if ch.title != "" {
		head.WriteString("Sesi: " + ch.title + "\n")
	}
	head.WriteString("Folder kerja: `" + ch.dir + "`\n\n")
	first := ""
	var tools []string
	seen := map[string]bool{}
	for _, m := range ch.msgs {
		if m.role == roleUser && first == "" {
			first = m.text
		}
		if m.role == roleTool {
			t := m.tool + " " + summary(m.text, 100)
			if !seen[t] && len(tools) < 15 {
				seen[t] = true
				tools = append(tools, t)
			}
		}
	}
	if first != "" {
		head.WriteString("## Permintaan awal\n\n" + clip(first, 1200) + "\n\n")
	}
	tail := "## Instruksi\n\nLanjutkan pekerjaan ini dari percakapan sebelumnya. Cek `git status` dan `git diff` dulu karena file mungkin sudah diubah.\n"
	if len(tools) > 0 {
		tail = "## Tool yang dipakai\n\n- " + strings.Join(tools, "\n- ") + "\n\n" + tail
	}
	budget := handoffMax - len([]rune(head.String())) - len([]rune(tail)) - 40
	var recent []string
	for i := len(ch.msgs) - 1; i >= 0 && budget > 0; i-- {
		m := ch.msgs[i]
		var who string
		switch m.role {
		case roleUser:
			who = "Owner"
		case roleAssistant:
			who = agentName
		default:
			continue
		}
		s := fmt.Sprintf("**%s:** %s", who, clip(m.text, 1500))
		n := len([]rune(s)) + 2
		if n > budget {
			break
		}
		budget -= n
		recent = append([]string{s}, recent...)
	}
	var b strings.Builder
	b.WriteString(head.String())
	if len(recent) > 0 {
		b.WriteString("## Percakapan terakhir\n\n" + strings.Join(recent, "\n\n") + "\n\n")
	}
	b.WriteString(tail)
	return clip(b.String(), handoffMax)
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

func (a *app) limitError(ch *chat, m *message) bool {
	if m.role != roleError || len(ch.msgs) == 0 || ch.msgs[len(ch.msgs)-1] != m || ch.busy {
		return false
	}
	_, ok := agent.LimitReset(m.text, a.now())
	return ok
}

func (a *app) handoffRow(c *ui.Context, p *palette, ch *chat) {
	targets := a.handoffTargets(ch)
	if len(targets) == 0 {
		return
	}
	ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, T("Lanjut di:")).FontSize(12.5).TextColor(p.muted)
		for _, t := range targets {
			c.Key("handoff:" + t.label)
			linkButton(c, p, t.label, func() { a.handOff(t) })
		}
	})
}
