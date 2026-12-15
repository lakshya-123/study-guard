package main

// The watchdog's decisions, kept apart from Windows so they can be tested on any system.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What the watchdog saw of StudyGuard.exe, written into each heartbeat line (PLAN.md, heartbeat line v2).
const (
	agentUp   = "up"   // running and its local page answered for this screen session
	agentHung = "hung" // running (its lock exists) but its page did not answer, or its counting stopped over a minute ago
	agentDown = "down" // not running while someone uses the screen
	agentNone = "none" // not expected to run: the first minute after a sign-in, or its program file is missing
)

const (
	logonGrace     = 60 * time.Second // a fresh sign-in gives StudyGuard.exe this long to start
	hungAfter      = 60 * time.Second // no answer for this long while the screen is usable: restart it
	tickStale      = 60 * time.Second // counting stopped this long ago: report "hung" (not restarted for that alone)
	maxRestarts    = 3                // hung restarts per hour
	stepGapReset   = 30 * time.Second // a pause in the watchdog's own loop longer than this (sleep, freeze) restarts the hang clock
	missingBeatGap = 60 * time.Second // B6: our own beats stopped this long while someone was signed in
)

// beat is one heartbeat line: "<unix> <agent> <offSec> <day>".
type beat struct {
	T      time.Time
	Agent  string
	OffSec int
	Day    string
}

func (b beat) line() string {
	day := b.Day
	if day == "" {
		day = "-"
	}
	return fmt.Sprintf("%d %s %d %s\n", b.T.Unix(), b.Agent, b.OffSec, day)
}

// appendHeartbeatV2 writes one v2 line to alive/YYYYMMDD.log (UTC date), the same files core.AppendHeartbeat used.
// TODO(merge): replace with core.AppendHeartbeatV2(dir, core.Heartbeat{...}) once lane 1 is merged; the line format is identical.
func appendHeartbeatV2(dir string, b beat) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, b.T.UTC().Format("20060102")+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.line())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// agentInfo is the part of StudyGuard.exe's /api/info the watchdog reads. Pointers tell a missing field from a zero.
type agentInfo struct {
	Session *uint32 `json:"session"`
	Day     *string `json:"day"`
	OffSec  *int    `json:"offSec"`
	Tick    *int64  `json:"tick"`
}

var infoPorts = []int{47615, 47616, 47617}

// probeInfo asks every port at once and returns the answer whose session is sid, or nil.
func probeInfo(ctx context.Context, c *http.Client, urls []string, sid uint32) *agentInfo {
	var (
		mu   sync.Mutex
		best *agentInfo
		wg   sync.WaitGroup
	)
	for _, u := range urls {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return
			}
			resp, err := c.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			var in agentInfo
			if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&in) != nil {
				return
			}
			if in.Session == nil || *in.Session != sid {
				return
			}
			mu.Lock()
			if best == nil {
				best = &in
			}
			mu.Unlock()
		}(u)
	}
	wg.Wait()
	return best
}

func infoURLs() []string {
	out := make([]string, len(infoPorts))
	for i, p := range infoPorts {
		out[i] = "http://127.0.0.1:" + strconv.Itoa(p) + "/api/info"
	}
	return out
}

func newInfoClient() *http.Client {
	return &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
}

// probe is what the Windows side saw in one step.
type probe struct {
	Session    uint32
	User       string
	Usable     bool // someone is signed in on the screen and it is not locked
	Asleep     bool // between a suspend and a resume notice
	Running    bool // StudyGuard.exe's lock exists in this session
	ExeMissing bool // the program file is gone (often quarantined by antivirus)
	Info       *agentInfo
}

// decision is what to do after one look.
type decision struct {
	Beat          *beat // nil when nobody uses the screen
	Restart       bool  // kill the hung StudyGuard.exe in this session and start it again
	NotifyMissing bool  // tell the person the program file is missing (once a day)
	Logs          []string
}

type monitor struct {
	key        string    // session and user of the current sign-in
	graceUntil time.Time // logon grace ends
	watchFrom  time.Time // hang clock: start of the current stretch of usable, awake screen
	lastAnswer time.Time // the agent last answered
	answered   bool      // the running copy answered at least once (a copy that never answers isn't restarted)
	quietSaid  bool      // "never answered" was logged for this copy
	limitSaid  bool      // "restart limit reached" was logged in this hour
	restarts   []time.Time
	noticeDay  string // local date the missing-file notice was last shown
	lastStep   time.Time
	lastUp     time.Duration // unbiased (sleep-free) time at lastStep
	lastUsable bool
}

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// step decides one round. now is the wall clock, up the sleep-free time since boot.
func (m *monitor) step(now time.Time, up time.Duration, p probe) decision {
	var out decision
	logf := func(f string, a ...any) { out.Logs = append(out.Logs, fmt.Sprintf(f, a...)) }

	gap := now.Sub(m.lastStep)
	if !m.lastStep.IsZero() && m.lastUsable && p.Usable && gap >= missingBeatGap && up-m.lastUp >= missingBeatGap {
		logf("no heartbeats for %s while %s was signed in: the watchdog itself was held up", gap.Round(time.Second), p.User)
	}
	if !m.lastStep.IsZero() && gap > stepGapReset {
		m.watchFrom = time.Time{}
	}
	m.lastStep, m.lastUp, m.lastUsable = now, up, p.Usable

	if !p.Usable {
		m.watchFrom = time.Time{}
		return out
	}
	if key := fmt.Sprintf("%d/%s", p.Session, p.User); key != m.key {
		m.key = key
		m.graceUntil = now.Add(logonGrace)
		m.answered, m.quietSaid = false, false
	}
	if p.Asleep {
		m.watchFrom = time.Time{}
	} else if m.watchFrom.IsZero() {
		m.watchFrom = now
	}

	answered := p.Running && p.Info != nil && p.Info.Session != nil && *p.Info.Session == p.Session
	b := beat{T: now, OffSec: -1, Day: "-"}
	switch {
	case !p.Running && p.ExeMissing:
		b.Agent = agentNone
	case !p.Running:
		b.Agent = agentDown
	case answered:
		b.Agent = agentUp
		if t := p.Info.Tick; t != nil && *t > 0 && now.Sub(time.Unix(*t, 0)) > tickStale {
			b.Agent = agentHung
		}
		if b.Agent == agentUp {
			if d := p.Info.Day; d != nil && dayRe.MatchString(*d) {
				b.Day = *d
			}
			if o := p.Info.OffSec; o != nil && *o >= 0 {
				b.OffSec = *o
			}
		}
	default:
		b.Agent = agentHung
	}
	if (b.Agent == agentDown || b.Agent == agentHung) && now.Before(m.graceUntil) {
		b.Agent = agentNone
	}
	out.Beat = &b

	// Hang watch (E3).
	switch {
	case !p.Running:
		m.answered, m.quietSaid = false, false
	case answered:
		m.answered, m.quietSaid = true, false
		m.lastAnswer = now
	case !m.watchFrom.IsZero():
		from := m.watchFrom
		if m.answered && m.lastAnswer.After(from) {
			from = m.lastAnswer
		}
		silent := now.Sub(from)
		if silent < hungAfter {
			break
		}
		if !m.answered {
			if !m.quietSaid && now.After(m.graceUntil) {
				logf("StudyGuard.exe is running in session %d but its local page has not answered for %s; not restarting a copy that never answered (its ports may be taken)", p.Session, silent.Round(time.Second))
				m.quietSaid = true
			}
			break
		}
		m.restarts = recent(m.restarts, now)
		if len(m.restarts) >= maxRestarts {
			if !m.limitSaid {
				logf("StudyGuard.exe has not answered for %s; not restarting it: already restarted %d times in the last hour", silent.Round(time.Second), maxRestarts)
				m.limitSaid = true
			}
			break
		}
		m.restarts = append(m.restarts, now)
		m.limitSaid = false
		logf("StudyGuard.exe has not answered for %s while the screen was in use; restarting it (%d of %d this hour)", silent.Round(time.Second), len(m.restarts), maxRestarts)
		out.Restart = true
		m.answered = false
		m.watchFrom = now
	}

	// Missing program file (E6): once a day.
	if p.ExeMissing && !p.Running {
		if d := now.Format("2006-01-02"); d != m.noticeDay {
			m.noticeDay = d
			out.NotifyMissing = true
			logf("StudyGuard.exe is missing; telling session %d", p.Session)
		}
	}
	return out
}

func recent(ts []time.Time, now time.Time) []time.Time {
	out := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < time.Hour {
			out = append(out, t)
		}
	}
	return out
}

// svcMark is the watchdog's own note of its last step (alive/service), used after a restart to tell
// whether it was stopped while someone was signed in (B6). Format: "<unix> <usable 0|1> <boot unix>".
type svcMark struct {
	T      time.Time
	Usable bool
	Boot   time.Time
}

func (s svcMark) String() string {
	u := 0
	if s.Usable {
		u = 1
	}
	return fmt.Sprintf("%d %d %d\n", s.T.Unix(), u, s.Boot.Unix())
}

func parseSvcMark(b []byte) (svcMark, bool) {
	f := strings.Fields(string(b))
	if len(f) != 3 {
		return svcMark{}, false
	}
	var n [3]int64
	for i := range f {
		v, err := strconv.ParseInt(f[i], 10, 64)
		if err != nil {
			return svcMark{}, false
		}
		n[i] = v
	}
	return svcMark{T: time.Unix(n[0], 0), Usable: n[1] == 1, Boot: time.Unix(n[2], 0)}, true
}

// stoppedWhileSignedIn says, at start, whether the last run stopped in this same boot while someone was
// signed in, and for how long no beats were written.
func stoppedWhileSignedIn(prev svcMark, now, boot time.Time) (time.Duration, bool) {
	if !prev.Usable {
		return 0, false
	}
	if d := prev.Boot.Sub(boot); d > 2*time.Minute || d < -2*time.Minute {
		return 0, false // another boot: a shutdown, not a stop
	}
	gap := now.Sub(prev.T)
	if gap < missingBeatGap {
		return 0, false
	}
	return gap, true
}
