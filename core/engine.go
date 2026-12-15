package core

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Window is the window in front, as Windows reports it.
type Window struct {
	Exe   string `json:"exe"`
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
	day   string
	from  time.Time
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
}

// TabDecision tells the extension what to do with one tab.
type TabDecision struct {
	ID      int      `json:"id"`
	Do      string   `json:"do"` // ok, strip, block
	Text    string   `json:"text,omitempty"`
	Cat     Category `json:"cat"`
	Subject string   `json:"subject,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// HeartbeatSource returns the watchdog service's heartbeat times in (from, to].
type HeartbeatSource func(from, to time.Time) []time.Time

// Archive keeps finished days.
type Archive interface {
	SaveDay(DayState) error
	LoadDay(day string) (DayState, bool)
}

// rec is a recent stretch, kept for an hour so idle time can be corrected afterwards.
type rec struct {
	Start   time.Time `json:"s"`
	End     time.Time `json:"e"`
	Ms      int64     `json:"ms"`
	Bucket  Bucket    `json:"b"`
	Label   string    `json:"l"`
	Subject string    `json:"sub"`
	Rule    string    `json:"r"`
	Why     string    `json:"w"`
	Media   bool      `json:"m"`
	Self    bool      `json:"self"`
}

const (
	HeartbeatEvery   = 10 * time.Second
	gapThreshold     = 5 * time.Second
	clockSlack       = 3 * time.Second
	ringKeep         = 60 * time.Minute
	extStale         = 5 * time.Second
	unknownGrace     = 2 * time.Minute
	mismatchGrace    = 4 * time.Second
	awayPromptMin    = 5 * time.Minute
	awayPromptMax    = 45 * time.Minute
	awayPromptWindow = 60 * time.Second
	offlineCheck     = 60 * time.Minute
	offlineGrace     = 10 * time.Minute
	remindEvery      = 10 * time.Minute
	SelfSubject      = "Offline (self-reported)"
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

	cls         Classifier
	have        bool
	lastMono    time.Duration
	lastWall    time.Time
	offset      time.Duration
	trusted     time.Time
	browser     *BrowserReport
	browserAt   time.Duration
	everBrowser bool

	unknownSince     time.Duration
	unknownOn        bool
	mismatchSince    time.Duration
	mismatchOn       bool
	inAway           bool
	awayStart        time.Time
	awayMs           int64
	prompt           *AwayPrompt
	promptSeq        int64
	muted            map[string]bool
	lastNote         map[string]time.Time
	Recent           []rec
	lastAction       Action
	pendingUntracked []rec
	pendingDay       string
}

// NewEngine wraps a loaded state.
func NewEngine(s *State, loc *time.Location, hb HeartbeatSource, arch Archive) *Engine {
	if loc == nil {
		loc = time.Local
	}
	s.Day.Fix()
	s.Settings.Active = s.Settings.Active.Normalize()
	e := &Engine{S: s, Loc: loc, HB: hb, Arch: arch, StudyFiles: map[string]bool{}, muted: map[string]bool{}, lastNote: map[string]time.Time{}}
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

// WatchOnly: on the install day nothing is blocked unless "start blocking now" was pressed.
func (e *Engine) watchOnly() bool { return e.S.Day.Day == e.S.InstallDay && !e.S.EnforceEarly }

// Trusted is the current trusted wall time.
func (e *Engine) Trusted() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.trusted
}

func (e *Engine) dayKey(t time.Time) string { return DayKey(t, e.set().DayStartHour, e.Loc) }

// ---------- ticking ----------

// Tick processes one observation. Call it about once a second.
func (e *Engine) Tick(o Obs) Action {
	e.mu.Lock()
	defer e.mu.Unlock()

	var delta time.Duration
	gap := false
	if !e.have {
		e.have = true
		e.offset = 0
		gap = true
	} else {
		dm := o.Mono - e.lastMono
		dw := o.Wall.Sub(e.lastWall)
		if dm < 0 {
			dm = 0
		}
		if o.Resumed || dm > gapThreshold {
			gap = true
		} else {
			if diff := dw - dm; diff > clockSlack || diff < -clockSlack {
				// Someone changed the clock: keep counting with the clock as it was.
				e.offset -= diff
				e.S.Day.ClockChanges++
				e.event("clock changed by %s", roundDur(diff))
			}
			delta = dm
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

	if gap && !prev.IsZero() && now.Sub(prev) > gapThreshold {
		e.handleGap(prev, now)
	}
	e.rollDay(now)
	e.S.LastTrusted = now

	a := e.step(o, now, delta)
	e.lastAction = a
	return a
}

func roundDur(d time.Duration) string {
	if d < 0 {
		return "-" + (-d).Round(time.Second).String()
	}
	return d.Round(time.Second).String()
}

func (e *Engine) event(f string, args ...any) {
	msg := fmt.Sprintf(f, args...)
	ts := e.trusted.In(e.Loc).Format("15:04")
	ev := ts + " " + msg
	if len(e.S.Day.Events) < 500 {
		e.S.Day.Events = append(e.S.Day.Events, ev)
	}
}

// handleGap books the time the agent was not running. Where the watchdog service was alive, it was untracked.
func (e *Engine) handleGap(from, to time.Time) {
	if e.HB == nil {
		return
	}
	beats := e.HB(from, to)
	if len(beats) == 0 {
		return
	}
	sort.Slice(beats, func(i, j int) bool { return beats[i].Before(beats[j]) })
	var total time.Duration
	byDay := map[string]int64{}
	var first, last time.Time
	for _, b := range beats {
		if !b.After(from) || b.After(to) {
			continue
		}
		if first.IsZero() {
			first = b
		}
		last = b
		ms := HeartbeatEvery.Milliseconds()
		if total+HeartbeatEvery > to.Sub(from) {
			ms = (to.Sub(from) - total).Milliseconds()
		}
		if ms <= 0 {
			break
		}
		total += time.Duration(ms) * time.Millisecond
		byDay[e.dayKey(b)] += ms
	}
	if total == 0 {
		return
	}
	start := first.Add(-HeartbeatEvery)
	if start.Before(from) {
		start = from
	}
	end := last
	for day, ms := range byDay {
		if day == e.S.Day.Day {
			e.addRec(rec{Start: start, End: end, Ms: ms, Bucket: BUntracked, Label: "Study Guard was not running", Why: "untracked counts as off-task"})
			continue
		}
		if e.Arch != nil {
			if d, ok := e.Arch.LoadDay(day); ok {
				d.Fix()
				d.Ms[BUntracked] += ms
				d.Segments = append(d.Segments, Segment{Start: start, End: end, Bucket: BUntracked, Label: "Study Guard was not running"})
				_ = e.Arch.SaveDay(d)
			} else if day > e.S.Day.Day {
				// belongs to a day not started yet: it will be started by rollDay right after; keep for it
				e.pendingUntracked = append(e.pendingUntracked, rec{Start: start, End: end, Ms: ms, Bucket: BUntracked, Label: "Study Guard was not running"})
				e.pendingDay = day
			} else {
				d := NewDay(day)
				d.Ms[BUntracked] += ms
				d.Segments = append(d.Segments, Segment{Start: start, End: end, Bucket: BUntracked, Label: "Study Guard was not running"})
				_ = e.Arch.SaveDay(d)
			}
		}
	}
	e.event("Study Guard was not running for %s while the laptop was on", time.Duration(total).Round(time.Second))
}

// rollDay starts a new study day when the clock passes the day start.
func (e *Engine) rollDay(now time.Time) {
	day := e.dayKey(now)
	if day <= e.S.Day.Day { // never go back to an older day
		return
	}
	e.commitAll()
	old := e.S.Day
	old.GoalMin = e.set().StudyGoalMin
	old.LimitMin = e.effLimitMin()
	if e.Arch != nil {
		_ = e.Arch.SaveDay(old)
	}
	e.S.Day = NewDay(day)
	e.S.Settings = Roll(e.S.Settings, day)
	e.rebuild()
	e.prompt = nil
	e.inAway = false
	e.awayMs = 0
	if e.pendingDay == day {
		for _, r := range e.pendingUntracked {
			e.addRec(r)
		}
	}
	e.pendingUntracked, e.pendingDay = nil, ""
}

// step sorts this second and decides what to enforce.
func (e *Engine) step(o Obs, now time.Time, delta time.Duration) Action {
	s := e.set()
	a := Action{Day: e.S.Day.Day}
	ms := delta.Milliseconds()
	media := false
	selfStudy := false

	var b Bucket
	var v Verdict

	// Using another program while the offline timer runs pauses the timer: that time is sorted as usual.
	if e.S.Offline.Active && !e.S.Offline.Paused && !o.Locked && o.IdleFor < time.Minute && !isOurs(o.Fg.Exe) && o.Fg.Exe != "" {
		e.S.Offline.Paused = true
		e.event("offline study paused: you used %s", o.Fg.Exe)
		a.Notes = append(a.Notes, Note{Key: "offline-paused", Title: "Offline study paused", Text: "You started using the laptop, so the offline timer paused. Resume it from Study Guard."})
	}
	offlineCounts := e.S.Offline.Active && !(e.S.Offline.Paused && o.IdleFor < time.Minute && !isOurs(o.Fg.Exe))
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
			b, v = BAway, Verdict{Label: "Offline study paused"}
			a.Overlay = "offline"
		case !off.NextCheck.IsZero() && now.After(off.NextCheck.Add(offlineGrace)):
			e.S.Offline = Offline{}
			e.event("offline study stopped: no answer to the hourly check")
			a.Notes = append(a.Notes, Note{Key: "offline-stop", Title: "Offline study stopped", Text: "There was no answer to the hourly check, so the timer stopped."})
			b, v = BAway, Verdict{Label: "Away"}
		case !off.NextCheck.IsZero() && now.After(off.NextCheck):
			b, v = BAway, Verdict{Label: "Offline study: waiting for your check"}
			a.Overlay = "offline-check"
		default:
			b, v = BStudy, Verdict{Cat: CatStudy, Label: "Offline study", Subject: off.Subject}
			selfStudy = true
			a.Overlay = "offline"
		}
	}

	fgV, fgIsChrome := Verdict{}, false
	if b == "" {
		fgV, fgIsChrome = e.classifyFg(o, now)
		mv, isMedia := e.offTaskMedia(o)
		studyMedia := e.studyMediaPlaying(o, fgIsChrome)
		switch {
		case isMedia:
			b, v, media = BOffTask, mv, true
		case o.IdleFor >= time.Duration(s.IdleMin)*time.Minute && !studyMedia:
			b, v = BAway, Verdict{Label: "Away"}
		default:
			v = fgV
			switch fgV.Cat {
			case CatStudy:
				b = BStudy
				if fgV.CapMin > 0 && fgV.RuleID != "" && e.S.Day.RuleMs[fgV.RuleID] >= int64(fgV.CapMin)*60000 {
					b = BOffTask
					v.Why = fmt.Sprintf("past the %d-minute limit for %s", fgV.CapMin, labelOr(fgV.Subject, fgV.Label))
					v.Cat = CatOffTask
				}
			case CatEssential:
				b = BEssential
			default:
				b = BOffTask
			}
		}
	}

	// Away bookkeeping: correct the last idle minutes, and offer "were you studying?" on return.
	if b == BAway && !e.inAway && !e.S.Offline.Active && !o.Locked {
		e.inAway = true
		e.awayStart = now.Add(-o.IdleFor)
		e.awayMs = e.retroAway(e.awayStart)
	} else if b != BAway && b != BOff && e.inAway {
		e.inAway = false
		dur := now.Sub(e.awayStart)
		if s.OfflineEnabled && dur >= awayPromptMin && dur <= awayPromptMax && e.awayMs > 0 {
			e.promptSeq++
			e.prompt = &AwayPrompt{ID: e.promptSeq, Ms: e.awayMs, Until: now.Add(awayPromptWindow), day: e.S.Day.Day, from: e.awayStart}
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

	if b != BOff && ms > 0 {
		e.addRec(rec{Start: now.Add(-delta), End: now, Ms: ms, Bucket: b, Label: v.Label, Subject: v.Subject, Rule: v.RuleID, Why: v.Why, Media: media, Self: selfStudy})
		if v.LogTitle && b == BStudy {
			e.logTitle(v.Label, o, ms)
		}
	}
	if b == BStudy && fgIsChrome && e.browser != nil {
		if t := e.focusedTab(); t != nil && !media {
			e.S.LastStudyURL = t.URL
		}
	}

	// Enforcement.
	blocking, why := e.blocking(now)
	a.Bucket, a.Now = b, v
	if b == BOffTask && !media && blocking && a.Overlay == "" {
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
			pv := e.cls.ClassifyApp(p.Exe, p.Title)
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

func labelOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (e *Engine) browserStale(o Obs) bool {
	return e.browser == nil || o.Mono-e.browserAt > extStale
}

func (e *Engine) focusedTab() *Tab {
	if e.browser == nil || e.browser.FocusedWindow == 0 {
		return nil
	}
	for i := range e.browser.Tabs {
		t := &e.browser.Tabs[i]
		if t.WindowID == e.browser.FocusedWindow && t.Active {
			return t
		}
	}
	return nil
}

// classifyFg sorts the window in front.
func (e *Engine) classifyFg(o Obs, now time.Time) (Verdict, bool) {
	exe := strings.ToLower(o.Fg.Exe)
	if exe == ChromeExe {
		e.unknownOn = false
		if e.browserStale(o) {
			e.mismatchOn = false
			return Verdict{Cat: CatOffTask, Label: "Chrome", Why: "the Study Guard extension is not connected"}, true
		}
		t := e.focusedTab()
		matches := t != nil && (t.Incognito == false) && ChromeTitleMatches(o.Fg.Title, t.Title)
		if t == nil || !matches {
			if !e.mismatchOn {
				e.mismatchOn, e.mismatchSince = true, o.Mono
			}
			if o.Mono-e.mismatchSince >= mismatchGrace || (t != nil && t.Incognito) {
				return Verdict{Cat: CatOffTask, Label: "Chrome", Why: "a Chrome window the extension can't see (Incognito or another profile)"}, true
			}
			if t == nil {
				return Verdict{Cat: CatEssential, Label: "Chrome"}, true
			}
		} else {
			e.mismatchOn = false
		}
		return e.cls.ClassifyURL(t.URL, t.Title), true
	}
	e.mismatchOn = false
	v := e.cls.ClassifyApp(o.Fg.Exe, o.Fg.Title)
	if v.Cat == "" {
		if !e.unknownOn {
			e.unknownOn, e.unknownSince = true, o.Mono
		}
		if o.Mono-e.unknownSince < unknownGrace {
			return Verdict{Cat: CatEssential, Label: "Unknown program"}, false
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

// offTaskMedia: is off-task sound or video playing anywhere?
func (e *Engine) offTaskMedia(o Obs) (Verdict, bool) {
	if !e.browserStale(o) {
		for _, t := range e.browser.Tabs {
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
		v := e.cls.ClassifyApp(p.Exe, p.Title)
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

// studyMediaPlaying: a study video or lecture plays in the focused tab, so no typing is fine.
func (e *Engine) studyMediaPlaying(o Obs, fgIsChrome bool) bool {
	if !fgIsChrome || e.browserStale(o) {
		return false
	}
	t := e.focusedTab()
	if t == nil || !(t.Audible || t.VideoPlaying) {
		return false
	}
	return e.cls.ClassifyURL(t.URL, t.Title).Cat == CatStudy
}

func (e *Engine) logTitle(label string, o Obs, ms int64) {
	title := o.Fg.Title
	if t := e.focusedTab(); t != nil {
		title = t.Title
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	for i := range e.S.Day.Titles {
		if e.S.Day.Titles[i].Title == title && e.S.Day.Titles[i].Label == label {
			e.S.Day.Titles[i].Ms += ms
			return
		}
	}
	if len(e.S.Day.Titles) < 300 {
		e.S.Day.Titles = append(e.S.Day.Titles, TitleLog{Label: label, Title: title, Ms: ms})
	}
}

// ---------- records ----------

func (e *Engine) book(r rec, sign int64) {
	d := &e.S.Day
	m := r.Ms * sign
	d.Ms[r.Bucket] += m
	switch r.Bucket {
	case BStudy:
		if r.Subject != "" {
			d.SubjectMs[r.Subject] += m
		}
		if r.Rule != "" {
			d.RuleMs[r.Rule] += m
		}
		d.StudyTop[r.Label] += m
		if r.Self {
			d.SelfMs += m
		}
	case BOffTask:
		d.OffTop[r.Label] += m
		if r.Rule != "" {
			d.RuleMs[r.Rule] += m
		}
	}
	for _, mp := range []map[string]int64{d.SubjectMs, d.RuleMs, d.StudyTop, d.OffTop} {
		for k, v := range mp {
			if v <= 0 {
				delete(mp, k)
			}
		}
	}
}

func (e *Engine) addRec(r rec) {
	if r.Ms <= 0 {
		return
	}
	// Capped study rules keep counting their minutes even when the time turns off-task.
	if r.Bucket == BOffTask && r.Rule != "" && !strings.Contains(r.Why, "limit") {
		r.Rule = ""
	}
	e.book(r, 1)
	n := len(e.Recent)
	if n > 0 {
		l := &e.Recent[n-1]
		if l.Bucket == r.Bucket && l.Label == r.Label && l.Subject == r.Subject && l.Rule == r.Rule && l.Media == r.Media && l.Self == r.Self && l.Why == r.Why && r.Start.Sub(l.End) <= 3*time.Second && !r.Start.Before(l.Start) {
			l.End, l.Ms = r.End, l.Ms+r.Ms
			e.commitOld()
			return
		}
	}
	e.Recent = append(e.Recent, r)
	e.commitOld()
}

func (e *Engine) commitOld() {
	if len(e.Recent) == 0 {
		return
	}
	cut := e.trusted.Add(-ringKeep)
	i := 0
	for i < len(e.Recent) && e.Recent[i].End.Before(cut) {
		e.commit(e.Recent[i])
		i++
	}
	if i > 0 {
		e.Recent = append(e.Recent[:0:0], e.Recent[i:]...)
	}
}

func (e *Engine) commitAll() {
	for _, r := range e.Recent {
		e.commit(r)
	}
	e.Recent = nil
}

func (e *Engine) commit(r rec) {
	segs := &e.S.Day.Segments
	sg := Segment{Start: r.Start, End: r.End, Bucket: r.Bucket, Label: r.Label, Subject: r.Subject, Why: r.Why, Self: r.Self}
	if n := len(*segs); n > 0 {
		l := &(*segs)[n-1]
		if l.Bucket == sg.Bucket && l.Label == sg.Label && l.Subject == sg.Subject && l.Self == sg.Self && sg.Start.Sub(l.End) <= 3*time.Second && !sg.Start.Before(l.Start) {
			l.End = sg.End
			return
		}
	}
	if len(*segs) < 20000 {
		*segs = append(*segs, sg)
	}
}

// retroAway moves time since `from` that was counted while you were already idle into "away".
func (e *Engine) retroAway(from time.Time) int64 {
	var moved int64
	out := make([]rec, 0, len(e.Recent)+2)
	for _, r := range e.Recent {
		if r.Media || r.Self || r.End.Before(from) || r.End.Equal(from) || !(r.Bucket == BStudy || r.Bucket == BEssential || r.Bucket == BOffTask) {
			out = append(out, r)
			continue
		}
		var keep rec
		hasKeep := false
		if r.Start.Before(from) {
			span := r.End.Sub(r.Start)
			after := r.End.Sub(from)
			msAfter := int64(float64(r.Ms) * float64(after) / float64(span))
			keep = r
			keep.End = from
			keep.Ms = r.Ms - msAfter
			hasKeep = true
			e.book(r, -1)
			e.book(keep, 1)
			r.Start = from
			r.Ms = msAfter
		} else {
			e.book(r, -1)
		}
		if hasKeep && keep.Ms > 0 {
			out = append(out, keep)
		}
		ar := rec{Start: r.Start, End: r.End, Ms: r.Ms, Bucket: BAway, Label: "Away"}
		if ar.Ms > 0 {
			e.book(ar, 1)
			moved += ar.Ms
			if n := len(out); n > 0 && out[n-1].Bucket == BAway && out[n-1].Label == "Away" && ar.Start.Sub(out[n-1].End) <= 3*time.Second {
				out[n-1].End = ar.End
				out[n-1].Ms += ar.Ms
			} else {
				out = append(out, ar)
			}
		}
	}
	e.Recent = out
	return moved
}

// ---------- rules on limits ----------

func (e *Engine) effLimitMin() int {
	s := e.set()
	if !s.EarnedEnabled {
		return s.LimitMin
	}
	hours := e.S.Day.Ms[BStudy] / 3600000
	l := s.EarnedBaseMin + int(hours)*s.EarnedPerHourMin
	if l > s.LimitMin {
		l = s.LimitMin
	}
	return l
}

func (e *Engine) passActive(now time.Time) bool {
	return !e.S.PassUntil.IsZero() && e.S.PassUntil.After(now) && e.S.PassUntil.Sub(now) <= time.Duration(maxI(e.S.PassLen, 1))*time.Minute
}

func (e *Engine) focusActive(now time.Time) bool {
	return !e.S.FocusUntil.IsZero() && e.S.FocusUntil.After(now) && e.S.FocusUntil.Sub(now) <= time.Duration(maxI(e.S.FocusLen, 1))*time.Minute
}

func (e *Engine) nightActive(now time.Time) bool {
	s := e.set()
	return s.NightEnabled && InWindow(MinuteOfDay(now, e.Loc), s.NightStartMin, s.NightEndMin)
}

// blocking: should off-task things be stopped right now? Also returns the reason to show.
func (e *Engine) blocking(now time.Time) (bool, string) {
	s := e.set()
	if e.watchOnly() || s.Mode != ModeBlock {
		return false, ""
	}
	// A focus block can't be skipped with a pass.
	if e.focusActive(now) {
		return true, "focus"
	}
	if e.passActive(now) {
		return false, ""
	}
	if e.nightActive(now) {
		return true, "night"
	}
	if e.S.Day.OffUsedMs() >= int64(e.effLimitMin())*60000 {
		return true, "limit"
	}
	return false, ""
}

// notices decides which one-time Windows notifications to show now.
func (e *Engine) notices(now time.Time, o Obs, fgIsChrome bool) []Note {
	var out []Note
	d := &e.S.Day
	s := e.set()
	lim := int64(e.effLimitMin()) * 60000
	used := d.OffUsedMs()
	once := func(key, title, text string) {
		if !d.Flags[key] {
			d.Flags[key] = true
			out = append(out, Note{Key: key, Title: title, Text: text})
		}
	}
	every := func(key string, gap time.Duration, title, text string) {
		if t, ok := e.lastNote[key]; !ok || now.Sub(t) >= gap {
			e.lastNote[key] = now
			out = append(out, Note{Key: key, Title: title, Text: text})
		}
	}
	if lim >= 15*60000 && used >= lim-10*60000 && used < lim {
		once("left10", "10 minutes of off-task time left", "After that, off-task sites and apps are blocked until 4 AM.")
	}
	if lim > 0 && used >= lim {
		if s.Mode == ModeBlock && !e.watchOnly() {
			once("used", "Off-task time is used up", "Off-task sites and apps are blocked until the day resets.")
		} else if s.Mode == ModeRemind && o.IdleFor < time.Minute && e.lastAction.Bucket == BOffTask {
			every("remind", remindEvery, "You're past your off-task limit", fmt.Sprintf("%s off-task today. Time to get back to study.", fmtMin(used)))
		}
	}
	if fgIsChrome && e.browserStale(o) && e.everBrowser {
		every("ext", 10*time.Minute, "Chrome extension not connected", "Chrome time counts as off-task until the Study Guard extension is back on.")
	} else if fgIsChrome && e.browserStale(o) && !e.everBrowser {
		every("ext-first", 30*time.Minute, "Connect the Chrome extension", "Open Study Guard and follow the Chrome step. Until then Chrome counts as off-task.")
	}
	// Pace nudges at 1 PM and 6 PM.
	mod := MinuteOfDay(now, e.Loc)
	for _, h := range []int{13, 18} {
		key := fmt.Sprintf("pace%d", h)
		if mod >= h*60 && mod < h*60+30 && !d.Flags[key] {
			p := e.pace(now)
			d.Flags[key] = true
			if p.ProjectedMin < s.StudyGoalMin && s.StudyGoalMin > 0 {
				out = append(out, Note{Key: key, Title: "Behind your study goal", Text: fmt.Sprintf("%s studied. At this pace you reach %s by %s. You need %d minutes per remaining hour.", fmtMin(d.Ms[BStudy]), fmtMin(int64(p.ProjectedMin)*60000), clockStr(s.DayEndMin), p.NeedPerHourMin)})
			}
		}
	}
	return out
}

func fmtMin(ms int64) string {
	m := ms / 60000
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

func clockStr(min int) string {
	h, m := min/60, min%60
	ap := "AM"
	if h >= 12 {
		ap = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	if m == 0 {
		return fmt.Sprintf("%d %s", h12, ap)
	}
	return fmt.Sprintf("%d:%02d %s", h12, m, ap)
}

// Pace is the study pace for today.
type Pace struct {
	ProjectedMin   int `json:"projectedMin"`
	NeedPerHourMin int `json:"needPerHourMin"`
	LeftMin        int `json:"leftMin"`
}

func (e *Engine) pace(now time.Time) Pace {
	s := e.set()
	study := e.S.Day.Ms[BStudy] / 60000
	start := DayStart(e.S.Day.Day, s.DayStartHour, e.Loc)
	first := start
	for _, sg := range e.S.Day.Segments {
		if sg.Bucket != BOff {
			first = sg.Start
			break
		}
	}
	if len(e.S.Day.Segments) == 0 && len(e.Recent) > 0 {
		first = e.Recent[0].Start
	}
	if first.Before(start) {
		first = start
	}
	end := start.Add(time.Duration(((s.DayEndMin-s.DayStartHour*60)+24*60)%(24*60)) * time.Minute)
	elapsed := now.Sub(first).Minutes()
	left := end.Sub(now).Minutes()
	if left < 0 {
		left = 0
	}
	proj := float64(study)
	if elapsed > 30 {
		proj += float64(study) / elapsed * left
	}
	need := 0
	if rem := float64(s.StudyGoalMin) - float64(study); rem > 0 {
		if left >= 60 {
			need = int(rem / (left / 60))
		} else {
			need = int(rem)
		}
		if need > 60 {
			need = 60
		}
	}
	return Pace{ProjectedMin: int(proj), NeedPerHourMin: need, LeftMin: int(left)}
}

// ---------- browser ----------

// Browser takes a report from the extension and returns what to do with each tab.
func (e *Engine) Browser(rep BrowserReport, mono time.Duration) []TabDecision {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.browser = &rep
	e.browserAt = mono
	e.everBrowser = true
	now := e.trusted
	blocking, why := e.blocking(now)
	s := e.set()
	lim := int64(e.effLimitMin()) * 60000
	left := lim - e.S.Day.OffUsedMs()
	out := make([]TabDecision, 0, len(rep.Tabs))
	for _, t := range rep.Tabs {
		v := e.cls.ClassifyURL(t.URL, t.Title)
		d := TabDecision{ID: t.ID, Do: "ok", Cat: v.Cat, Subject: v.Subject}
		off := v.Cat == CatOffTask || e.overCap(v) || t.Incognito
		if off {
			d.Cat = CatOffTask
			reason := v.Why
			if e.overCap(v) {
				reason = fmt.Sprintf("past the %d-minute limit for %s", v.CapMin, labelOr(v.Subject, v.Label))
			}
			d.Reason = reason
			switch {
			case blocking:
				d.Do, d.Text = "block", blockText(why)
			case e.watchOnly():
				d.Do, d.Text = "strip", fmt.Sprintf("Off-task (watch-only today). %s used of %d min", fmtMin(e.S.Day.OffUsedMs()), e.effLimitMin())
			case e.passActive(now):
				d.Do, d.Text = "strip", fmt.Sprintf("Pass: %s left", fmtDurShort(e.S.PassUntil.Sub(now)))
			case s.Mode == ModeRemind && left <= 0:
				d.Do, d.Text = "strip", fmt.Sprintf("Past your off-task limit: %s used", fmtMin(e.S.Day.OffUsedMs()))
			default:
				if left < 0 {
					left = 0
				}
				d.Do, d.Text = "strip", fmt.Sprintf("Off-task: %s left today", fmtMin(left))
			}
		}
		out = append(out, d)
	}
	return out
}

func fmtDurShort(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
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
