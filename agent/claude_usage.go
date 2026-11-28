package agent

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// ClaudeLimits is how much of an account's rolling limits is used, in
// percent, with Claude's own reset wording. -1 means not reported.
type ClaudeLimits struct {
	Session      int    `json:"session_pct"` // the 5-hour window
	Week         int    `json:"week_pct"`    // the 7-day window, all models
	SessionReset string `json:"session_reset,omitempty"`
	WeekReset    string `json:"week_reset,omitempty"`
	// SignInEnds is when the account's login expires, as /usage warns a few
	// days ahead ("2026-11-27 – 2026-11-30"); empty when it does not warn.
	SignInEnds string `json:"sign_in_ends,omitempty"`
}

// Known reports whether either window was read.
func (l ClaudeLimits) Known() bool { return l.Session >= 0 || l.Week >= 0 }

// Limits runs `claude -p "/usage"` under the profile. The slash command only
// reads the usage endpoint, it is not a model turn, so it costs no quota
// profiles can be asked in parallel.
func (c Claude) Limits(ctx context.Context, p ClaudeProfile) (ClaudeLimits, error) {
	bin := c.Bin
	if bin == "" {
		bin = lookPath("claude")
	}
	cmd := exec.CommandContext(ctx, bin, "-p", "/usage", "--output-format", "text")
	cmd.Env = claudeEnv(p.Dir)
	// Home is the folder the owner's profiles already trust; an untrusted cwd
	// makes headless Claude exit at the trust dialog.
	cmd.Dir, _ = os.UserHomeDir()
	// The login-expiry warning goes to stderr (23 Nov, Claude Code 2.1.330),
	// the limit lines to stdout; both are read.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return ClaudeLimits{Session: -1, Week: -1}, err
	}
	return parseClaudeUsage(stderr.String() + "\n" + string(out)), nil
}

var signInEnds = regexp.MustCompile(`sign-in ends between (\S+) and (\S+?)[\s(.,]`)

var usageLine = regexp.MustCompile(`(?m)^\s*Current (session|week)[^:]*:\s*(\d+)% used(?:\s*·\s*resets\s*(.+?))?\s*$`)

// parseClaudeUsage reads the two lines that matter:
//
//	Current session: 5% used · resets Nov 23 at 4:40pm (Asia/Jakarta)
//	Current week (all models): 1% used · resets Nov 27 at 7am (Asia/Jakarta)
func parseClaudeUsage(out string) ClaudeLimits {
	l := ClaudeLimits{Session: -1, Week: -1}
	if m := signInEnds.FindStringSubmatch(out); m != nil {
		l.SignInEnds = m[1] + " – " + m[2]
		if m[1] == m[2] {
			l.SignInEnds = m[1]
		}
	}
	for _, m := range usageLine.FindAllStringSubmatch(out, -1) {
		pct, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		reset := strings.TrimSpace(m[3])
		if m[1] == "session" {
			l.Session, l.SessionReset = pct, reset
		} else if l.Week < 0 { // "(all models)" comes first; later per-model lines don't override
			l.Week, l.WeekReset = pct, reset
		}
	}
	return l
}

// Roomiest picks the profile with the most room, as `claude-profile auto`
// does: lowest weekly use first, then lowest session use. Profiles without
// known limits come last; ok is false when none is known.
func Roomiest(profiles []ClaudeProfile, limits map[string]ClaudeLimits) (string, bool) {
	best, found := "", false
	var bw, bs int
	for _, p := range profiles {
		l, ok := limits[p.Name]
		if !ok || !l.Known() || !p.LoggedIn {
			continue
		}
		w, s := max(l.Week, 0), max(l.Session, 0)
		if !found || w < bw || (w == bw && s < bs) {
			best, bw, bs, found = p.Name, w, s, true
		}
	}
	return best, found
}
