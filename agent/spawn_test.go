package agent

import (
	"path/filepath"
	"testing"
	"time"
)

// The tests check what was opened right after the call, so they run the launcher at once.
func init() { spawn = func(f func()) { f() } }

// A launcher that waits for the page (several seconds on a slow laptop) must not hold up the caller: the
// tray's message loop or the counting loop (N1 follow-up, seen in the round-3 Windows run).
func TestOpenAppDoesNotBlockTheCaller(t *testing.T) {
	old := spawn
	spawn = func(f func()) { go f() }
	defer func() { spawn = old }()
	dir, store := setup(t)
	f := newFake("a", &fakeLock{}, start)
	a := New(&slowOpen{fake: f, hold: make(chan struct{})}, store, ist, quiet(), filepath.Join(dir, "data"), "")
	p := a.P.(*slowOpen)
	defer close(p.hold)
	done := make(chan struct{})
	go func() { a.OnMenu(MenuOpen); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnMenu waited for the app window to load")
	}
}

type slowOpen struct {
	*fake
	hold chan struct{}
}

func (s *slowOpen) OpenApp(url string) { <-s.hold }
