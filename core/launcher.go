package core

import "time"

// Launcher decides when to start StudyGuard.exe again. Kept apart from Windows so it can be tested.
type Launcher struct {
	missingSince time.Time
	nextTry      time.Time
	backoff      time.Duration
	lastSession  uint32
}

// Due says whether to start the agent now, given whether it's running in the console session.
func (l *Launcher) Due(now time.Time, session uint32, usable, running bool) bool {
	if session != l.lastSession {
		l.lastSession = session
		l.missingSince = time.Time{}
		l.backoff = 0
		l.nextTry = time.Time{}
	}
	if !usable || running {
		l.missingSince = time.Time{}
		if running {
			l.backoff = 0
		}
		return false
	}
	if l.missingSince.IsZero() {
		l.missingSince = now
	}
	// Give the sign-in start-up 30 seconds before stepping in.
	if now.Sub(l.missingSince) < 30*time.Second || now.Before(l.nextTry) {
		return false
	}
	if l.backoff == 0 {
		l.backoff = 15 * time.Second
	} else if l.backoff *= 2; l.backoff > 5*time.Minute {
		l.backoff = 5 * time.Minute
	}
	l.nextTry = now.Add(l.backoff)
	return true
}
