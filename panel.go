package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/egoist/mygo/ui/markdown"
)

// Panels are what agents and boards show besides Markdown: stat tiles,
// bar and line charts, tables, status lists and text. Agents write them as
// fenced orq-panel blocks (the harness tells them how, harness.go); boards
// get the same JSON from a command (board.go). Everything here only draws
// what the JSON says: numbers are formatted, never computed.

const panelLang = "orq-panel"

type panelDoc struct {
	Title       string  `json:"title"`
	Subtitle    string  `json:"subtitle"`
	GeneratedAt string  `json:"generated_at"`
	Panels      []panel `json:"panels"`
}

type panel struct {
	Type    string        `json:"type"` // stats, bar, line, table, status, text
	Title   string        `json:"title"`
	Width   string        `json:"width"` // "full" or "half"; empty picks by type
	Items   []panelItem   `json:"items"`
	X       []string      `json:"x"`
	Series  []panelSeries `json:"series"`
	Stacked bool          `json:"stacked"`
	Format  string        `json:"format"` // int, float, idr, usd
	Columns []string      `json:"columns"`
	Align   []string      `json:"align"`
	Rows    [][]any       `json:"rows"`
	Empty   string        `json:"empty"`
	Body    string        `json:"body"`
}

type panelItem struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Hint   string `json:"hint"`
	Tone   string `json:"tone"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type panelSeries struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"` // null is a missing value
}

// parsePanels reads a document ({"panels": [...]}), one panel, or a list
// of panels.
func parsePanels(src string) (panelDoc, error) {
	src = strings.TrimSpace(src)
	var doc panelDoc
	switch {
	case src == "":
		return doc, errors.New(T("panel kosong"))
	case strings.HasPrefix(src, "["):
		if err := json.Unmarshal([]byte(src), &doc.Panels); err != nil {
			return doc, err
		}
	default:
		var probe struct {
			Type   string          `json:"type"`
			Panels json.RawMessage `json:"panels"`
		}
		if err := json.Unmarshal([]byte(src), &probe); err != nil {
			return doc, err
		}
		if probe.Panels == nil && probe.Type != "" {
			var p panel
			if err := json.Unmarshal([]byte(src), &p); err != nil {
				return doc, err
			}
			doc.Panels = []panel{p}
		} else if err := json.Unmarshal([]byte(src), &doc); err != nil {
			return doc, err
		}
	}
	if len(doc.Panels) == 0 {
		return doc, errors.New(T("tidak ada panel"))
	}
	for i, p := range doc.Panels {
		switch p.Type {
		case "stats", "bar", "line", "table", "status", "text":
		default:
			return doc, errors.New(Tf("panel %d: type %q tidak dikenal", i+1, p.Type))
		}
		if (p.Type == "bar" || p.Type == "line") && len(p.X) == 0 {
			return doc, errors.New(Tf("panel %d (%s): x kosong", i+1, p.Type))
		}
	}
	return doc, nil
}

// panelBlock renders an orq-panel code block inside an agent's reply.
func (a *app) panelBlock(c *ui.Context, b *markdown.CodeBlockView) {
	p := a.pal()
	if b.Open {
		ui.Text(c, T("menyusun panel…")).Font(monoFont).FontSize(11.5).TextColor(p.faint).Padding(6, 0)
		return
	}
	doc, err := parsePanels(b.Code())
	if err != nil {
		ui.Column(c).FillWidth().Gap(6).Padding(10, 12).Radius(10).Border(1, p.warn).Children(func() {
			ui.Text(c, T("Panel tidak bisa ditampilkan: ")+err.Error()).FontSize(12).TextColor(p.warn).Wrap()
			ui.Text(c, strings.TrimSpace(b.Code())).Font(monoFont).FontSize(11).TextColor(p.muted).Wrap().Selectable()
		})
		return
	}
	ui.Column(c).FillWidth().Gap(10).Padding(4, 0).Children(func() {
		if doc.Title != "" {
			ui.Text(c, doc.Title).FontSize(14).FontWeight(650).TextColor(p.text)
		}
		a.panels(c, p, doc.Panels, 680)
	})
}

// panels lays out panels for a width: stats and tables across the whole
// width, charts and status lists two per row when there is room.
func (a *app) panels(c *ui.Context, p *palette, ps []panel, width float32) {
	two := width >= 900
	half := func(pn panel) bool {
		switch pn.Width {
		case "full":
			return false
		case "half":
			return true
		}
		return pn.Type == "bar" || pn.Type == "line" || pn.Type == "status"
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		for i := 0; i < len(ps); i++ {
			c.Key(fmt.Sprintf("panel:%d", i))
			if two && half(ps[i]) && i+1 < len(ps) && half(ps[i+1]) {
				l, r := ps[i], ps[i+1]
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { a.panel(c, p, l, width/2) })
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { a.panel(c, p, r, width/2) })
				})
				i++
				continue
			}
			a.panel(c, p, ps[i], width)
		}
	})
}

func (a *app) panel(c *ui.Context, p *palette, pn panel, width float32) {
	if pn.Type == "stats" {
		statTiles(c, p, pn.Items, width)
		return
	}
	card(c, p, strings.ToUpper(pn.Title), func() {
		switch pn.Type {
		case "bar":
			barChart(c, p, pn, a.dark())
		case "line":
			lineChart(c, p, pn, a.dark())
		case "table":
			panelTable(c, p, pn)
		case "status":
			for i, it := range pn.Items {
				c.Key(fmt.Sprintf("st:%d", i))
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Size(8, 8).Radius(4).Background(toneColor(p, it.State, p.faint))
					ui.Text(c, it.Label).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine()
					ui.Text(c, it.Detail).FontSize(12).TextColor(p.muted).Wrap().Grow(1).MinWidth(0)
				})
			}
		case "text":
			markdown.View(c, pn.Body, a.markdown()).FillWidth()
		}
	}).FillWidth().FillHeight()
}

func statTiles(c *ui.Context, p *palette, items []panelItem, width float32) {
	// As many per row as fit, then evened out: six tiles in a row of four
	// are 3 + 3, not 4 + 2.
	cols := max(1, min(int(width/190), len(items), 6))
	rows := (len(items) + cols - 1) / cols
	cols = max(1, (len(items)+rows-1)/rows)
	tracks := make([]ui.Track, cols)
	for i := range tracks {
		tracks[i] = ui.Fr(1)
	}
	ui.Grid(c).FillWidth().ColumnTracks(tracks...).GapX(12).GapY(12).Children(func() {
		for i, it := range items {
			c.Key(fmt.Sprintf("tile:%d", i))
			ui.Column(c).MinWidth(0).Padding(12, 14).Gap(4).Radius(12).Background(p.raised).Border(1, p.line).Children(func() {
				ui.Text(c, strings.ToUpper(it.Label)).Font(monoFont).FontSize(10).FontWeight(600).TextColor(p.faint).SingleLine()
				ui.Text(c, it.Value).FontSize(20).FontWeight(650).TextColor(toneColor(p, it.Tone, p.text)).SingleLine()
				if it.Hint != "" {
					ui.Text(c, it.Hint).FontSize(11.5).TextColor(p.muted).Wrap()
				}
			})
		}
	})
}

func toneColor(p *palette, tone string, fallback ui.Color) ui.Color {
	switch tone {
	case "ok":
		return p.ok
	case "warn":
		return p.warn
	case "danger":
		return p.danger
	case "idle":
		return p.faint
	}
	return fallback
}

// seriesColor is the i-th series' color: the accent first, then hues that
// stay apart from it and from each other in both themes.
func seriesColor(p *palette, i int, dark bool) ui.Color {
	set := []string{"#5b8fd8", "#4fa58a", "#b07fd0", "#d0705f"}
	if dark {
		set = []string{"#7aa7e8", "#6cc0a2", "#c49be0", "#e58a78"}
	}
	if i == 0 {
		return p.accent
	}
	return ui.Hex(set[(i-1)%len(set)])
}

func val(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// formatValue writes v as format says, Indonesian style (1.234,5).
func formatValue(v float64, format string) string {
	switch format {
	case "idr":
		return "Rp" + groupDigits(math.Round(v), 0)
	case "usd":
		return "$" + groupDigits(v, 2)
	case "float":
		return groupDigits(v, 1)
	}
	return groupDigits(math.Round(v), 0)
}

// formatTick is the short form of v for an axis.
func formatTick(v float64, format string) string {
	if format == "idr" {
		switch a := math.Abs(v); {
		case a >= 1e6:
			return "Rp" + trimZero(strconv.FormatFloat(v/1e6, 'f', 1, 64)) + "jt"
		case a >= 1e3:
			return "Rp" + trimZero(strconv.FormatFloat(v/1e3, 'f', 0, 64)) + "rb"
		}
	}
	if format == "usd" {
		return "$" + groupDigits(v, 0)
	}
	if v == math.Trunc(v) {
		return groupDigits(v, 0)
	}
	return groupDigits(v, 1)
}

func trimZero(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return strings.Replace(s, ".", ",", 1)
}

func groupDigits(v float64, decimals int) string {
	s := strconv.FormatFloat(math.Abs(v), 'f', decimals, 64)
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	if v < 0 && strings.Trim(s, "0.") != "" {
		b.WriteByte('-')
	}
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	if frac != "" {
		b.WriteString("," + frac)
	}
	return b.String()
}

// sparseTicks keeps about n of a band's labels, so long axes stay legible.
func sparseTicks(ticks []chart.Tick, n int) []chart.Tick {
	if len(ticks) <= n {
		return ticks
	}
	step := (len(ticks) + n - 1) / n
	var out []chart.Tick
	last := 0
	for i, t := range ticks {
		if i%step == 0 {
			out, last = append(out, t), i
		}
	}
	// The last label too, unless it would sit on the one before it.
	if end := len(ticks) - 1; end-last > step/2 {
		out = append(out, ticks[end])
	}
	return out
}

func axisLabel(c *ui.Context, p *palette) func(chart.Side, chart.Tick) {
	return func(_ chart.Side, t chart.Tick) {
		ui.Text(c, t.Label).NoWrap().Font(monoFont).FontSize(10).TextColor(p.faint)
	}
}

func legend(c *ui.Context, p *palette, ss []panelSeries, dark bool) {
	if len(ss) < 2 {
		return
	}
	ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
		for i, s := range ss {
			c.Key(fmt.Sprintf("lg:%d", i))
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Size(9, 9).Radius(2).Background(seriesColor(p, i, dark))
				ui.Text(c, s.Name).FontSize(11.5).TextColor(p.muted)
			})
		}
	})
}

func yScale(lo, hi float64, format string) (chart.Linear, []chart.Tick) {
	if hi <= lo {
		hi = lo + 1
	}
	y := chart.NewLinear(math.Min(lo, 0), hi).Nice(4)
	ticks := y.Ticks(4)
	for i := range ticks {
		ticks[i].Label = formatTick(ticks[i].Value, format)
	}
	return y, ticks
}

func barChart(c *ui.Context, p *palette, pn panel, dark bool) {
	n := len(pn.X)
	hi := 0.0
	for i := range n {
		sum := 0.0
		for _, s := range pn.Series {
			if i < len(s.Values) {
				if pn.Stacked {
					sum += val(s.Values[i])
				} else {
					hi = math.Max(hi, val(s.Values[i]))
				}
			}
		}
		hi = math.Max(hi, sum)
	}
	x := chart.NewBand(pn.X...).Padding(0.25, 0.1)
	y, ticks := yScale(0, hi, pn.Format)
	legend(c, p, pn.Series, dark)
	chart.Plot(c, chart.Axes{Left: ticks, Bottom: sparseTicks(x.Ticks(), 8), Label: axisLabel(c, p)}, func(area ui.Element) {
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			for _, t := range ticks {
				pt.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, p.line)
			}
		})
		k := len(pn.Series)
		for i := range n {
			base := 0.0
			band := x.Band(i)
			for j, s := range pn.Series {
				if i >= len(s.Values) || s.Values[i] == nil {
					continue
				}
				v := *s.Values[i]
				span := band
				lo, top := 0.0, v
				if pn.Stacked {
					lo, top = base, base+v
					base = top
				} else if k > 1 {
					w := (band.Hi - band.Lo) / float32(k)
					span = chart.Span{Lo: band.Lo + w*float32(j), Hi: band.Lo + w*float32(j+1)}
				}
				if v == 0 {
					continue
				}
				c.Key(fmt.Sprintf("bar:%d:%d", i, j))
				chart.Rect(c, span, y.Span(lo, top)).Background(seriesColor(p, j, dark)).Radius(2).
					Tooltip(fmt.Sprintf("%s · %s: %s", pn.X[i], s.Name, formatValue(v, pn.Format)))
			}
		}
	}).Label(pn.Title).Height(190).Gap(6).FillWidth()
}

func lineChart(c *ui.Context, p *palette, pn panel, dark bool) {
	n := len(pn.X)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range pn.Series {
		for _, v := range s.Values {
			if v != nil {
				lo, hi = math.Min(lo, *v), math.Max(hi, *v)
			}
		}
	}
	if math.IsInf(lo, 1) {
		lo, hi = 0, 1
	}
	x := chart.NewBand(pn.X...)
	y, ticks := yScale(math.Min(lo, 0), hi, pn.Format)
	xs := make([]float32, n)
	for i := range xs {
		xs[i] = x.At(i)
	}
	ys := make([][]float32, len(pn.Series))
	for j, s := range pn.Series {
		ys[j] = make([]float32, n)
		for i := range n {
			if i < len(s.Values) && s.Values[i] != nil {
				ys[j][i] = y.At(*s.Values[i])
			} else {
				ys[j][i] = float32(math.NaN())
			}
		}
	}
	legend(c, p, pn.Series, dark)
	chart.Plot(c, chart.Axes{Left: ticks, Bottom: sparseTicks(x.Ticks(), 8), Label: axisLabel(c, p)}, func(area ui.Element) {
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			for _, t := range ticks {
				pt.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, p.line)
			}
			for j := range pn.Series {
				col := seriesColor(p, j, dark)
				if len(pn.Series) == 1 {
					pt.FillPath(chart.Area(r, xs, nil, ys[j], chart.CurveMonotone), col.Alpha(0.12))
				}
				pt.StrokePath(chart.Line(r, xs, ys[j], chart.CurveMonotone), 2, col)
			}
		})
		// Points to hover for the exact value; only when they are not a crowd.
		if n <= 62 {
			for j, s := range pn.Series {
				for i := range n {
					if i >= len(s.Values) || s.Values[i] == nil {
						continue
					}
					c.Key(fmt.Sprintf("pt:%d:%d", j, i))
					chart.Point(c, xs[i], ys[j][i], 8, 8).Radius(4).Background(seriesColor(p, j, dark).Alpha(0.001)).
						Tooltip(fmt.Sprintf("%s · %s: %s", pn.X[i], s.Name, formatValue(*s.Values[i], pn.Format)))
				}
			}
		}
	}).Label(pn.Title).Height(190).Gap(6).FillWidth()
}

func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return "–"
	case string:
		return x
	case float64:
		if x == math.Trunc(x) {
			return groupDigits(x, 0)
		}
		return groupDigits(x, 2)
	case bool:
		if x {
			return T("ya")
		}
		return T("tidak")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func panelTable(c *ui.Context, p *palette, pn panel) {
	if len(pn.Rows) == 0 {
		msg := pn.Empty
		if msg == "" {
			msg = T("Tidak ada baris")
		}
		ui.Text(c, msg).FontSize(12).TextColor(p.faint)
		return
	}
	cols := len(pn.Columns)
	for _, r := range pn.Rows {
		cols = max(cols, len(r))
	}
	tracks := make([]ui.Track, cols)
	for i := range tracks {
		tracks[i] = ui.FitContent()
	}
	tracks[0] = ui.Fr(1)
	right := func(i int) bool { return i < len(pn.Align) && pn.Align[i] == "right" }
	cell := func(i int, t string, head bool) {
		e := ui.Text(c, t).SingleLine().FontSize(12).Padding(5, 8)
		if head {
			e.Font(monoFont).FontSize(10).FontWeight(600).TextColor(p.faint)
		} else {
			e.TextColor(p.text).Selectable()
			if i > 0 {
				e.Font(monoFont).FontSize(11.5)
			}
		}
		if right(i) {
			e.TextAlign(ui.End).JustifySelf(ui.End)
		}
		if i == 0 {
			e.MinWidth(0)
		}
	}
	ui.Grid(c).FillWidth().ColumnTracks(tracks...).Children(func() {
		for i := range cols {
			h := ""
			if i < len(pn.Columns) {
				h = strings.ToUpper(pn.Columns[i])
			}
			c.Key(fmt.Sprintf("th:%d", i))
			cell(i, h, true)
		}
		for r, row := range pn.Rows {
			for i := range cols {
				t := ""
				if i < len(row) {
					t = cellText(row[i])
				}
				c.Key(fmt.Sprintf("td:%d:%d", r, i))
				cell(i, t, false)
			}
		}
	})
}
