package core

import (
	"testing"
	"time"
)

func TestLauncher(t *testing.T) {
	var l Launcher
	t0 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	// Running: never start.
	if l.Due(at(0), 1, true, true) {
		t.Fatal("started while running")
	}
	// Missing: wait 30 s first.
	for s := 10; s < 30; s += 10 {
		if l.Due(at(s), 1, true, false) {
			t.Fatalf("started too soon at %ds", s)
		}
	}
	if !l.Due(at(40), 1, true, false) {
		t.Fatal("didn't start after 30 s")
	}
	// Backoff: not again for 15 s, then 30 s.
	if l.Due(at(50), 1, true, false) {
		t.Fatal("retried before backoff")
	}
	if !l.Due(at(60), 1, true, false) {
		t.Fatal("no retry after 15 s")
	}
	if l.Due(at(80), 1, true, false) || !l.Due(at(90), 1, true, false) {
		t.Fatal("second backoff should be 30 s")
	}
	// Backoff never passes 5 minutes.
	now := 90
	for i := 0; i < 20; i++ {
		now += 400
		if !l.Due(at(now), 1, true, false) {
			t.Fatalf("no retry after 400 s (try %d)", i)
		}
	}
	// Locked or nobody signed in: never start.
	var m Launcher
	for s := 0; s < 600; s += 10 {
		if m.Due(at(s), 2, false, false) {
			t.Fatal("started while not usable")
		}
	}
	// Running again resets the backoff; a new session starts fresh.
	l.Due(at(now+10), 1, true, true)
	if l.Due(at(now+20), 3, true, false) {
		t.Fatal("new session must wait 30 s too")
	}
	if !l.Due(at(now+60), 3, true, false) {
		t.Fatal("new session never started")
	}
}
