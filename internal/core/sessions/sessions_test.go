package sessions

import (
	"errors"
	"testing"

	"airlock/internal/api"
)

func TestTransitions(t *testing.T) {
	ok := []struct {
		from string
		ev   Event
		to   string
	}{
		{api.StateStarting, EvStarted, api.StateRunning},
		{api.StateStarting, EvFailed, api.StateEnded},
		{api.StateRunning, EvStop, api.StateEnded},
		{api.StateRunning, EvEnd, api.StateEnded},
		{api.StateRunning, EvRestart, api.StateStarting},
		{api.StateEnded, EvRecreate, api.StateStarting},
		{api.StateEnded, EvRemove, StateRemoved},
	}
	for _, c := range ok {
		got, err := Next(c.from, c.ev)
		if err != nil || got != c.to {
			t.Errorf("%s --%s--> %s, got %s %v", c.from, c.ev, c.to, got, err)
		}
	}
	bad := []struct {
		from string
		ev   Event
	}{
		{api.StateRunning, EvRemove},   // Remove only on ended sessions
		{api.StateEnded, EvStop},       // Stop only on running ones
		{api.StateEnded, EvRestart},    // ended sessions are recreated, not restarted
		{api.StateRunning, EvRecreate},
		{api.StateStarting, EvRemove},
	}
	for _, c := range bad {
		if _, err := Next(c.from, c.ev); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("%s on %s should fail", c.ev, c.from)
		}
	}
}

func TestLimit(t *testing.T) {
	if err := CheckLimit([]string{api.StateRunning, api.StateEnded, api.StateEnded, api.StateStarting}, 3); err != nil {
		t.Fatal("ended sessions must not count", err)
	}
	if err := CheckLimit([]string{api.StateRunning, api.StateStarting, api.StateRunning}, 3); !errors.Is(err, ErrLimit) {
		t.Fatal("limit not enforced")
	}
	if err := CheckLimit(nil, 0); !errors.Is(err, ErrLimit) {
		t.Fatal("zero limit")
	}
}

func TestNoticeAndNumbers(t *testing.T) {
	if NoticeFor(api.ReasonUserStop) || !NoticeFor(api.ReasonOutage) || !NoticeFor(api.ReasonIdleTimeout) {
		t.Fatal("notice rules")
	}
	if LowestFreeNumber([]int{1, 2, 4}) != 3 || LowestFreeNumber(nil) != 1 {
		t.Fatal("numbers")
	}
	if ReasonText(api.ReasonIdleTimeout, "", "8h") != "idle for 8h (idle-timeout)" {
		t.Fatal(ReasonText(api.ReasonIdleTimeout, "", "8h"))
	}
}
