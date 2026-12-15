package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

func u32(v uint32) *uint32 { return &v }
func str(v string) *string { return &v }
func num(v int) *int       { return &v }
func i64(v int64) *int64   { return &v }

var t0 = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// run feeds steps every 10 s from t0 and returns the decisions.
type sim struct {
	m   monitor
	now time.Time
	up  time.Duration
}

func newSim() *sim { return &sim{now: t0, up: time.Hour} }

func (s *sim) next(p probe) decision {
	d := s.m.step(s.now, s.up, p)
	s.now = s.now.Add(10 * time.Second)
	s.up += 10 * time.Second
	return d
}

func upProbe() probe {
	return probe{Session: 1, User: "lakshya", Usable: true, Running: true,
		Info: &agentInfo{Session: u32(1), Day: str("2026-12-15"), OffSec: num(420)}}
}

func TestBeatLineFormat(t *testing.T) {
	b := beat{T: time.Unix(1765800000, 0), Agent: agentUp, OffSec: 420, Day: "2026-12-15"}
	if got := b.line(); got != "1765800000 up 420 2026-12-15\n" {
		t.Fatalf("line %q", got)
	}
	b = beat{T: time.Unix(1765800000, 0), Agent: agentDown, OffSec: -1}
	if got := b.line(); got != "1765800000 down -1 -\n" {
		t.Fatalf("line %q", got)
	}
}

func TestAppendHeartbeatV2UsesUTCDate(t *testing.T) {
	dir := t.TempDir()
	ist := time.FixedZone("IST", 5*3600+1800)
	at := time.Date(2026, 12, 16, 2, 0, 0, 0, ist) // still Dec 15 in UTC
	if err := appendHeartbeatV2(dir, beat{T: at, Agent: agentUp, OffSec: 0, Day: "2026-12-15"}); err != nil {
		t.Fatal(err)
	}
	if err := appendHeartbeatV2(dir, beat{T: at.Add(10 * time.Second), Agent: agentHung, OffSec: -1, Day: "-"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "20261215.log"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%d up 0 2026-12-15\n%d hung -1 -\n", at.Unix(), at.Unix()+10)
	if string(b) != want {
		t.Fatalf("file %q want %q", b, want)
	}
}

func TestBeatStates(t *testing.T) {
	s := newSim()
	p := upProbe()
	p.Running, p.Info = false, nil
	if d := s.next(p); d.Beat == nil || d.Beat.Agent != agentNone {
		t.Fatalf("first minute after sign-in should be none, got %+v", d.Beat)
	}
	for i := 0; i < 6; i++ {
		s.next(p)
	}
	if d := s.next(p); d.Beat.Agent != agentDown {
		t.Fatalf("after the grace: %s", d.Beat.Agent)
	}
	d := s.next(upProbe())
	if d.Beat.Agent != agentUp || d.Beat.OffSec != 420 || d.Beat.Day != "2026-12-15" {
		t.Fatalf("up beat %+v", d.Beat)
	}
	// Paused (another account counting): day "" and no offSec.
	p = upProbe()
	p.Info.Day, p.Info.OffSec = str(""), nil
	if d := s.next(p); d.Beat.Agent != agentUp || d.Beat.Day != "-" || d.Beat.OffSec != -1 {
		t.Fatalf("paused beat %+v", d.Beat)
	}
	// Junk day is not copied.
	p = upProbe()
	p.Info.Day = str("2026-12-15 9")
	if d := s.next(p); d.Beat.Day != "-" {
		t.Fatalf("junk day copied: %+v", d.Beat)
	}
	// Another session's agent answered: not ours.
	p = upProbe()
	p.Info.Session = u32(2)
	if d := s.next(p); d.Beat.Agent != agentHung {
		t.Fatalf("other session: %s", d.Beat.Agent)
	}
	// Counting stopped over a minute ago: hung, but not restarted for that.
	p = upProbe()
	p.Info.Tick = i64(s.now.Add(-2 * time.Minute).Unix())
	if d := s.next(p); d.Beat.Agent != agentHung || d.Restart || d.Beat.OffSec != -1 {
		t.Fatalf("stale tick %+v restart %v", d.Beat, d.Restart)
	}
	// Locked: no beat.
	p = upProbe()
	p.Usable = false
	if d := s.next(p); d.Beat != nil {
		t.Fatalf("beat while locked")
	}
}

func silent() probe { p := upProbe(); p.Info = nil; return p }

func TestHungRestartAfter60s(t *testing.T) {
	s := newSim()
	for i := 0; i < 7; i++ {
		s.next(upProbe())
	}
	var restartAt int
	for i := 1; i <= 10; i++ {
		if d := s.next(silent()); d.Restart {
			restartAt = i
			if len(d.Logs) == 0 || !strings.Contains(d.Logs[0], "restarting") {
				t.Fatalf("restart not logged: %v", d.Logs)
			}
			break
		}
	}
	// Last answer at step 7 (t=60s); silent steps at 70, 80, ... ; 60 s of silence at t=120 = silent step 6.
	if restartAt != 6 {
		t.Fatalf("restart at silent step %d, want 6", restartAt)
	}
	// The new copy never answers: no second restart.
	for i := 0; i < 30; i++ {
		if d := s.next(silent()); d.Restart {
			t.Fatalf("restarted a copy that never answered")
		}
	}
}

func TestHungRestartsAtMostThreePerHour(t *testing.T) {
	s := newSim()
	n := 0
	for i := 0; i < 360; i++ { // one hour
		p := silent()
		if i%12 == 0 { // the restarted copy answers once, then hangs again
			p = upProbe()
			p.Info.Tick = i64(s.now.Unix())
		}
		if s.next(p).Restart {
			n++
		}
	}
	if n != maxRestarts {
		t.Fatalf("%d restarts in an hour, want %d", n, maxRestarts)
	}
}

func TestNoRestartWhileLockedOrAsleep(t *testing.T) {
	s := newSim()
	for i := 0; i < 7; i++ {
		s.next(upProbe())
	}
	locked := silent()
	locked.Usable = false
	for i := 0; i < 20; i++ {
		if s.next(locked).Restart {
			t.Fatal("restart while locked")
		}
	}
	asleep := silent()
	asleep.Asleep = true
	for i := 0; i < 20; i++ {
		if s.next(asleep).Restart {
			t.Fatal("restart while asleep")
		}
	}
	// Back on the screen: the 60 s count starts again.
	for i := 1; i <= 6; i++ {
		if s.next(silent()).Restart {
			t.Fatalf("restart %d steps after unlock", i)
		}
	}
	if !s.next(silent()).Restart {
		t.Fatal("no restart 60 s after unlock")
	}
}

func TestSleepGapRestartsHangClock(t *testing.T) {
	s := newSim()
	for i := 0; i < 7; i++ {
		s.next(upProbe())
	}
	s.now = s.now.Add(8 * time.Hour) // S3 sleep: the wall clock jumps, the sleep-free clock doesn't
	if d := s.next(silent()); d.Restart {
		t.Fatal("restarted right after a sleep")
	}
	for _, l := range s.next(silent()).Logs {
		if strings.Contains(l, "held up") {
			t.Fatal("a sleep was logged as a watchdog stop")
		}
	}
}

func TestMissingExeNoticeOncePerDay(t *testing.T) {
	s := newSim()
	p := upProbe()
	p.Running, p.Info, p.ExeMissing = false, nil, true
	notices := 0
	for i := 0; i < 8640; i++ { // 24 h
		d := s.next(p)
		if d.Beat.Agent != agentNone {
			t.Fatalf("missing exe beat %s", d.Beat.Agent)
		}
		if d.NotifyMissing {
			notices++
		}
	}
	if notices != 2 { // Dec 15 and Dec 16
		t.Fatalf("%d notices over 24 h from 10:00, want 2", notices)
	}
}

func TestWatchdogHeldUpIsLogged(t *testing.T) {
	s := newSim()
	s.next(upProbe())
	s.now = s.now.Add(90 * time.Second)
	s.up += 90 * time.Second
	d := s.next(upProbe())
	if len(d.Logs) == 0 || !strings.Contains(d.Logs[0], "held up") {
		t.Fatalf("logs %v", d.Logs)
	}
}

func TestStoppedWhileSignedIn(t *testing.T) {
	boot := t0.Add(-3 * time.Hour)
	m := svcMark{T: t0, Usable: true, Boot: boot.Add(time.Second)}
	got, ok := parseSvcMark([]byte(m.String()))
	if !ok || !got.T.Equal(m.T) || !got.Usable || !got.Boot.Equal(m.Boot) {
		t.Fatalf("round trip %+v", got)
	}
	if gap, ok := stoppedWhileSignedIn(got, t0.Add(5*time.Minute), boot); !ok || gap != 5*time.Minute {
		t.Fatalf("stop not seen: %v %v", gap, ok)
	}
	if _, ok := stoppedWhileSignedIn(got, t0.Add(30*time.Second), boot); ok {
		t.Fatal("a normal restart counted as a stop")
	}
	if _, ok := stoppedWhileSignedIn(got, t0.Add(time.Hour), boot.Add(time.Hour)); ok {
		t.Fatal("a reboot counted as a stop")
	}
	got.Usable = false
	if _, ok := stoppedWhileSignedIn(got, t0.Add(time.Hour), boot); ok {
		t.Fatal("stopped while nobody was signed in counted")
	}
	if _, ok := parseSvcMark([]byte("12 x 3")); ok {
		t.Fatal("junk parsed")
	}
}

func TestProbeInfoPicksTheSession(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"session":2,"day":"2026-12-15","offSec":5}`))
	}))
	defer other.Close()
	mine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"session":1,"day":"2026-12-15","offSec":300,"tick":1765800000}`))
	}))
	defer mine.Close()
	stuck := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer stuck.Close()
	c := newInfoClient()
	c.Timeout = 300 * time.Millisecond
	start := time.Now()
	in := probeInfo(context.Background(), c, []string{other.URL, stuck.URL, mine.URL}, 1)
	if in == nil || *in.OffSec != 300 || *in.Day != "2026-12-15" || *in.Tick != 1765800000 {
		t.Fatalf("got %+v", in)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("ports were not asked at once")
	}
	if in := probeInfo(context.Background(), c, []string{other.URL, stuck.URL}, 1); in != nil {
		t.Fatalf("answer from another session taken: %+v", in)
	}
}

func TestBeatLineMatchesCoreParser(t *testing.T) {
	for _, b := range []beat{
		{T: time.Unix(1765800000, 0), Agent: agentUp, OffSec: 420, Day: "2026-12-15"},
		{T: time.Unix(1765800010, 0), Agent: agentDown, OffSec: -1, Day: "-"},
	} {
		h, ok := core.ParseHeartbeat(strings.TrimSpace(b.line()))
		if !ok || !h.T.Equal(b.T) || h.Agent != b.Agent || h.OffSec != b.OffSec {
			t.Fatalf("core parsed %q as %+v (ok %v)", b.line(), h, ok)
		}
	}
}
