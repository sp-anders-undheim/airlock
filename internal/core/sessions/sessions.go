// Package sessions holds the pure session state machine and limit rules (Arch §5.1, UX §1). The Core's app layer
// applies these rules; keeping them pure makes them easy to test.
package sessions

import (
	"errors"
	"fmt"

	"airlock/internal/api"
)

// Event drives a transition.
type Event string

const (
	EvStarted  Event = "started"  // container is running
	EvFailed   Event = "failed"   // start failed (pull, create, start)
	EvStop     Event = "stop"     // user stop
	EvEnd      Event = "end"      // idle policy, admin, outage, container exit
	EvRestart  Event = "restart"  // running -> starting again (stop + recreate)
	EvRecreate Event = "recreate" // ended -> starting again
	EvRemove   Event = "remove"   // ended -> gone
)

// StateRemoved is the pseudo-state after Remove (the record is deleted).
const StateRemoved = "removed"

// ErrInvalidTransition is returned for actions that are not allowed in the current state.
var ErrInvalidTransition = errors.New("invalid session transition")

// Next returns the state after ev, or an error if ev isn't allowed in state.
func Next(state string, ev Event) (string, error) {
	switch state {
	case api.StateStarting:
		switch ev {
		case EvStarted:
			return api.StateRunning, nil
		case EvFailed, EvStop, EvEnd:
			return api.StateEnded, nil
		}
	case api.StateRunning:
		switch ev {
		case EvStop, EvEnd, EvFailed:
			return api.StateEnded, nil
		case EvRestart:
			return api.StateStarting, nil
		}
	case api.StateEnded:
		switch ev {
		case EvRecreate:
			return api.StateStarting, nil
		case EvRemove:
			return StateRemoved, nil
		}
	}
	return "", fmt.Errorf("%w: %s on %s", ErrInvalidTransition, ev, state)
}

// Counts reports whether a session in state counts toward the session limit.
func Counts(state string) bool { return state == api.StateStarting || state == api.StateRunning }

// ErrLimit is returned when the session limit is reached.
var ErrLimit = errors.New("session limit reached")

// CheckLimit returns ErrLimit if one more counting session would exceed max.
func CheckLimit(states []string, max int) error {
	n := 0
	for _, s := range states {
		if Counts(s) {
			n++
		}
	}
	if n >= max {
		return fmt.Errorf("%w (%d/%d)", ErrLimit, n, max)
	}
	return nil
}

// NoticeFor reports whether an end reason triggers the one-time ended-session notice (UX §1.2).
func NoticeFor(reason string) bool { return reason != "" && reason != api.ReasonUserStop }

// ReasonText is the plain-words reason (UX §1.2).
func ReasonText(reason, detail, policyText string) string {
	switch reason {
	case api.ReasonIdleTimeout:
		if policyText != "" {
			return "idle for " + policyText + " (idle-timeout)"
		}
		return "idle timeout"
	case api.ReasonStopOnDisconnect:
		return "you disconnected (stop-on-disconnect)"
	case api.ReasonAdmin:
		return "stopped by an admin"
	case api.ReasonOutage:
		return "outage (host, node or runtime restart)"
	case api.ReasonError:
		if detail != "" {
			return detail
		}
		return "the container exited"
	case api.ReasonUserStop:
		return "you stopped it"
	}
	return reason
}

// LowestFreeNumber returns the smallest positive number not in used.
func LowestFreeNumber(used []int) int {
	m := map[int]bool{}
	for _, n := range used {
		m[n] = true
	}
	for i := 1; ; i++ {
		if !m[i] {
			return i
		}
	}
}
