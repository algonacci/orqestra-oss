package main

import (
	"regexp"
	"strings"
)

var (
	mdTableRule  = regexp.MustCompile(`^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$`)
	mdLinePrefix = regexp.MustCompile(`^(#{1,6}\s+|>\s?|[-*+]\s+\[[ xX]\]\s+|[-*+]\s+|\d+[.)]\s+)`)
	mdImage      = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink       = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdStrong     = regexp.MustCompile(`\*\*(.+?)\*\*`)
	mdStrike     = regexp.MustCompile(`~~(.+?)~~`)
	mdEm         = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*]*?)\*`)
	mdCode       = regexp.MustCompile("`+([^`]+)`+")
)

func markdownPreview(src string, compact bool) string {
	var lines []string
	fenced := false
	for _, line := range strings.Split(src, "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			fenced = !fenced
			continue
		}
		if s == "" || mdTableRule.MatchString(s) || s == "---" || s == "***" || s == "___" {
			continue
		}
		if !fenced {
			s = mdLinePrefix.ReplaceAllString(s, "")
			if strings.HasPrefix(s, "|") || strings.HasSuffix(s, "|") {
				var cells []string
				for _, cell := range strings.Split(strings.Trim(s, "|"), "|") {
					if cell = strings.TrimSpace(cell); cell != "" {
						cells = append(cells, cell)
					}
				}
				s = strings.Join(cells, " · ")
			}
			s = mdImage.ReplaceAllString(s, "$1")
			s = mdLink.ReplaceAllString(s, "$1")
			s = mdCode.ReplaceAllString(s, "$1")
			s = mdStrong.ReplaceAllString(s, "$1")
			s = mdStrike.ReplaceAllString(s, "$1")
			s = mdEm.ReplaceAllString(s, "$1$2")
		}
		if s = strings.TrimSpace(s); s != "" {
			lines = append(lines, s)
		}
	}
	if compact {
		return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	}
	return strings.Join(lines, "\n")
}
