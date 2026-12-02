package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TB-001
func TestTrafficLightsCenteredInHeader(t *testing.T) {
	if got := 2*trafficLights.Y + closeButtonHeight; got != headerHeight {
		t.Fatalf("traffic lights take a %v px title bar, header is %d", got, headerHeight)
	}
}

// TB-002, TB-003, UI-014
func TestHeaderClearsWindowControls(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	const w, h = 1280, 800
	tt := ui.NewTester(a.view, w, h)
	for _, tc := range []struct {
		name string
		bar  ui.TitleBar
	}{
		{"full screen", ui.TitleBar{}},
		{"macOS", ui.TitleBar{Height: headerHeight, Left: 74, Bottom: 34}},
		{"Windows", ui.TitleBar{Height: headerHeight, Right: 138, Bottom: headerHeight}},
		{"Linux, buttons left", ui.TitleBar{Height: headerHeight, Left: 90, Bottom: headerHeight}},
	} {
		tt.SetTitleBar(tc.bar)
		tt.Frame()
		first, ok1 := tt.Find(T("Navigasi"))
		last, ok2 := tt.Find(T("Panel konteks"))
		if !ok1 || !ok2 {
			t.Fatalf("%s: header not found", tc.name)
		}
		left, right := float32(headerPad), float32(w-headerPad)
		if tc.bar.Left > 0 {
			left = tc.bar.Left + headerGap
		}
		if tc.bar.Right > 0 {
			right = w - tc.bar.Right - headerGap
		}
		if first.X < left || last.X+last.W > right {
			t.Errorf("%s: header content %v..%v outside %v..%v", tc.name, first.X, last.X+last.W, left, right)
		}
		if mid := first.Y + first.H/2; mid < headerHeight/2-1 || mid > headerHeight/2+1 {
			t.Errorf("%s: header centered at %v, want %d", tc.name, mid, headerHeight/2)
		}
	}
}
