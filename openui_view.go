package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/algonacci/orqestra-oss/openui"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const openuiLang = "openui"

const (
	ouiBudget   = 400
	ouiMaxBytes = 64 << 10
)

type ouiState struct {
	done   map[string]bool    // block key + part: already sent
	fields map[string]*string // block key + field: form input
	picked map[string]bool    // block key + checklist option: ticked
}

func (a *app) openuiBlock(c *ui.Context, b *markdown.CodeBlockView) {
	p := a.pal()
	code := b.Code()
	if len(code) > ouiMaxBytes {
		ui.Text(c, T("Blok UI terlalu besar")).FontSize(12).TextColor(p.warn)
		return
	}
	d := openui.Parse(code, !b.Open)
	root, ok := d.Root(ouiBudget)
	if !ok {
		if b.Open {
			ui.Text(c, T("menyusun UI…")).Font(monoFont).FontSize(11.5).TextColor(p.faint).Padding(6, 0)
			return
		}
		ui.Column(c).FillWidth().Gap(6).Padding(10, 12).Radius(10).Border(1, p.warn).Children(func() {
			ui.Text(c, T("UI tidak bisa ditampilkan")).FontSize(12).TextColor(p.warn)
			ui.Text(c, strings.TrimSpace(code)).Font(monoFont).FontSize(11).TextColor(p.muted).Wrap().Selectable()
		})
		return
	}
	sum := sha256.Sum256([]byte(code))
	o := ouiRender{a: a, p: p, key: a.cur().uid + ":" + hex.EncodeToString(sum[:8]), uid: a.cur().uid, live: !b.Open}
	ui.Column(c).FillWidth().Gap(10).Padding(4, 0).Children(func() {
		o.node(c, root, "r")
		if !b.Open {
			for _, ln := range d.Bad {
				ui.Text(c, ln).Font(monoFont).FontSize(11).TextColor(p.muted).Wrap().Selectable()
			}
		}
	})
}

func (a *app) ouiSend(uid, id, text string) {
	if a.closed || a.quitting || a.cur().uid != uid || a.oui.done[id] || strings.TrimSpace(text) == "" {
		return
	}
	ch := a.cur()
	if ch.moving || (!ch.busy && !isDir(expandHome(ch.dir))) {
		return
	}
	if a.oui.done == nil {
		a.oui.done = map[string]bool{}
	}
	a.oui.done[id] = true
	draft, attachments, attachmentError := ch.input, ch.attach, ch.attachErr
	ch.input, ch.attach = text, nil
	a.send()
	ch.input, ch.attach, ch.attachErr = draft, attachments, attachmentError
	a.persist()
}

type ouiRender struct {
	a    *app
	p    *palette
	key  string
	uid  string
	live bool
}

func (o ouiRender) node(c *ui.Context, v openui.Value, path string) {
	p := o.p
	switch v.Kind {
	case openui.Pending:
		ui.Text(c, "…").Font(monoFont).FontSize(11.5).TextColor(p.faint)
	case openui.Err:
		ui.Text(c, v.Str).Font(monoFont).FontSize(11.5).TextColor(p.warn).Wrap()
	case openui.Str:
		ui.Text(c, v.Str).FontSize(13).TextColor(p.text).Wrap().Selectable()
	case openui.Num:
		ui.Text(c, formatValue(v.Num, "float")).FontSize(13).TextColor(p.text)
	case openui.List:
		o.children(c, v, path)
	case openui.Call:
		o.call(c, v, path)
	}
}

func (o ouiRender) children(c *ui.Context, v openui.Value, path string) {
	for i, ch := range v.Args {
		c.Key(fmt.Sprintf("%s.%d", path, i))
		o.node(c, ch, fmt.Sprintf("%s.%d", path, i))
	}
}

func (o ouiRender) call(c *ui.Context, v openui.Value, path string) {
	a, p := o.a, o.p
	args := v.Args
	switch v.Str {
	case "Stack", "Column", "Card":
		ui.Column(c).FillWidth().Gap(10).Children(func() { o.children(c, ouiList(args, 0), path) })
	case "Row":
		ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() { o.children(c, ouiList(args, 0), path) })
	case "Heading", "Title":
		ui.Text(c, ouiStr(args, 0)).FontSize(15).FontWeight(650).TextColor(p.text).Wrap()
	case "Text", "Markdown":
		markdown.View(c, ouiStr(args, 0), a.markdown()).FillWidth()
	case "Stats":
		var items []panelItem
		for _, s := range ouiList(args, 0).Args {
			if s.Kind == openui.Call {
				items = append(items, panelItem{Label: ouiStr(s.Args, 0), Value: ouiStr(s.Args, 1), Tone: ouiStr(s.Args, 2), Hint: ouiStr(s.Args, 3)})
			}
		}
		a.panel(c, p, panel{Type: "stats", Items: items}, 680)
	case "Stat":
		a.panel(c, p, panel{Type: "stats", Items: []panelItem{{Label: ouiStr(args, 0), Value: ouiStr(args, 1), Tone: ouiStr(args, 2), Hint: ouiStr(args, 3)}}}, 680)
	case "Table":
		pn := panel{Type: "table", Title: ouiStr(args, 2)}
		for _, col := range ouiList(args, 0).Args {
			pn.Columns = append(pn.Columns, ouiText(col))
		}
		for _, row := range ouiList(args, 1).Args {
			var cells []any
			for _, cell := range row.Args {
				cells = append(cells, ouiText(cell))
			}
			pn.Rows = append(pn.Rows, cells)
		}
		a.panel(c, p, pn, 680)
	case "Bar", "Line":
		pn := panel{Type: strings.ToLower(v.Str), Title: ouiStr(args, 0), Format: ouiStr(args, 3)}
		for _, x := range ouiList(args, 1).Args {
			pn.X = append(pn.X, ouiText(x))
		}
		for _, s := range ouiList(args, 2).Args {
			ps := panelSeries{Name: ouiStr(s.Args, 0)}
			for _, n := range ouiList(s.Args, 1).Args {
				if n.Kind == openui.Num {
					f := n.Num
					ps.Values = append(ps.Values, &f)
				} else {
					ps.Values = append(ps.Values, nil)
				}
			}
			pn.Series = append(pn.Series, ps)
		}
		if len(pn.X) == 0 {
			o.raw(c, v)
			return
		}
		a.panel(c, p, pn, 680)
	case "Status":
		pn := panel{Type: "status", Title: ouiStr(args, 0)}
		for _, it := range ouiList(args, 1).Args {
			pn.Items = append(pn.Items, panelItem{Label: ouiStr(it.Args, 0), State: ouiStr(it.Args, 1), Detail: ouiStr(it.Args, 2)})
		}
		a.panel(c, p, pn, 680)
	case "Choices":
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if q := ouiStr(args, 0); q != "" {
				ui.Text(c, q).FontSize(13).TextColor(p.text).Wrap()
			}
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				for i, opt := range ouiList(args, 1).Args {
					label := ouiText(opt)
					c.Key(fmt.Sprintf("%s.c%d", path, i))
					o.button(c, path+":"+label, label, label)
				}
			})
		})
	case "Button":
		label, msg := ouiStr(args, 0), ouiStr(args, 1)
		if msg == "" {
			msg = label
		}
		o.button(c, path+":"+label, label, msg)
	case "Form":
		o.form(c, args, path)
	case "Progress":
		o.progress(c, args)
	case "Tags":
		ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
			for i, t := range ouiList(args, 0).Args {
				c.Key(fmt.Sprintf("%s.t%d", path, i))
				pill(c, p, ouiText(t), toneColor(p, ouiStr(args, 1), p.accent))
			}
		})
	case "KeyValue":
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for i, kv := range ouiList(args, 0).Args {
				c.Key(fmt.Sprintf("%s.k%d", path, i))
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Text(c, ouiStr(kv.Args, 0)).FontSize(12.5).TextColor(p.muted).Width(160).Wrap()
					ui.Text(c, ouiStr(kv.Args, 1)).FontSize(12.5).TextColor(p.text).Grow(1).MinWidth(0).Wrap().Selectable()
				})
			}
		})
	case "Steps":
		o.steps(c, args, path)
	case "Callout":
		tone := toneColor(p, ouiStr(args, 0), p.accent)
		ui.Row(c).FillWidth().Gap(10).Padding(10, 12).Radius(10).Border(1, tone).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { markdown.View(c, ouiStr(args, 1), a.markdown()).FillWidth() })
		})
	case "Checklist":
		o.checklist(c, args, path)
	case "Divider":
		ui.Divider(c)
	case "Code":
		markdown.View(c, "```"+ouiStr(args, 1)+"\n"+ouiStr(args, 0)+"\n```", a.markdown()).FillWidth()
	default:
		o.raw(c, v)
	}
}

func (o ouiRender) raw(c *ui.Context, v openui.Value) {
	text := v.Line
	if text == "" {
		text = v.Str + "(…)"
	}
	ui.Text(c, text).Font(monoFont).FontSize(11).TextColor(o.p.muted).Wrap().Selectable()
}

func (o ouiRender) button(c *ui.Context, part, label, msg string) {
	a, p := o.a, o.p
	id := o.key + "/" + part
	done := a.oui.done[id]
	b := ui.ButtonBase(c).Height(30).Padding(0, 12).Radius(8).Border(1, p.line).Label(label).Disabled(!o.live)
	b.OnClick(func() { a.ouiSend(o.uid, id, msg) })
	switch {
	case done:
		b.Background(p.soft).Border(1, p.accent)
	case b.Hovered() && o.live:
		b.Background(p.hover)
	}
	b.Children(func() {
		tone := p.text
		if !o.live {
			tone = p.faint
		}
		text := label
		if done {
			text = "✓ " + label
		}
		ui.Text(c, text).FontSize(12.5).TextColor(tone)
	})
}

func (o ouiRender) form(c *ui.Context, args []openui.Value, path string) {
	a, p := o.a, o.p
	if a.oui.fields == nil {
		a.oui.fields = map[string]*string{}
	}
	type field struct {
		name string
		val  *string
	}
	var fields []field
	card(c, p, strings.ToUpper(ouiStr(args, 0)), func() {
		for i, in := range ouiList(args, 1).Args {
			name := ouiStr(in.Args, 0)
			if in.Kind != openui.Call || name == "" {
				continue
			}
			k := o.key + "/" + path + "/" + name
			if a.oui.fields[k] == nil {
				a.oui.fields[k] = new(string)
			}
			fields = append(fields, field{name, a.oui.fields[k]})
			c.Key(fmt.Sprintf("%s.f%d", path, i))
			ui.TextInputBase(c, a.oui.fields[k]).Label(name).Placeholder(ouiStr(in.Args, 1)).FillWidth().Height(32).
				FontSize(13).TextColor(p.text).Padding(0, 10).Radius(8).Border(1, p.line).Disabled(!o.live)
		}
		submit := ouiStr(args, 2)
		if submit == "" {
			submit = T("Kirim")
		}
		var lines []string
		for _, f := range fields {
			lines = append(lines, f.name+": "+strings.TrimSpace(*f.val))
		}
		o.button(c, path+":submit", submit, strings.Join(lines, "\n"))
	}).FillWidth()
}

func (o ouiRender) progress(c *ui.Context, args []openui.Value) {
	p := o.p
	value, max := ouiNum(args, 1), ouiNum(args, 2)
	if max <= 0 {
		max = 100
	}
	share := float32(min(1, value/max))
	if value <= 0 {
		share = 0
	}
	tone := toneColor(p, ouiStr(args, 3), p.accent)
	ui.Column(c).FillWidth().Gap(4).Label(fmt.Sprintf("%s %s/%s", ouiStr(args, 0), trimZero(fmt.Sprintf("%.2f", value)), trimZero(fmt.Sprintf("%.2f", max)))).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			ui.Text(c, ouiStr(args, 0)).FontSize(12.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, trimZero(fmt.Sprintf("%.2f", value))+" / "+trimZero(fmt.Sprintf("%.2f", max))).Font(monoFont).FontSize(11).TextColor(p.muted)
		})
		ui.Row(c).FillWidth().Height(6).Radius(3).Background(p.hover).Children(func() {
			if share > 0 {
				ui.Column(c).Grow(share).FillHeight().Radius(3).Background(tone)
				if share < 1 {
					ui.Column(c).Grow(1 - share)
				}
			}
		})
	})
}

func (o ouiRender) steps(c *ui.Context, args []openui.Value, path string) {
	p := o.p
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		for i, st := range ouiList(args, 0).Args {
			c.Key(fmt.Sprintf("%s.s%d", path, i))
			state := ouiStr(st.Args, 1)
			mark, tone := "○", p.faint
			switch state {
			case "done", "ok":
				mark, tone = "✓", p.ok
			case "active", "running", "warn":
				mark, tone = "●", p.accent
			case "failed", "danger":
				mark, tone = "✗", p.danger
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, mark).Font(monoFont).FontSize(12.5).TextColor(tone).Width(14)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, ouiStr(st.Args, 0)).FontSize(12.5).TextColor(p.text).Wrap()
					if d := ouiStr(st.Args, 2); d != "" {
						ui.Text(c, d).FontSize(11.5).TextColor(p.muted).Wrap()
					}
				})
			})
		}
	})
}

func (o ouiRender) checklist(c *ui.Context, args []openui.Value, path string) {
	a, p := o.a, o.p
	if a.oui.picked == nil {
		a.oui.picked = map[string]bool{}
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if q := ouiStr(args, 0); q != "" {
			ui.Text(c, q).FontSize(13).TextColor(p.text).Wrap()
		}
		var chosen []string
		for i, opt := range ouiList(args, 1).Args {
			label := ouiText(opt)
			k := o.key + "/" + path + "/" + label
			c.Key(fmt.Sprintf("%s.o%d", path, i))
			on := a.oui.picked[k]
			if on {
				chosen = append(chosen, "- "+label)
			}
			b := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 6).Radius(6).Justify(ui.Start).Label(label).Disabled(!o.live)
			b.OnClick(func() { a.oui.picked[k] = !a.oui.picked[k] })
			if b.Hovered() && o.live {
				b.Background(p.hover)
			}
			b.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					box := ui.Column(c).Size(14, 14).Radius(4).Border(1, p.line).Center()
					if on {
						box.Background(p.accent).Children(func() { ui.Icon(c, icCheck).FontSize(10).TextColor(p.onAccent) })
					}
					ui.Text(c, label).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				})
			})
		}
		submit := ouiStr(args, 2)
		if submit == "" {
			submit = T("Kirim")
		}
		if len(chosen) > 0 {
			o.button(c, path+":submit", submit, strings.Join(chosen, "\n"))
		}
	})
}

func ouiNum(args []openui.Value, i int) float64 {
	if i < len(args) && args[i].Kind == openui.Num {
		return args[i].Num
	}
	return 0
}

func ouiList(args []openui.Value, i int) openui.Value {
	if i < len(args) && args[i].Kind == openui.List {
		return args[i]
	}
	return openui.Value{Kind: openui.List}
}

func ouiStr(args []openui.Value, i int) string {
	if i < len(args) {
		return ouiText(args[i])
	}
	return ""
}

func ouiText(v openui.Value) string {
	switch v.Kind {
	case openui.Str:
		return v.Str
	case openui.Num:
		return trimZero(fmt.Sprintf("%.4f", v.Num))
	case openui.Bool:
		if v.B {
			return "true"
		}
		return "false"
	}
	return ""
}
