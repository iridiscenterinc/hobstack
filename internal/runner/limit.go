package runner

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// limitRe: claude's message when the account is used up: "You've hit your 5-hour limit · resets 9:50pm
// (Europe/Bucharest)", also "session limit", "weekly limit" (taken from real failed runs).
var limitRe = regexp.MustCompile(`(?i)hit your [a-z0-9 \-]*limit`)

// IsLimitError says whether a run failed because the account hit a usage limit (it works again after the reset).
func IsLimitError(msg string) bool {
	return limitRe.MatchString(msg)
}

// resetRe: "resets 9:50pm (Europe/Bucharest)", "resets 7pm", "resets Dec 26, 9am (Europe/Bucharest)",
// "resets Dec 26 at 9am".
var resetRe = regexp.MustCompile(`(?i)resets\s+(?:([a-z]{3,9})\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)(?:\s*\(([^)]+)\))?`)

// LimitReset reads when the limit resets from claude's message, as the first such moment after now.
// ok false when the message has no time.
func LimitReset(msg string, now time.Time) (time.Time, bool) {
	m := resetRe.FindStringSubmatch(msg)
	if m == nil {
		return time.Time{}, false
	}
	loc := now.Location()
	if m[6] != "" {
		if l, err := time.LoadLocation(strings.TrimSpace(m[6])); err == nil {
			loc = l
		}
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}, false
	}
	hour %= 12
	if strings.EqualFold(m[5], "pm") {
		hour += 12
	}
	local := now.In(loc)
	year, month, day := local.Date()
	if m[1] != "" {
		mon, ok := monthOf(m[1])
		d, _ := strconv.Atoi(m[2])
		if !ok || d < 1 || d > 31 {
			return time.Time{}, false
		}
		month, day = mon, d
		at := time.Date(year, month, day, hour, minute, 0, 0, loc)
		if at.Before(now.Add(-24 * time.Hour)) { // "Jan 2" read on Dec 30
			at = at.AddDate(1, 0, 0)
		}
		return at, true
	}
	at := time.Date(year, month, day, hour, minute, 0, 0, loc)
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at, true
}

func monthOf(s string) (time.Month, bool) {
	s = strings.ToLower(s)
	if len(s) < 3 {
		return 0, false
	}
	for m := time.January; m <= time.December; m++ {
		if strings.HasPrefix(strings.ToLower(m.String()), s[:3]) {
			return m, true
		}
	}
	return 0, false
}
