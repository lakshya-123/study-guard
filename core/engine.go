package core

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Window is the window in front, as Windows reports it.
type Window struct {
	Exe   string `json:"exe"`
	Path  string `json:"path,omitempty"` // full path of the program file; "" when Windows didn't say
	Title string `json:"title"`
	Hwnd  uint64 `json:"hwnd"`
	Pid   uint32 `json:"pid"`
}

// Tab is one Chrome tab the extension reports: the active tab of each window, plus any tab playing sound or video.
type Tab struct {
	ID           int    `json:"id"`
	WindowID     int    `json:"windowId"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	Active       bool   `json:"active"`
	Audible      bool   `json:"audible"`
	Muted        bool   `json:"muted"`
	VideoPlaying bool   `json:"videoPlaying"`
	Visible      bool   `json:"visible"`
	Incognito    bool   `json:"incognito"`
}

// BrowserReport comes from the extension about once a second.
type BrowserReport struct {
	FocusedWindow int    `json:"focusedWindow"` // 0 when no Chrome window the extension can see has focus
	Tabs          []Tab  `json:"tabs"`
	Version       string `json:"version"`
}

// AudioProc is a program with an active sound session.
type AudioProc struct {
	Key   string `json:"key"`
	Pid   uint32 `json:"pid"`
	Exe   string `json:"exe"`
	Path  string `json:"path,omitempty"` // full path of the program file; "" when unknown
	Title string `json:"title"`
}

// Obs is what the laptop looks like this second.
type Obs struct {
	Mono    time.Duration // monotonic clock since the agent started
	Wall    time.Time     // Windows clock
	Resumed bool          // the laptop woke from sleep since the last tick
	Locked  bool          // locked, signed out, screen off or another user's session in front
	IdleFor time.Duration // time since the last keyboard or mouse input
	Fg      Window
	Audio   []AudioProc

	// BootID names this Windows boot (for example the registry value
	// HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters\BootId).
	// It must change whenever SinceBoot starts again from zero, Fast Startup boots included. "" = unknown.
	BootID string
	// SinceBoot is the time since that boot, INCLUDING time asleep or hibernated (GetTickCount64 or
	// QueryInterruptTime, not the "unbiased" timer). With BootID it lets a restarted agent carry on with
	// the time it trusted, so a clock change plus a restart can't start a fresh day.
	SinceBoot time.Duration
}

// Note is a Windows notification to show.
type Note struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// AwayPrompt asks "were you studying?" after time away.
type AwayPrompt struct {
	ID    int64     `json:"id"`
	Ms    int64     `json:"ms"`
	Until time.Time `json:"until"`
	// Subject: the subject studied right before the time away, today ("" when there was none, or only
	// General). The screens offer it as the obvious answer to "Yes, I was studying".
	Subject string `json:"subject,omitempty"`
	day     string
	from    time.Time
}

// Action is what the agent should do after a tick.
type Action struct {
	Bucket      Bucket      `json:"bucket"`
	Now         Verdict     `json:"now"`
	BlockFg     bool        `json:"blockFg"`
	BlockReason string      `json:"blockReason,omitempty"`
	FgHwnd      uint64      `json:"fgHwnd,omitempty"`
	Mute        []string    `json:"mute,omitempty"`
	Unmute      []string    `json:"unmute,omitempty"`
	Overlay     string      `json:"overlay,omitempty"` // "", "block", "offline", "offline-check"
	Notes       []Note      `json:"notes,omitempty"`
	Prompt      *AwayPrompt `json:"prompt,omitempty"`
	Day         string      `json:"day"`
	// SaveNow: time was booked from the watchdog's heartbeats (or restored from them). Save the state at
	// once, so a kill right after can't book the same gap twice.
	SaveNow bool `json:"saveNow,omitempty"`
}

// TabDecision tells the extension what to do with one tab.
type TabDecision struct {
	ID      int      `json:"id"`
	Do      string   `json:"do"` // ok, strip, block
	Text    string   `json:"text,omitempty"`
	Cat     Category `json:"cat"`
	Subject string   `json:"subject,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	// CanMarkStudy: offer "This is study" for this tab's site (false for off-task-list sites, study, and
	// pages that aren't web sites).
	CanMarkStudy bool `json:"canMarkStudy"`
}

// Archive keeps finished days.
type Archive interface {
	SaveDay(DayState) error
	LoadDay(day string) (DayState, bool)
}

// rec is a recent stretch, kept for an hour so idle time can be corrected afterwards.
type rec struct {
	Start      time.Time `json:"s"`
	End        time.Time `json:"e"`
	Ms         int64     `json:"ms"`
	Bucket     Bucket    `json:"b"`
	Label      string    `json:"l"`
	Subject    string    `json:"sub"`
	Rule       string    `json:"r"`
	Why        string    `json:"w"`
	Media      bool      `json:"m"`  // off-task sound or video (never moved to away)
	StudyMedia bool      `json:"sm"` // a visible study video playing (never moved to away)
	Self       bool      `json:"self"`
	Fault      bool      `json:"f"` // Study Guard's own lost time (BOff, counted in FaultMs)
	Kind       string    `json:"k"` // site, app or file, for the day review
	Name       string    `json:"n"`
	// Title: the page or window title this study time is logged under (Day.Titles), for rules that log
	// titles. Booking the record books the title too, so time later moved to Away leaves the title as well.
	Title string `json:"t,omitempty"`
}

const (
	HeartbeatEvery = 10 * time.Second
	gapThreshold   = 5 * time.Second
	// StallMax: a pause of the running agent up to this long, without a resume, is Study Guard's own stall.
	// Longer pauses are a frozen or sleeping laptop (Modern Standby) and are not counted.
	StallMax = 60 * time.Second
	// FaultAllowance: time a day that Study Guard may lose by its own fault without counting it anywhere.
	FaultAllowance = 15 * time.Minute

	clockSlack    = 3 * time.Second
	ringKeep      = 60 * time.Minute
	extStale      = 5 * time.Second
	unknownGrace  = 2 * time.Minute
	mismatchGrace = 4 * time.Second
	// ChromeGrace: Chrome without a fresh report from the extension is Essential this long after it comes
	// to the front, after a resume and after the agent starts. Then it counts as off-task.
	ChromeGrace      = 6 * time.Second
	chromeGraceAgain = 60 * time.Second // no new grace within this long of charging a silent Chrome
	// BlockDebounce: an off-task window must stay in front this long before it is minimised and covered.
	BlockDebounce = 2 * time.Second

	awayPromptMin = 5 * time.Minute
	awayPromptMax = 45 * time.Minute
	// AwayPromptWindow: how long "were you studying?" can be answered.
	AwayPromptWindow = 10 * time.Minute
	// StudyVideoMax: a visible study video keeps idle time as study for at most this long without input.
	StudyVideoMax = 90 * time.Minute

	// The offline timer asks "still studying?" at a random time 45-75 minutes after the last answer,
	// and stops when there is no answer within OfflineGrace.
	OfflineCheckMin = 45 * time.Minute
	OfflineCheckMax = 75 * time.Minute
	OfflineGrace    = 15 * time.Minute

	remindEvery = 10 * time.Minute
	SelfSubject = "Offline (self-reported)"
)

// Engine holds the rules and the day's record. All methods are safe to call from several goroutines.
type Engine struct {
	mu         sync.Mutex
	S          *State
	Loc        *time.Location
	HB         HeartbeatSource
	Arch       Archive
	StudyFiles map[string]bool
	UIPorts    []int
	// Rand returns a number in [0, 1); it picks the offline check times. Tests may replace it.
	Rand func() float64

	cls      Classifier
	have     bool
	lastMono time.Duration
	lastWall time.Time
	prevMono time.Duration // the tick before this one
	offset   time.Duration
	trusted  time.Time

	browser     *BrowserReport
	browserAt   time.Duration
	everBrowser bool
	focusedRep  *BrowserReport // the last report that had a focused window
	focusedAt   time.Duration

	startMono      time.Duration
	resumeMono     time.Duration
	chromeFrontAt  time.Duration
	lastFgChrome   bool
	staleCharged   bool
	staleChargedAt time.Duration
	extGrace       bool

	offFgOn    bool
	offFgKey   string
	offFgSince time.Duration

	unknownSince  time.Duration
	unknownOn     bool
	mismatchSince time.Duration
	mismatchOn    bool
	inAway        bool
	awayStart     time.Time
	awayMs        int64
	prompt        *AwayPrompt
	promptSeq     int64
	muted         map[string]bool
	lastNote      map[string]time.Time
	Recent        []rec
	lastAction    Action

	prevRecent []rec // the previous day's ring, so idle time just before the day start can still be corrected
	prevDay    string
	pending    map[string][]rec // gap time for the day that starts on this tick
	saveNow    bool
	startNotes []string

	fixedZone *time.Location
	fixedOff  int

	// Study Guard's own Chrome window (ours.go)
	appOpened   bool
	appOpenedAt time.Duration
	ourWins     map[uint64]bool
	fgOurs      bool // the window in front this tick is Study Guard's own
}

// NewEngine wraps a loaded state. An older saved state is migrated here, once.
func NewEngine(s *State, loc *time.Location, hb HeartbeatSource, arch Archive) *Engine {
	if loc == nil {
		loc = time.Local
	}
	s.Day.Fix()
	s.Settings.Active = s.Settings.Active.Normalize()
	e := &Engine{S: s, Loc: loc, HB: hb, Arch: arch, StudyFiles: map[string]bool{}, muted: map[string]bool{}, lastNote: map[string]time.Time{}, Rand: rand.Float64}
	e.migrate()
	e.rebuild()
	return e
}

func (e *Engine) rebuild() {
	e.cls = Classifier{S: e.S.Settings.Active, StudyFiles: e.StudyFiles, UIPorts: e.UIPorts}
}

// SetStudyFiles replaces the list of file names found in study folders.
func (e *Engine) SetStudyFiles(files map[string]bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.StudyFiles = files
	e.rebuild()
}

// SetUIPorts tells the classifier which local ports are ours.
func (e *Engine) SetUIPorts(p []int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.UIPorts = p
	e.rebuild()
}

func (e *Engine) set() Settings { return e.S.Settings.Active }

// watchOnly: nothing is blocked until the first day that starts at least 20 hours after counting began,
// unless "start blocking now" was pressed.
func (e *Engine) watchOnly() bool {
	if e.S.EnforceEarly {
		return false
	}
	if e.S.Day.Day == e.S.InstallDay {
		return true
	}
	if e.S.InstalledAt.IsZero() {
		return false
	}
	return DayStart(e.S.Day.Day, e.set().DayStartHour, e.zone()).Before(e.S.InstalledAt.Add(20 * time.Hour))
}

// Trusted is the current trusted wall time.
func (e *Engine) Trusted() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.trusted
}

// zone is the time zone of the current study day: a zone change waits until the next day starts.
func (e *Engine) zone() *time.Location {
	if e.S.ZoneDay == "" || e.S.ZoneDay != e.S.Day.Day {
		return e.Loc
	}
	t := e.trusted
	if t.IsZero() {
		t = e.S.LastTrusted
	}
	if _, off := t.In(e.Loc).Zone(); off == e.S.ZoneOffset {
		return e.Loc
	}
	if e.fixedZone == nil || e.fixedOff != e.S.ZoneOffset {
		e.fixedZone, e.fixedOff = time.FixedZone(fmt.Sprintf("UTC%+.1f", float64(e.S.ZoneOffset)/3600), e.S.ZoneOffset), e.S.ZoneOffset
	}
	return e.fixedZone
}

func (e *Engine) freezeZone(day string, now time.Time) {
	_, off := now.In(e.Loc).Zone()
	e.S.ZoneDay, e.S.ZoneOffset = day, off
}

func (e *Engine) dayKey(t time.Time) string { return DayKey(t, e.set().DayStartHour, e.zone()) }

// ---------- ticking ----------

// Tick processes one observation. Call it about once a second.
func (e *Engine) Tick(o Obs) Action {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.saveNow = false

	var delta, stall time.Duration
	fresh := false
	if !e.have {
		e.have, fresh = true, true
		e.startMono, e.prevMono = o.Mono, o.Mono
		e.offset = e.anchorOffset(o)
	} else {
		e.prevMono = e.lastMono
		dm := o.Mono - e.lastMono
		dw := o.Wall.Sub(e.lastWall)
		if dm < 0 {
			dm = 0
		}
		switch {
		case o.Resumed:
			e.resumeMono = o.Mono // asleep: not counted
		case dm > StallMax:
			// Frozen or asleep without a resume signal (Modern Standby): not counted anywhere.
		default:
			if diff := dw - dm; diff > clockSlack || diff < -clockSlack {
				// Someone changed the clock: keep counting with the clock as it was.
				e.offset -= diff
				e.S.Day.ClockChanges++
				e.event("clock changed by %s", roundDur(diff))
			}
			if dm > gapThreshold {
				stall = dm // our own loop stalled
			} else {
				delta = dm
			}
		}
	}
	e.lastMono, e.lastWall = o.Mono, o.Wall
	now := o.Wall.Add(e.offset)
	if !e.S.LastTrusted.IsZero() && now.Before(e.S.LastTrusted) {
		// The clock is behind the last moment we saw: never go back in time.
		e.offset += e.S.LastTrusted.Sub(now)
		now = e.S.LastTrusted
	}
	prev := e.S.LastTrusted
	e.trusted = now
	if e.S.InstalledAt.IsZero() {
		e.S.InstalledAt = now
	}
	if e.S.ZoneDay == "" {
		e.freezeZone(e.S.Day.Day, now)
	}
	for _, n := range e.startNotes {
		e.event("%s", n)
	}
	e.startNotes = nil

	if fresh && !prev.IsZero() && now.Sub(prev) > gapThreshold {
		e.handleGap(prev, now)
	}
	if stall > 0 && !o.Locked {
		e.bookFault(e.S.Day.Day, e.S.Day.Day, now.Add(-stall), now)
	}
	e.rollDay(now)
	if fresh {
		e.restoreOffUsed(now)
	}
	e.S.LastTrusted = now
	if o.BootID != "" {
		e.S.ClockBoot, e.S.ClockTickMs = o.BootID, o.SinceBoot.Milliseconds()
	}
	e.S.ClockOffsetMs = e.offset.Milliseconds()

	a := e.step(o, now, delta)
	a.SaveNow = e.saveNow
	e.lastAction = a
	return a
}

// roundDur writes a clock change for the record: "6 min back", "2h 00m forward".
func roundDur(d time.Duration) string {
	if d < 0 {
		return FmtDur(-d) + " back"
	}
	return FmtDur(d) + " forward"
}

func (e *Engine) event(f string, args ...any) {
	msg := fmt.Sprintf(f, args...)
	ts := clockAt(e.trusted, e.zone())
	ev := ts + " " + msg
	if len(e.S.Day.Events) < 500 {
		e.S.Day.Events = append(e.S.Day.Events, ev)
	}
}

// rollDay starts a new study day when the clock passes the day start.
func (e *Engine) rollDay(now time.Time) {
	day := e.dayKey(now)
	if day <= e.S.Day.Day { // never go back to an older day
		return
	}
	e.prevRecent = append([]rec(nil), e.Recent...)
	e.prevDay = e.S.Day.Day
	e.commitAll()
	old := e.S.Day
	old.GoalMin = e.set().StudyGoalMin
	old.LimitMin = e.effLimitMin()
	if e.Arch != nil {
		_ = e.Arch.SaveDay(old)
	}
	e.S.Day = NewDay(day)
	e.S.Settings = Roll(e.S.Settings, day)
	e.freezeZone(day, now)
	e.rebuild()
	e.prompt = nil
	e.inAway = false
	e.awayMs = 0
	for _, r := range e.pending[day] {
		e.addRec(r)
	}
	e.pending = nil
}

// step sorts this second and decides what to enforce.
func (e *Engine) step(o Obs, now time.Time, delta time.Duration) Action {
	s := e.set()
	d := &e.S.Day
	a := Action{Day: d.Day}
	ms := delta.Milliseconds()
	media, selfStudy, studyVideo := false, false, false
	e.fgOurs = e.ourChromeWindow(o)
	ours := isOursAt(o.Fg.Exe, o.Fg.Path) || e.fgOurs
	e.extGrace = false
	chromeNow := !o.Locked && strings.EqualFold(o.Fg.Exe, ChromeExe)
	if chromeNow && !e.lastFgChrome {
		e.chromeFrontAt = o.Mono
	}
	e.lastFgChrome = chromeNow

	var b Bucket
	var v Verdict

	// Using another program while the offline timer runs pauses the timer: that time is sorted as usual.
	if e.S.Offline.Active && !e.S.Offline.Paused && !o.Locked && o.IdleFor < time.Minute && !ours && o.Fg.Exe != "" {
		e.S.Offline.Paused = true
		e.event("offline study paused: you used %s", o.Fg.Exe)
		a.Notes = append(a.Notes, Note{Key: "offline-paused", Title: "Offline study paused", Text: "You started using the laptop, so the offline timer paused. Resume it from Study Guard."})
	}
	offlineCounts := e.S.Offline.Active && !(e.S.Offline.Paused && o.IdleFor < time.Minute && !ours)
	switch {
	case o.Locked:
		b, v = BOff, Verdict{Label: "Locked or asleep"}
	case offlineCounts:
		if mv, isMedia := e.offTaskMedia(o); isMedia {
			b, v, media = BOffTask, mv, true
			break
		}
		off := e.S.Offline
		switch {
		case off.Paused:
			b, v = BAway, Verdict{Label: "Offline study paused", Why: "you paused offline study, or used the laptop while it ran"}
			a.Overlay = "offline"
		case !off.NextCheck.IsZero() && now.After(off.NextCheck.Add(OfflineGrace)):
			e.S.Offline = Offline{}
			e.event("offline study stopped: no answer to the check")
			a.Notes = append(a.Notes, Note{Key: "offline-stop", Title: "Offline study stopped", Text: "There was no answer to the check, so the timer stopped."})
			b, v = BAway, Verdict{Label: "Away", Why: "the offline check wasn't answered"}
		case e.offlineCheckWaiting(now):
			b, v = BAway, Verdict{Label: "Offline study: waiting for your check", Why: "waiting for your answer to the offline check"}
			a.Overlay = "offline-check"
			if !off.CheckShown {
				e.S.Offline.CheckShown = true
				a.Notes = append(a.Notes, Note{Key: "offline-check", Title: "Still studying " + off.Subject + "?",
					Text: fmt.Sprintf("Answer in Study Guard by %s, or the offline timer stops.", clockAt(off.NextCheck.Add(OfflineGrace), e.zone()))})
			}
		default:
			b, v = BStudy, Verdict{Cat: CatStudy, Label: "Offline study", Subject: off.Subject, Why: "offline study you started (your report)"}
			selfStudy = true
			a.Overlay = "offline"
		}
	}

	fgV, fgIsChrome := Verdict{}, false
	if b == "" {
		fgV, fgIsChrome = e.classifyFg(o, now)
		mv, isMedia := e.offTaskMedia(o)
		studyMedia := e.studyMediaPlaying(o, fgIsChrome) && o.IdleFor < StudyVideoMax
		switch {
		case isMedia:
			b, v, media = BOffTask, mv, true
			if (fgV.Cat == CatStudy || fgV.Cat == CatEssential) && !d.Flags["offtask-sound"] {
				d.Flags["offtask-sound"] = true
				a.Notes = append(a.Notes, Note{Key: "offtask-sound", Title: "Sound counts as off-task",
					Text: fmt.Sprintf("Sound from %s counts as off-task, even with study in front. Pause it to keep your off-task minutes.", DisplayLabel(strings.TrimPrefix(mv.Label, "Playing: ")))})
			}
		case o.IdleFor >= time.Duration(s.IdleMin)*time.Minute && !studyMedia:
			b, v = BAway, Verdict{Label: "Away", Why: e.awayWhy()}
		default:
			v = fgV
			switch fgV.Cat {
			case CatStudy:
				b = BStudy
				if fgV.CapMin > 0 && fgV.RuleID != "" && d.RuleMs[fgV.RuleID] >= int64(fgV.CapMin)*60000 {
					b = BOffTask
					v.Why = fmt.Sprintf("past the %d-minute limit for %s", fgV.CapMin, labelOr(fgV.Subject, DisplayLabel(fgV.Label)))
					v.Cat = CatOffTask
				}
				studyVideo = b == BStudy && studyMedia
			case CatEssential:
				b = BEssential
			default:
				b = BOffTask
			}
		}
		if studyMedia && o.IdleFor >= StudyVideoMax-5*time.Minute {
			a.Notes = append(a.Notes, e.every(now, "still-watching", 30*time.Minute, "Still watching?",
				"Press a key or move the mouse. Without any input the video stops counting as study in 5 minutes.")...)
		}
	}

	// Away bookkeeping: correct the last idle minutes, and offer "were you studying?" on return.
	if b == BAway && !e.inAway && !e.S.Offline.Active && !o.Locked {
		e.inAway = true
		from := now.Add(-o.IdleFor)
		// A study video kept the idle time as study: away starts when it stopped.
		for _, r := range e.Recent {
			if r.StudyMedia && r.End.After(from) {
				from = r.End
			}
		}
		e.awayStart = from
		e.awayMs = e.retroAway(from)
	} else if b != BAway && b != BOff && e.inAway {
		e.inAway = false
		dur := now.Sub(e.awayStart)
		if s.OfflineEnabled && dur >= awayPromptMin && dur <= awayPromptMax && e.awayMs > 0 {
			e.promptSeq++
			e.prompt = &AwayPrompt{ID: e.promptSeq, Ms: e.awayMs, Until: now.Add(AwayPromptWindow), Subject: e.subjectBefore(e.awayStart),
				day: d.Day, from: e.awayStart}
			a.Prompt = e.prompt
		}
		e.awayMs = 0
	} else if b == BOff && e.inAway {
		e.inAway = false
		e.awayMs = 0
	}
	if b == BAway && e.inAway {
		e.awayMs += ms
	}
	if e.prompt != nil && now.After(e.prompt.Until) {
		e.prompt = nil
	}

	if selfStudy && ms > 0 {
		e.S.Offline.CountedMs += ms
	}
	if b != BOff && ms > 0 {
		r := rec{Start: now.Add(-delta), End: now, Ms: ms, Bucket: b, Label: v.Label, Subject: v.Subject, Rule: v.RuleID, Why: v.Why,
			Media: media, StudyMedia: studyVideo, Self: selfStudy}
		if b == BStudy || b == BEssential || b == BOffTask {
			r.Kind, r.Name = v.Kind, v.Name
		}
		if v.LogTitle && b == BStudy {
			r.Title = e.titleOf(o)
		}
		e.addRec(r)
	}
	if b == BStudy && fgIsChrome && e.browser != nil {
		if t := e.focusedTab(); t != nil && !media {
			e.S.LastStudyURL, e.S.LastStudyTitle = t.URL, t.Title
		}
	}

	// Enforcement. An off-task window must stay in front BlockDebounce before it is covered, so a pop-up
	// that takes focus for a second never minimises anything.
	blocking, why := e.blocking(now)
	a.Bucket, a.Now = b, v
	fgOff := b == BOffTask && !media
	if fgOff {
		key := strings.ToLower(o.Fg.Exe) + "|" + strconv.FormatUint(o.Fg.Hwnd, 10)
		if !e.offFgOn || e.offFgKey != key {
			e.offFgOn, e.offFgKey, e.offFgSince = true, key, e.prevMono
		}
	} else {
		e.offFgOn = false
	}
	if fgOff && blocking && a.Overlay == "" && o.Mono-e.offFgSince >= BlockDebounce {
		if !fgIsChrome || e.browserStale(o) || e.mismatchOn {
			a.BlockFg, a.BlockReason, a.FgHwnd = true, why, o.Fg.Hwnd
			a.Overlay = "block"
		}
	}
	// Sound from off-task programs: mute while blocking, give it back afterwards.
	want := map[string]bool{}
	if blocking {
		// Keep what we muted muted until blocking ends, even if Windows stops listing it as making sound.
		for k := range e.muted {
			want[k] = true
		}
		for _, p := range o.Audio {
			if strings.EqualFold(p.Exe, ChromeExe) {
				continue
			}
			pv := e.cls.ClassifyAppAt(p.Exe, p.Path, p.Title)
			if pv.Cat == CatOffTask || pv.Cat == "" {
				want[p.Key] = true
			}
		}
	}
	for k := range want {
		if !e.muted[k] {
			a.Mute = append(a.Mute, k)
			e.muted[k] = true
		}
	}
	for k := range e.muted {
		if !want[k] {
			a.Unmute = append(a.Unmute, k)
			delete(e.muted, k)
		}
	}
	sort.Strings(a.Mute)
	sort.Strings(a.Unmute)

	a.Notes = append(a.Notes, e.notices(now, o, fgIsChrome)...)
	return a
}

// subjectBefore: the subject of the last study before t today, from the recent records ("" when there
// was none, it was self-reported, or it was only General).
func (e *Engine) subjectBefore(t time.Time) string {
	for i := len(e.Recent) - 1; i >= 0; i-- {
		r := e.Recent[i]
		if r.Bucket != BStudy || r.Start.After(t) || r.Self {
			continue
		}
		if r.Subject == "" || r.Subject == "General" || DayKey(r.Start, e.set().DayStartHour, e.Loc) != e.S.Day.Day {
			return ""
		}
		return r.Subject
	}
	return ""
}

// offlineCheckWaiting: the offline timer's "still studying?" check is due and not answered yet (and the
// timer isn't paused, which holds the check).
func (e *Engine) offlineCheckWaiting(now time.Time) bool {
	off := e.S.Offline
	return off.Active && !off.Paused && !off.NextCheck.IsZero() && now.After(off.NextCheck) && !now.After(off.NextCheck.Add(OfflineGrace))
}

func labelOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (e *Engine) browserStale(o Obs) bool {
	return e.browser == nil || o.Mono-e.browserAt > extStale
}

// focusRep is the report that says which tab has focus. With two Chrome profiles reporting, the one
// without a focused window doesn't hide the other's focused tab for up to extStale.
func (e *Engine) focusRep() *BrowserReport {
	if e.browser == nil {
		return nil
	}
	if e.browser.FocusedWindow == 0 && e.focusedRep != nil && e.browserAt-e.focusedAt <= extStale {
		return e.focusedRep
	}
	return e.browser
}

// reportTabs: the tabs of the latest report, plus the focused report's if it's another one still fresh.
func (e *Engine) reportTabs() []Tab {
	if e.browser == nil {
		return nil
	}
	if fr := e.focusRep(); fr != nil && fr != e.browser {
		return append(append([]Tab(nil), e.browser.Tabs...), fr.Tabs...)
	}
	return e.browser.Tabs
}

// FocusedTabTitle: the title of the tab the extension last said is in front, and whether there is one.
func (e *Engine) FocusedTabTitle() (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.focusedTab(); t != nil {
		return t.Title, true
	}
	return "", false
}

func (e *Engine) focusedTab() *Tab {
	rep := e.focusRep()
	if rep == nil || rep.FocusedWindow == 0 {
		return nil
	}
	for i := range rep.Tabs {
		t := &rep.Tabs[i]
		if t.WindowID == rep.FocusedWindow && t.Active {
			return t
		}
	}
	return nil
}

// classifyFg sorts the window in front.
func (e *Engine) classifyFg(o Obs, now time.Time) (Verdict, bool) {
	exe := strings.ToLower(o.Fg.Exe)
	if exe == ChromeExe && e.fgOurs {
		e.unknownOn, e.mismatchOn = false, false
		return oursVerdict(), true
	}
	if exe == ChromeExe {
		e.unknownOn = false
		if e.browserStale(o) {
			e.mismatchOn = false
			from := e.chromeFrontAt
			if e.startMono > from {
				from = e.startMono
			}
			if e.resumeMono > from {
				from = e.resumeMono
			}
			if o.Mono-from < ChromeGrace && (!e.staleCharged || o.Mono-e.staleChargedAt >= chromeGraceAgain) {
				e.extGrace = true
				return Verdict{Cat: CatEssential, Label: "Chrome", Why: "waiting for the Study Guard extension (a few seconds)", Kind: ItemChrome, Name: ChromeItem}, true
			}
			e.staleCharged, e.staleChargedAt = true, o.Mono
			return Verdict{Cat: CatOffTask, Label: "Chrome", Why: "the Study Guard extension is not connected", Kind: ItemChrome, Name: ChromeItem}, true
		}
		t := e.focusedTab()
		matches := t != nil && !t.Incognito && ChromeTitleMatches(o.Fg.Title, t.Title)
		if t == nil || !matches {
			if !e.mismatchOn {
				e.mismatchOn, e.mismatchSince = true, o.Mono
			}
			if o.Mono-e.mismatchSince >= mismatchGrace || (t != nil && t.Incognito) {
				return Verdict{Cat: CatOffTask, Label: "Chrome", Why: "a Chrome window the extension can't see (Incognito or another profile)", Kind: ItemChrome, Name: ChromeItem}, true
			}
			if t == nil {
				return Verdict{Cat: CatEssential, Label: "Chrome", Why: "checking which Chrome tab is in front (a few seconds)", Kind: ItemChrome, Name: ChromeItem}, true
			}
		} else {
			e.mismatchOn = false
		}
		return e.cls.ClassifyURL(t.URL, t.Title), true
	}
	e.mismatchOn = false
	v := e.cls.ClassifyAppAt(o.Fg.Exe, o.Fg.Path, o.Fg.Title)
	if v.Cat == "" {
		if !e.unknownOn {
			e.unknownOn, e.unknownSince = true, o.Mono
		}
		if o.Mono-e.unknownSince < unknownGrace {
			return Verdict{Cat: CatEssential, Label: "Unknown program", Why: "Windows didn't say which program this is (the first 2 min aren't charged)"}, false
		}
		return Verdict{Cat: CatOffTask, Label: "Unknown program", Why: "Windows didn't say which program this is"}, false
	}
	e.unknownOn = false
	return v, false
}

func isOurs(exe string) bool {
	x := strings.ToLower(exe)
	return x == "studyguard.exe" || x == "sgsvc.exe"
}

// isOursAt: our own program, run from where Windows programs live (a renamed copy elsewhere isn't ours).
func isOursAt(exe, path string) bool { return isOurs(exe) && systemPathOK(path) }

// offTaskMedia: is off-task sound or video playing anywhere?
func (e *Engine) offTaskMedia(o Obs) (Verdict, bool) {
	if !e.browserStale(o) {
		for _, t := range e.reportTabs() {
			if t.Incognito {
				continue
			}
			if (t.Audible && !t.Muted) || (t.VideoPlaying && t.Visible) {
				v := e.cls.ClassifyURL(t.URL, t.Title)
				if v.Cat == CatOffTask || e.overCap(v) {
					v.Cat = CatOffTask
					v.Label = "Playing: " + v.Label
					if v.Why == "" || e.overCap(v) {
						v.Why = "off-task sound or video"
					}
					return v, true
				}
			}
		}
	}
	for _, p := range o.Audio {
		if strings.EqualFold(p.Exe, ChromeExe) || e.muted[p.Key] {
			continue
		}
		v := e.cls.ClassifyAppAt(p.Exe, p.Path, p.Title)
		if v.Cat == CatOffTask {
			v.Label = "Playing: " + v.Label
			v.Why = "off-task sound"
			return v, true
		}
	}
	return Verdict{}, false
}

func (e *Engine) overCap(v Verdict) bool {
	return v.Cat == CatStudy && v.CapMin > 0 && v.RuleID != "" && e.S.Day.RuleMs[v.RuleID] >= int64(v.CapMin)*60000
}

// studyMediaPlaying: a study video plays, visible, in the focused tab, so no typing is fine.
// Sound alone (an artifact reading aloud, music) doesn't count: only a video he can see.
func (e *Engine) studyMediaPlaying(o Obs, fgIsChrome bool) bool {
	if !fgIsChrome || e.browserStale(o) {
		return false
	}
	t := e.focusedTab()
	if t == nil || !t.VideoPlaying || !t.Visible {
		return false
	}
	return e.cls.ClassifyURL(t.URL, t.Title).Cat == CatStudy
}

// titleOf is the title study time is logged under: the focused tab's, else the window's.
func (e *Engine) titleOf(o Obs) string {
	title := o.Fg.Title
	url := ""
	if t := e.focusedTab(); t != nil {
		title, url = t.Title, t.URL
	}
	title = strings.TrimSpace(title)
	if loadingTitle(title, url) {
		return "" // Chrome shows the address as the title while the page loads: no page title yet
	}
	return title
}

// loadingTitle: a "title" that is only the tab's address (or an address at all), as Chrome shows it for the
// few seconds before the page's own title arrives. Logging it would make a second row for the same page.
func loadingTitle(title, url string) bool {
	if title == "" {
		return false
	}
	bare := func(s string) string {
		s = strings.TrimSpace(strings.ToLower(s))
		for _, p := range []string{"https://", "http://"} {
			s = strings.TrimPrefix(s, p)
		}
		s = strings.TrimPrefix(s, "www.")
		return strings.TrimRight(s, "/")
	}
	t := bare(title)
	if url != "" && (t == bare(url) || strings.HasPrefix(bare(url), t) && strings.Contains(t, "/")) {
		return true
	}
	// No spaces, a dot in the first part and a slash or scheme: an address, not a title.
	low := strings.ToLower(title)
	if !strings.ContainsAny(title, " \t") && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		(strings.Contains(title, "/") && strings.Contains(strings.SplitN(title, "/", 2)[0], "."))) {
		return true
	}
	return false
}

// bookTitle adds ms (negative to take it back) to a page title in the day's title log. A title whose time
// falls to zero leaves the log, so titles never add up to more than their site.
func bookTitle(d *DayState, label, title string, ms int64) {
	if title == "" || ms == 0 {
		return
	}
	for i := range d.Titles {
		if d.Titles[i].Title == title && d.Titles[i].Label == label {
			if d.Titles[i].Ms += ms; d.Titles[i].Ms <= 0 {
				d.Titles = append(d.Titles[:i], d.Titles[i+1:]...)
			}
			return
		}
	}
	if ms > 0 && len(d.Titles) < 300 {
		d.Titles = append(d.Titles, TitleLog{Label: label, Title: title, Ms: ms})
	}
}

// ---------- browser ----------

// Browser takes a report from the extension and returns what to do with each tab.
func (e *Engine) Browser(rep BrowserReport, mono time.Duration) []TabDecision {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.browser = &rep
	e.browserAt = mono
	e.everBrowser = true
	if rep.FocusedWindow != 0 {
		e.focusedRep, e.focusedAt = &rep, mono
	}
	now := e.trusted
	blocking, why := e.blocking(now)
	s := e.set()
	lim := int64(e.effLimitMin()) * 60000
	left := lim - e.S.Day.OffUsedMs()
	out := make([]TabDecision, 0, len(rep.Tabs))
	for _, t := range rep.Tabs {
		v := e.cls.ClassifyURL(t.URL, t.Title)
		d := TabDecision{ID: t.ID, Do: "ok", Cat: v.Cat, Subject: v.Subject}
		if v.Kind == ItemSite && v.Name != "" && !t.Incognito {
			d.CanMarkStudy = e.canMarkStudy(v.Name)
		}
		off := v.Cat == CatOffTask || e.overCap(v) || t.Incognito
		if off {
			d.Cat = CatOffTask
			reason := v.Why
			if e.overCap(v) {
				reason = fmt.Sprintf("past the %d-minute limit for %s", v.CapMin, labelOr(v.Subject, DisplayLabel(v.Label)))
			}
			d.Reason = reason
			switch {
			case blocking:
				d.Do, d.Text = "block", blockText(why)
			case e.watchOnly():
				d.Do, d.Text = "strip", fmt.Sprintf("Off-task (watch-only today). %s used of %d min", fmtMin(e.S.Day.OffUsedMs()), e.effLimitMin())
			case e.passActive(now):
				d.Do, d.Text = "strip", fmt.Sprintf("Pass: %s left, ends %s", FmtCountdown(e.S.PassUntil.Sub(now)), clockAt(e.S.PassUntil, e.zone()))
			case s.Mode == ModeRemind && left <= 0:
				d.Do, d.Text = "strip", remindOverText(FloorMin(e.S.Day.OffUsedMs())-e.effLimitMin())
			default:
				d.Do, d.Text = "strip", fmt.Sprintf("Off-task: %s left today", FmtMin(int64(LeftMin(e.effLimitMin(), e.S.Day.OffUsedMs()))*60000))
			}
		}
		out = append(out, d)
	}
	return out
}

// remindOverText words the limit passed in remind mode, where nothing is blocked (amber, never red):
// "4 min over your off-task limit · nothing is blocked", or "Off-task limit reached · nothing is blocked".
func remindOverText(overMin int) string {
	if overMin <= 0 {
		return "Off-task limit reached · nothing is blocked"
	}
	return FmtMin(int64(overMin)*60000) + " over your off-task limit · nothing is blocked"
}

func blockText(why string) string {
	switch why {
	case "focus":
		return "You're in a focus block"
	case "night":
		return "Night lock is on"
	}
	return "Off-task time is used up for today"
}
