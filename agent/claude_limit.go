package agent

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Use Claude’s five-hour rolling window when the reset time is unavailable.
const unknownReset = 5 * time.Hour

const maxReset = 32 * 24 * time.Hour

var (
	limitText = regexp.MustCompile(`(?i)\b(hit|reached) your [^·\n]{0,40}\blimit\b|\b(5-hour|session|weekly|usage|opus|sonnet) limit reached\b`)
	resetText = regexp.MustCompile(`(?i)\bresets\s+(?:at\s+)?(?:([a-z]{3})[a-z]*\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b(?:\s*\(([^)]+)\))?`)
)

// LimitReset accepts Claude’s wall-clock syntax with an optional date and timezone.
func LimitReset(text string, at time.Time) (time.Time, bool) {
	if !limitText.MatchString(text) {
		return time.Time{}, false
	}
	if reset, ok := parseReset(text, at); ok {
		return reset, true
	}
	return at.Add(unknownReset), true
}

func parseReset(text string, at time.Time) (time.Time, bool) {
	m := resetText.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}, false
	}
	loc := at.Location()
	if m[6] != "" {
		l, err := time.LoadLocation(strings.TrimSpace(m[6]))
		if err != nil {
			return time.Time{}, false
		}
		loc = l
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4]) // "" is 0
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}, false
	}
	hour %= 12
	if strings.EqualFold(m[5], "pm") {
		hour += 12
	}
	// A recent reset can precede the turn’s end.
	earliest := at.Add(-10 * time.Minute)
	local := at.In(loc)
	var reset time.Time
	if m[1] == "" {
		for day := -1; day <= 1; day++ {
			reset = time.Date(local.Year(), local.Month(), local.Day()+day, hour, minute, 0, 0, loc)
			if !reset.Before(earliest) {
				break
			}
		}
	} else {
		month, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
		day, _ := strconv.Atoi(m[2])
		if err != nil {
			return time.Time{}, false
		}
		for year := local.Year(); year <= local.Year()+1; year++ {
			reset = time.Date(year, month.Month(), day, hour, minute, 0, 0, loc)
			if reset.Day() != day {
				return time.Time{}, false // no such date
			}
			if !reset.Before(earliest) {
				break
			}
		}
	}
	if reset.Before(earliest) || reset.After(at.Add(maxReset)) {
		return time.Time{}, false
	}
	return reset, true
}
