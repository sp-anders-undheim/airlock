package app

import (
	"strings"
	"testing"
	"time"

	"airlock/internal/api"
)

func TestAccessRequestRules(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	row := func(status string, age time.Duration, decided *time.Time) *requestRow {
		return &requestRow{status: status, reason: "why", note: "ask Henrik", created: now.Add(-age), expires: now.Add(-age + requestTTL), decided: decided}
	}
	cases := []struct {
		name  string
		r     *requestRow
		state string
		can   bool
	}{
		{"never asked", nil, api.AccessNone, true},
		{"pending", row("pending", 2*day, nil), api.AccessPending, false},
		{"pending past 30 days, not swept yet", row("pending", 31*day, nil), api.AccessExpired, true},
		{"expired", row("expired", 40*day, at(-10*day)), api.AccessExpired, true},
		{"rejected 2 days ago", row("rejected", 3*day, at(-2*day)), api.AccessRejected, false},
		{"rejected 8 days ago", row("rejected", 9*day, at(-8*day)), api.AccessNone, true},
		{"approved, account exists", &requestRow{status: "approved", created: now, hasAccount: true}, api.AccessApproved, false},
		{"approved, account deleted later", &requestRow{status: "approved", created: now}, api.AccessNone, true},
	}
	for _, c := range cases {
		st := deriveState(c.r, now)
		if st.State != c.state {
			t.Errorf("%s: state %s, want %s", c.name, st.State, c.state)
		}
		if (canSubmit(st) == nil) != c.can {
			t.Errorf("%s: canSubmit=%v, want %v", c.name, canSubmit(st) == nil, c.can)
		}
	}
	st := deriveState(row("rejected", 3*day, at(-2*day)), now)
	if st.Note != "ask Henrik" || st.RetryFrom == nil || !st.RetryFrom.Equal(now.Add(5*day)) {
		t.Fatalf("rejected details: %+v", st)
	}
	if e := canSubmit(st); e == nil || e.Code != "too_soon" || !strings.Contains(e.Msg, "3 Dec") {
		t.Fatalf("cooldown message: %+v", e)
	}
	if st := deriveState(row("expired", 40*day, nil), now); st.PreviousReason != "why" {
		t.Fatal("expired keeps the old reason for the form")
	}
}

func TestCleanReason(t *testing.T) {
	if r, err := cleanReason("  Oracle migration\r\nCHG-4821  "); err != nil || r != "Oracle migration\nCHG-4821" {
		t.Fatalf("%q %v", r, err)
	}
	if _, err := cleanReason(strings.Repeat("ä", 500)); err != nil {
		t.Fatal("500 characters (not bytes) are allowed")
	}
	if _, err := cleanReason(strings.Repeat("a", 501)); err == nil {
		t.Fatal("501 characters must fail")
	}
}
