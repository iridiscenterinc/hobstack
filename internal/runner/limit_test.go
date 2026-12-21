package runner

import (
	"testing"
	"time"
)

func TestIsLimitError(t *testing.T) {
	for _, s := range []string{"You've hit your 5-hour limit · resets 9:50pm (Europe/Bucharest)",
		"You've hit your session limit · resets 1:40am (Europe/Bucharest)", "You've hit your weekly limit"} {
		if !IsLimitError(s) {
			t.Errorf("%q", s)
		}
	}
	if IsLimitError("rate limit exceeded on the npm registry") || IsLimitError("API Error: 401") {
		t.Error("not a usage limit")
	}
}

func TestLimitReset(t *testing.T) {
	buc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 21, 14, 30, 0, 0, buc)
	cases := []struct {
		msg  string
		want time.Time
	}{
		{"You've hit your 5-hour limit · resets 9:50pm (Europe/Bucharest)", time.Date(2026, 12, 21, 21, 50, 0, 0, buc)},
		{"You've hit your session limit · resets 1:40am (Europe/Bucharest)", time.Date(2026, 12, 22, 1, 40, 0, 0, buc)},
		{"You've hit your 5-hour limit · resets 2pm (Europe/Bucharest)", time.Date(2026, 12, 22, 14, 0, 0, 0, buc)},
		{"You've hit your 5-hour limit · resets 12pm (UTC)", time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)},
		{"You've hit your weekly limit · resets Dec 26, 9am (Europe/Bucharest)", time.Date(2026, 12, 26, 9, 0, 0, 0, buc)},
		{"You've hit your weekly limit · resets Jan 2 at 9am (Europe/Bucharest)", time.Date(2027, 1, 2, 9, 0, 0, 0, buc)},
	}
	for _, c := range cases {
		got, ok := LimitReset(c.msg, now)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%q: %v %v, want %v", c.msg, got, ok, c.want)
		}
	}
	if _, ok := LimitReset("You've hit your weekly limit", now); ok {
		t.Error("no time in the message")
	}
}
