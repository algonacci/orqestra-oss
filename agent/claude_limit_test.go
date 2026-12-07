package agent

import (
	"testing"
	"time"
	_ "time/tzdata"
)

// AW-018: the reset time comes from the error text; a limit without a
// readable one counts for five hours; other errors are not limits.
func TestLimitReset(t *testing.T) {
	wib, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 13, 30, 0, 0, wib)
	day := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, wib) }
	for _, tc := range []struct {
		text string
		at   time.Time
		want time.Time
	}{
		{"You've hit your 5-hour limit · resets 4:10pm (Asia/Jakarta)", at, day(2026, 12, 1, 16, 10)},
		{"You’ve hit your 5-hour limit · resets 4:10pm (Asia/Jakarta)", at.UTC(), day(2026, 12, 1, 16, 10)},
		{"You've hit your session limit · resets 12am (Asia/Jakarta)", at, day(2026, 12, 2, 0, 0)},
		{"You've hit your session limit · resets 12pm (Asia/Jakarta)", day(2026, 12, 1, 9, 0), day(2026, 12, 1, 12, 0)},
		{"You've hit your 5-hour limit · resets 1:15am (Asia/Jakarta)", day(2026, 12, 31, 22, 0), day(2027, 1, 1, 1, 15)},
		{"You've hit your weekly limit · resets Dec 4 at 7am (Asia/Jakarta)", at, day(2026, 12, 4, 7, 0)},
		{"You've hit your weekly limit · resets Jan 3, 7am (Asia/Jakarta)", day(2026, 12, 30, 9, 0), day(2027, 1, 3, 7, 0)},
		{"5-hour limit reached ∙ resets 4pm", at, day(2026, 12, 1, 16, 0)},
		// The turn ended just after the reset it names: already passed.
		{"You've hit your 5-hour limit · resets 4:10pm (Asia/Jakarta)", day(2026, 12, 1, 16, 11), day(2026, 12, 1, 16, 10)},
		{"You've hit your 5-hour limit · resets 11:55pm (Asia/Jakarta)", day(2026, 12, 2, 0, 1), day(2026, 12, 1, 23, 55)},
		// Not readable: five hours.
		{"You've hit your 5-hour limit", at, at.Add(5 * time.Hour)},
		{"You've hit your 5-hour limit · resets soon", at, at.Add(5 * time.Hour)},
		{"You've hit your 5-hour limit · resets 14:99pm", at, at.Add(5 * time.Hour)},
		{"You've hit your 5-hour limit · resets 4pm (Bukan/Zona)", at, at.Add(5 * time.Hour)},
		{"You've hit your weekly limit · resets Feb 31 at 7am", at, at.Add(5 * time.Hour)},
		{"You've hit your weekly limit · resets Nov 3 at 7am", at, at.Add(5 * time.Hour)},
	} {
		got, ok := LimitReset(tc.text, tc.at)
		if !ok || !got.Equal(tc.want) {
			t.Errorf("%q at %s: %s %v, want %s", tc.text, tc.at, got, ok, tc.want)
		}
	}
	for _, text := range []string{"", "boom", "error_max_turns", "context limit reached", "API Error: 429 rate limit",
		"dihentikan", "jelaskan limit · resets 4pm"} {
		if _, ok := LimitReset(text, at); ok {
			t.Errorf("%q counted as a usage limit", text)
		}
	}
}
