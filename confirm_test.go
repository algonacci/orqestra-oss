package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// UI-005: Enter in a confirmation is Cancel; only the destructive button
// runs the action.
func TestConfirmationEnterCancels(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	tt := ui.NewTester(a.view, 1280, 900)
	ran := 0
	a.ask("Buang?", "Hilang.", T("Buang"), func() { ran++ })
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ran != 0 || a.asking.open {
		t.Fatalf("Enter ran %d, open %v", ran, a.asking.open)
	}
	a.ask("Buang?", "Hilang.", T("Buang"), func() { ran++ })
	tt.Frame()
	if err := tt.Click(T("Buang")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ran != 1 {
		t.Fatalf("Buang ran %d", ran)
	}
}
