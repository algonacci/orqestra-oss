package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Design: "quiet console". Neutral graphite (dark) or paper (light) surfaces,
// hairline borders, one brass accent, small monospace labels for metadata.
// Every color the views use comes from a palette, never a literal.
// Shared structure tokens (go-mygo-starter/specification/
// ui-baseline-requirements.md, UI-008); colors stay Orqestra's own.
const (
	radius         = 8
	dialogRadius   = 12
	dialogPad      = 20
	iconButtonSize = 28
)

type palette struct {
	base     ui.Color // window and timeline
	side     ui.Color // sidebar and title bar
	raised   ui.Color // composer, cards, user bubbles
	hover    ui.Color
	line     ui.Color // hairlines
	text     ui.Color
	muted    ui.Color
	faint    ui.Color
	accent   ui.Color
	onAccent ui.Color
	soft     ui.Color // accent wash for the selected row
	warn     ui.Color
	danger   ui.Color
	ok       ui.Color
}

var darkPalette = palette{
	base:     ui.Hex("#0e0f11"),
	side:     ui.Hex("#131417"),
	raised:   ui.Hex("#1a1c20"),
	hover:    ui.Hex("#202328"),
	line:     ui.Hex("#26292e"),
	text:     ui.Hex("#ecedef"),
	muted:    ui.Hex("#9097a1"),
	faint:    ui.Hex("#5e646d"),
	accent:   ui.Hex("#e3a44a"),
	onAccent: ui.Hex("#1a1205"),
	soft:     ui.Hex("#2a2218"),
	warn:     ui.Hex("#e5b567"),
	danger:   ui.Hex("#ef7a70"),
	ok:       ui.Hex("#6cc08b"),
}

var lightPalette = palette{
	base:     ui.Hex("#fafaf9"),
	side:     ui.Hex("#f2f2ef"),
	raised:   ui.Hex("#ffffff"),
	hover:    ui.Hex("#e9e9e5"),
	line:     ui.Hex("#e2e2dd"),
	text:     ui.Hex("#17181a"),
	muted:    ui.Hex("#5f6670"),
	faint:    ui.Hex("#9aa0a8"),
	accent:   ui.Hex("#a8681a"),
	onAccent: ui.Hex("#ffffff"),
	soft:     ui.Hex("#f3e7d4"),
	warn:     ui.Hex("#9a6a12"),
	danger:   ui.Hex("#c2412f"),
	ok:       ui.Hex("#2f8a52"),
}

// Named themes. Each is a whole
// palette in the same roles as the two defaults; dark decides the window
// chrome and the chart colors. "system", "light" and "dark" stay the first
// three choices and the only ones ⌘J cycles through.
type themeDef struct {
	id, label string
	p         *palette
	dark      bool
}

var namedThemes = []themeDef{
	{"tokyo-night", "Tokyo Night", &palette{
		base: ui.Hex("#1a1b26"), side: ui.Hex("#16161e"), raised: ui.Hex("#1f2335"), hover: ui.Hex("#292e42"), line: ui.Hex("#24283b"),
		text: ui.Hex("#c0caf5"), muted: ui.Hex("#9aa5ce"), faint: ui.Hex("#565f89"),
		accent: ui.Hex("#7aa2f7"), onAccent: ui.Hex("#16161e"), soft: ui.Hex("#232c47"),
		warn: ui.Hex("#e0af68"), danger: ui.Hex("#f7768e"), ok: ui.Hex("#9ece6a")}, true},
	{"catppuccin-mocha", "Catppuccin Mocha", &palette{
		base: ui.Hex("#1e1e2e"), side: ui.Hex("#181825"), raised: ui.Hex("#24243a"), hover: ui.Hex("#313244"), line: ui.Hex("#2c2c40"),
		text: ui.Hex("#cdd6f4"), muted: ui.Hex("#a6adc8"), faint: ui.Hex("#6c7086"),
		accent: ui.Hex("#cba6f7"), onAccent: ui.Hex("#1e1e2e"), soft: ui.Hex("#2f2840"),
		warn: ui.Hex("#f9e2af"), danger: ui.Hex("#f38ba8"), ok: ui.Hex("#a6e3a1")}, true},
	{"dracula", "Dracula", &palette{
		base: ui.Hex("#282a36"), side: ui.Hex("#21222c"), raised: ui.Hex("#2f3241"), hover: ui.Hex("#343746"), line: ui.Hex("#3a3d4e"),
		text: ui.Hex("#f8f8f2"), muted: ui.Hex("#b7b9ca"), faint: ui.Hex("#6272a4"),
		accent: ui.Hex("#bd93f9"), onAccent: ui.Hex("#21222c"), soft: ui.Hex("#3a3354"),
		warn: ui.Hex("#ffb86c"), danger: ui.Hex("#ff5555"), ok: ui.Hex("#50fa7b")}, true},
	{"nord", "Nord", &palette{
		base: ui.Hex("#2e3440"), side: ui.Hex("#2a2f3a"), raised: ui.Hex("#343b48"), hover: ui.Hex("#3b4252"), line: ui.Hex("#434c5e"),
		text: ui.Hex("#eceff4"), muted: ui.Hex("#a5b0c2"), faint: ui.Hex("#6f7c94"),
		accent: ui.Hex("#88c0d0"), onAccent: ui.Hex("#2e3440"), soft: ui.Hex("#344a55"),
		warn: ui.Hex("#ebcb8b"), danger: ui.Hex("#bf616a"), ok: ui.Hex("#a3be8c")}, true},
	{"gruvbox", "Gruvbox", &palette{
		base: ui.Hex("#282828"), side: ui.Hex("#1d2021"), raised: ui.Hex("#32302f"), hover: ui.Hex("#3c3836"), line: ui.Hex("#45403d"),
		text: ui.Hex("#ebdbb2"), muted: ui.Hex("#bdae93"), faint: ui.Hex("#7c6f64"),
		accent: ui.Hex("#fabd2f"), onAccent: ui.Hex("#282828"), soft: ui.Hex("#3d3420"),
		warn: ui.Hex("#fe8019"), danger: ui.Hex("#fb4934"), ok: ui.Hex("#b8bb26")}, true},
	{"rose-pine", "Rosé Pine", &palette{
		base: ui.Hex("#191724"), side: ui.Hex("#16141f"), raised: ui.Hex("#1f1d2e"), hover: ui.Hex("#26233a"), line: ui.Hex("#2a273f"),
		text: ui.Hex("#e0def4"), muted: ui.Hex("#908caa"), faint: ui.Hex("#6e6a86"),
		accent: ui.Hex("#ebbcba"), onAccent: ui.Hex("#191724"), soft: ui.Hex("#2d2230"),
		warn: ui.Hex("#f6c177"), danger: ui.Hex("#eb6f92"), ok: ui.Hex("#9ccfd8")}, true},
	{"catppuccin-latte", "Catppuccin Latte", &palette{
		base: ui.Hex("#eff1f5"), side: ui.Hex("#e6e9ef"), raised: ui.Hex("#f8f9fb"), hover: ui.Hex("#dce0e8"), line: ui.Hex("#ccd0da"),
		text: ui.Hex("#4c4f69"), muted: ui.Hex("#6c6f85"), faint: ui.Hex("#9ca0b0"),
		accent: ui.Hex("#8839ef"), onAccent: ui.Hex("#ffffff"), soft: ui.Hex("#e5dcf7"),
		warn: ui.Hex("#b5700f"), danger: ui.Hex("#d20f39"), ok: ui.Hex("#40a02b")}, false},
	{"solarized-light", "Solarized Light", &palette{
		base: ui.Hex("#fdf6e3"), side: ui.Hex("#eee8d5"), raised: ui.Hex("#fffbf0"), hover: ui.Hex("#e6dfca"), line: ui.Hex("#e0d9c3"),
		text: ui.Hex("#073642"), muted: ui.Hex("#586e75"), faint: ui.Hex("#93a1a1"),
		accent: ui.Hex("#268bd2"), onAccent: ui.Hex("#ffffff"), soft: ui.Hex("#e3ebe1"),
		warn: ui.Hex("#b58900"), danger: ui.Hex("#dc322f"), ok: ui.Hex("#859900")}, false},
}

// namedTheme finds a named theme by its settings id.
func namedTheme(id string) (themeDef, bool) {
	for _, t := range namedThemes {
		if t.id == id {
			return t, true
		}
	}
	return themeDef{}, false
}

// validTheme reports whether id is a theme the settings can hold.
func validTheme(id string) bool {
	if id == "system" || id == "light" || id == "dark" {
		return true
	}
	_, ok := namedTheme(id)
	return ok
}

const monoFont = "SF Mono, JetBrains Mono, Cascadia Mono, Consolas, Menlo, monospace"

// theme maps a palette onto MyGo's built-in controls (segmented, inputs,
// scroll bars, focus rings) so they match the custom views.
func theme(p *palette, dark bool) *ui.Theme {
	t := *ui.LightTheme()
	if dark {
		t = *ui.DarkTheme()
	}
	t.Background, t.Surface, t.SurfaceHover, t.Border = p.base, p.raised, p.hover, p.line
	t.Text, t.TextMuted = p.text, p.muted
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.Danger, t.Warning, t.Success = p.danger, p.warn, p.ok
	t.Focus = p.accent
	t.Radius = 8
	return &t
}

// markdownTheme styles agent replies: body text as in the rest of the app,
// code in the app's monospace on the sidebar surface, links in the accent.
func markdownTheme(p *palette, dark bool) *markdown.Theme {
	th := markdown.DefaultTheme(theme(p, dark))
	th.FontSize, th.LineHeight = 14, 1.55
	th.CodeFont = monoFont
	th.Text, th.Strong, th.Muted, th.Link = p.text, p.text, p.muted, p.accent
	th.Code, th.CodeBackground = p.text, p.hover
	th.CodeBlockBackground, th.CodeBlockBorder = p.side, p.line
	th.QuoteBar, th.QuoteText, th.Rule = p.line, p.muted, p.line
	th.TableBorder, th.TableHeader = p.line, p.side
	return th
}

func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// Line icons drawn on a 24-unit grid (Lucide-style shapes).
var (
	icSidebar     = icon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/>`)
	icPlus        = icon(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
	icChat        = icon(`<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>`)
	icSun         = icon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	icMoon        = icon(`<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>`)
	icMonitor     = icon(`<rect width="20" height="14" x="2" y="3" rx="2"/><path d="M8 21h8"/><path d="M12 17v4"/>`)
	icSend        = icon(`<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>`)
	icStop        = icon(`<rect width="12" height="12" x="6" y="6" rx="2"/>`)
	icFolder      = icon(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
	icTool        = icon(`<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/>`)
	icAlert       = icon(`<circle cx="12" cy="12" r="10"/><path d="M12 8v4"/><path d="M12 16h.01"/>`)
	icChevron     = icon(`<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>`)
	icCheck       = icon(`<path d="M20 6 9 17l-5-5"/>`)
	icRefresh     = icon(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`)
	icDown        = icon(`<path d="m6 9 6 6 6-6"/>`)
	icRight       = icon(`<path d="m9 18 6-6-6-6"/>`)
	icCommand     = icon(`<path d="M15 6v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3"/>`)
	icGauge       = icon(`<path d="m12 14 4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/>`)
	icInbox       = icon(`<polyline points="22 12 16 12 14 15 10 15 8 12 2 12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/>`)
	icCheckCircle = icon(`<path d="M21.8 10A10 10 0 1 1 17 3.34"/><path d="m9 11 3 3L22 4"/>`)
	icLayers      = icon(`<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65"/><path d="m22 12.65-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>`)
	icList        = icon(`<path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/>`)
	icCalendar    = icon(`<rect width="18" height="18" x="3" y="4" rx="2"/><path d="M16 2v4"/><path d="M8 2v4"/><path d="M3 10h18"/>`)
	icBot         = icon(`<path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/>`)
	icActivity    = icon(`<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>`)
	icChart       = icon(`<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M18 17V9"/><path d="M13 17V5"/><path d="M8 17v-3"/>`)
	icWorkflow    = icon(`<rect width="8" height="8" x="3" y="3" rx="2"/><path d="M7 11v4a2 2 0 0 0 2 2h4"/><rect width="8" height="8" x="13" y="13" rx="2"/>`)
	icBook        = icon(`<path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H20v20H6.5a2.5 2.5 0 0 1 0-5H20"/>`)
	icBuilding    = icon(`<rect width="16" height="20" x="4" y="2" rx="2"/><path d="M9 22v-4h6v4"/><path d="M8 6h.01"/><path d="M16 6h.01"/><path d="M12 6h.01"/><path d="M12 10h.01"/><path d="M12 14h.01"/><path d="M16 10h.01"/><path d="M16 14h.01"/><path d="M8 10h.01"/><path d="M8 14h.01"/>`)
	icGrid        = icon(`<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>`)
	icSettings    = icon(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`)
	icTrending    = icon(`<polyline points="22 7 13.5 15.5 8.5 10.5 2 17"/><polyline points="16 7 22 7 22 13"/>`)
	icMegaphone   = icon(`<path d="m3 11 18-5v12L3 14v-3z"/><path d="M11.6 16.8a3 3 0 1 1-5.8-1.6"/>`)
	icCode        = icon(`<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>`)
	icFlask       = icon(`<path d="M10 2v7.53a2 2 0 0 1-.21.9L4.72 20.55a1 1 0 0 0 .9 1.45h12.76a1 1 0 0 0 .9-1.45l-5.07-10.12a2 2 0 0 1-.21-.9V2"/><path d="M8.5 2h7"/><path d="M7 16h10"/>`)
	icWallet      = icon(`<path d="M19 7V4a1 1 0 0 0-1-1H5a2 2 0 0 0 0 4h15a1 1 0 0 1 1 1v4h-3a2 2 0 0 0 0 4h3a1 1 0 0 0 1-1v-2a1 1 0 0 0-1-1"/><path d="M3 5v14a2 2 0 0 0 2 2h15a1 1 0 0 0 1-1v-4"/>`)
	icUsers       = icon(`<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>`)
	icBriefcase   = icon(`<path d="M16 20V4a2 2 0 0 0-2-2h-4a2 2 0 0 0-2 2v16"/><rect width="20" height="14" x="2" y="6" rx="2"/>`)
	icHeart       = icon(`<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>`)
	icZap         = icon(`<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>`)
	icFile        = icon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`)
	icClip        = icon(`<path d="m16 6-8.414 8.586a2 2 0 0 0 2.829 2.829l8.414-8.586a4 4 0 1 0-5.657-5.657l-8.379 8.551a6 6 0 1 0 8.485 8.485l8.379-8.551"/>`)
	icImage       = icon(`<rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.09-3.09a2 2 0 0 0-2.82 0L6 21"/>`)
	icUp          = icon(`<path d="m18 15-6-6-6 6"/>`)
	icBack        = icon(`<path d="m15 18-6-6 6-6"/>`)
	icPanel       = icon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>`)
	icSearch      = icon(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`)
	icSparkles    = icon(`<path d="M9.94 14.06 4 20"/><path d="M12 3l1.9 5.8L20 10.7l-5.8 1.9L12 18.5l-1.9-5.9L4 10.7l6.1-1.9Z"/>`)
	icX           = icon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
)
