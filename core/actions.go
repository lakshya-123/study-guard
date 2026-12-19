package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Errors shown to the person as they are.
var (
	ErrNoPasses     = errors.New("No passes left today.")
	ErrPassNotAsked = errors.New("Start the pass first, then wait for the timer.")
	ErrPassWait     = errors.New("The wait isn't over yet.")
	ErrSentence     = errors.New("The sentence doesn't match. Type it exactly as shown.")
	ErrPassFocus    = errors.New("Passes don't work during a focus block.")
	ErrPassNeeded   = errors.New("Nothing is blocked right now, so you don't need a pass.")
	ErrFocusOn      = errors.New("A focus block is already running.")
	ErrOfflineOff   = errors.New("Offline study is turned off in settings.")
	ErrOfflineOn    = errors.New("Offline study is already running.")
	ErrOfflineNone  = errors.New("Offline study isn't running.")
	ErrPromptGone   = errors.New("That question has expired.")
	ErrNoDay        = errors.New("That day isn't saved.")
)

// PassSentence is what has to be typed for a pass.
func (e *Engine) PassSentence() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return passSentence(e.set())
}

func passSentence(s Settings) string {
	return fmt.Sprintf("I am choosing distraction over %s", s.ExamName)
}

func normSentence(x string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(x) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

// RequestPass starts the wait. It returns when the sentence can be typed.
func (e *Engine) RequestPass() (time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.trusted
	s := e.set()
	if e.focusActive(now) {
		return time.Time{}, ErrPassFocus
	}
	if e.S.Day.PassesUsed >= s.PassesPerDay {
		return time.Time{}, ErrNoPasses
	}
	if on, _ := e.blocking(now); !on {
		return time.Time{}, ErrPassNeeded
	}
	// Asking again keeps the earlier start, so the wait can't be reset to game anything, and isn't made longer.
	if e.S.PassAsked.IsZero() || now.Sub(e.S.PassAsked) > 10*time.Minute || e.S.PassAsked.After(now) {
		e.S.PassAsked = now
	}
	return e.S.PassAsked.Add(time.Duration(s.PassWaitSec) * time.Second), nil
}

// ConfirmPass checks the wait and the sentence, then opens a pass.
func (e *Engine) ConfirmPass(sentence string) (time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.trusted
	s := e.set()
	if e.focusActive(now) {
		return time.Time{}, ErrPassFocus
	}
	if e.S.Day.PassesUsed >= s.PassesPerDay {
		return time.Time{}, ErrNoPasses
	}
	if e.S.PassAsked.IsZero() || now.Sub(e.S.PassAsked) > 10*time.Minute {
		return time.Time{}, ErrPassNotAsked
	}
	if now.Before(e.S.PassAsked.Add(time.Duration(s.PassWaitSec) * time.Second)) {
		return time.Time{}, ErrPassWait
	}
	if normSentence(sentence) != normSentence(passSentence(s)) {
		return time.Time{}, ErrSentence
	}
	e.S.Day.PassesUsed++
	e.S.PassAsked = time.Time{}
	e.S.PassLen = s.PassMin
	e.S.PassUntil = now.Add(time.Duration(s.PassMin) * time.Minute)
	e.event("pass %d of %d used", e.S.Day.PassesUsed, s.PassesPerDay)
	return e.S.PassUntil, nil
}

// StartFocus starts a focus block. It can't be stopped early.
func (e *Engine) StartFocus(min int) (time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.trusted
	if e.focusActive(now) {
		return time.Time{}, ErrFocusOn
	}
	if min <= 0 {
		min = e.set().FocusMin
	}
	if min < 10 {
		min = 10
	}
	if min > 180 {
		min = 180
	}
	e.S.FocusLen = min
	e.S.FocusUntil = now.Add(time.Duration(min) * time.Minute)
	// A focus block ends any pass at once.
	e.S.PassUntil = time.Time{}
	e.event("focus block of %d min started", min)
	return e.S.FocusUntil, nil
}

// StartOffline starts the book-and-notebook timer.
func (e *Engine) StartOffline(subject string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.set().OfflineEnabled {
		return ErrOfflineOff
	}
	if e.S.Offline.Active {
		return ErrOfflineOn
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		subject = "General"
	}
	if len(subject) > 40 {
		subject = subject[:40]
	}
	now := e.trusted
	e.S.Offline = Offline{Active: true, Subject: subject, Started: now, NextCheck: e.nextCheck(now)}
	e.event("offline study started: %s", subject)
	return nil
}

// nextCheck: the offline timer's next "still studying?" check, at a random time 45-75 minutes on,
// so it can't be answered on a schedule.
func (e *Engine) nextCheck(now time.Time) time.Time {
	f := 0.5
	if e.Rand != nil {
		f = e.Rand()
	}
	if f < 0 || f >= 1 {
		f = 0.5
	}
	return now.Add(OfflineCheckMin + time.Duration(f*float64(OfflineCheckMax-OfflineCheckMin)))
}

// ConfirmOffline answers the check.
func (e *Engine) ConfirmOffline() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.S.Offline.Active {
		return ErrOfflineNone
	}
	e.S.Offline.NextCheck = e.nextCheck(e.trusted)
	e.S.Offline.Paused = false
	e.S.Offline.CheckShown = false
	return nil
}

// PauseOffline pauses or resumes the timer.
func (e *Engine) PauseOffline(pause bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.S.Offline.Active {
		return ErrOfflineNone
	}
	e.S.Offline.Paused = pause
	if !pause {
		e.S.Offline.NextCheck = e.nextCheck(e.trusted)
		e.S.Offline.CheckShown = false
	}
	return nil
}

// StopOffline ends the timer.
func (e *Engine) StopOffline() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.S.Offline.Active {
		return ErrOfflineNone
	}
	e.S.Offline = Offline{}
	e.event("offline study stopped")
	return nil
}

// MaxSubjectLen: the most characters a subject typed in by hand may have.
const MaxSubjectLen = 40

// ErrSubjectLong: a typed subject is too long (shown as it is).
var ErrSubjectLong = fmt.Errorf("Keep the subject to %d characters or fewer.", MaxSubjectLen)

// knownSubjects: the subjects the screens offer (the keyword subjects and "General").
func (e *Engine) knownSubjects() []string {
	out := []string{"General"}
	for k := range e.set().Keywords {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// cleanSubject checks a subject sent with "Yes, I was studying": one of the known subjects (in its own
// spelling, whatever the case sent), or free text of at most MaxSubjectLen characters with no control
// characters. "" stays "" (no subject chosen).
func cleanSubject(s string, known []string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", nil
	}
	for _, k := range known {
		if strings.EqualFold(k, s) {
			return k, nil
		}
	}
	for _, c := range s {
		if unicode.IsControl(c) || c == utf8.RuneError {
			return "", errors.New("The subject has a character Study Guard can't keep.")
		}
	}
	if utf8.RuneCountInString(s) > MaxSubjectLen {
		return "", ErrSubjectLong
	}
	return s, nil
}

// AnswerAway answers "were you studying?". A yes counts that time as self-reported study.
func (e *Engine) AnswerAway(id int64, yes bool) error { return e.AnswerAwaySubject(id, yes, "") }

// AnswerAwaySubject is AnswerAway with the subject studied (with a yes; ignored with a no). The time is
// recorded under that subject, as offline study's is; without one it is "Offline (self-reported)".
func (e *Engine) AnswerAwaySubject(id int64, yes bool, subject string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	sub := SelfSubject
	if yes {
		s, err := cleanSubject(subject, e.knownSubjects())
		if err != nil {
			return err
		}
		if s != "" {
			sub = s
		}
	}
	p := e.prompt
	if p == nil || p.ID != id || e.trusted.After(p.Until) || p.day != e.S.Day.Day {
		return ErrPromptGone
	}
	e.prompt = nil
	if !yes {
		return nil
	}
	left := p.Ms
	out := make([]rec, 0, len(e.Recent)+1)
	for i := range e.Recent {
		r := e.Recent[i]
		if left <= 0 || r.Bucket != BAway || r.End.Before(p.from) || r.Self {
			out = append(out, r)
			continue
		}
		take := r.Ms
		if take > left {
			take = left
		}
		e.book(r, -1)
		if take < r.Ms {
			// keep the rest as away, before the part that turns into study (in the record too)
			rest := r
			rest.Ms = r.Ms - take
			if span := r.End.Sub(r.Start); span > 0 {
				rest.End = r.Start.Add(time.Duration(float64(span) * float64(rest.Ms) / float64(r.Ms)))
				r.Start = rest.End
			}
			e.book(rest, 1)
			out = append(out, rest)
			r.Ms = take
		}
		r.Bucket, r.Label, r.Subject, r.Self, r.Why = BStudy, SelfSubject, sub, true, "you said you were studying while away"
		r.Kind, r.Name, r.Title = "", "", ""
		e.book(r, 1)
		out = append(out, r)
		left -= take
	}
	e.Recent = out
	if sub != SelfSubject {
		e.event("away time counted as offline study (your report, %s): %s", sub, FmtDur(time.Duration(p.Ms-left)*time.Millisecond))
	} else {
		e.event("away time counted as offline study (your report): %s", FmtDur(time.Duration(p.Ms-left)*time.Millisecond))
	}
	return nil
}

// EnforceNow ends the watch-only first day early.
func (e *Engine) EnforceNow() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.S.EnforceEarly = true
	e.event("blocking started early")
}

// EditSettings applies a change: stricter now, looser from tomorrow (everything at once on the first day).
func (e *Engine) EditSettings(n Settings) SettingsState {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.S.Settings = Edit(e.S.Settings, n, e.S.Day.Day, e.watchOnly())
	e.rebuild()
	return e.S.Settings
}

// ChosenSettings: the settings as chosen (tomorrow's, if a change waits; else today's).
func (e *Engine) ChosenSettings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.S.Settings.Chosen()
}

// CancelPending drops choices waiting for tomorrow.
func (e *Engine) CancelPending() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.S.Settings.Pending, e.S.Settings.PendingFromDay = nil, ""
}

// ---------- snapshot for the screens ----------

// Item is one line in a top list.
type Item struct {
	Label string `json:"label"`
	Ms    int64  `json:"ms"`
	// Display is Label as shown (DisplayLabel), on the study and off-task top lists.
	Display string `json:"display,omitempty"`
}

// Snapshot is what the dashboard shows.
type Snapshot struct {
	Now          time.Time        `json:"now"`
	Day          string           `json:"day"`
	Ms           map[Bucket]int64 `json:"ms"`
	OffUsedMs    int64            `json:"offUsedMs"`
	LimitMin     int              `json:"limitMin"`
	GoalMin      int              `json:"goalMin"`
	Subjects     []Item           `json:"subjects"`
	StudyTop     []Item           `json:"studyTop"`
	OffTop       []Item           `json:"offTop"`
	SelfMs       int64            `json:"selfMs"`
	PassesUsed   int              `json:"passesUsed"`
	PassesPerDay int              `json:"passesPerDay"`
	PassUntil    *time.Time       `json:"passUntil,omitempty"`
	PassReadyAt  *time.Time       `json:"passReadyAt,omitempty"`
	FocusUntil   *time.Time       `json:"focusUntil,omitempty"`
	Offline      *Offline         `json:"offline,omitempty"`
	Blocking     bool             `json:"blocking"`
	BlockReason  string           `json:"blockReason,omitempty"`
	WatchOnly    bool             `json:"watchOnly"`
	Mode         string           `json:"mode"`
	Current      Action           `json:"current"`
	Pace         Pace             `json:"pace"`
	ExtConnected bool             `json:"extConnected"`
	ExtEverSeen  bool             `json:"extEverSeen"`
	Prompt       *AwayPrompt      `json:"prompt,omitempty"`
	Timeline     []Segment        `json:"timeline"`
	Titles       []TitleLog       `json:"titles"`
	Events       []string         `json:"events"`
	ClockChanges int              `json:"clockChanges"`
	Settings     Settings         `json:"settings"`
	Pending      *Settings        `json:"pending,omitempty"`
	PendingFrom  string           `json:"pendingFrom,omitempty"`
	Sentence     string           `json:"sentence"`
	RuleMs       map[string]int64 `json:"ruleMs"`
	// FaultMs: time Study Guard lost by its own fault today and didn't count (up to 15 min).
	FaultMs int64 `json:"faultMs"`
	// Marked: sites and apps marked "This is study" today; MarksLeft: how many more may be marked.
	Marked    []string `json:"marked"`
	MarksLeft int      `json:"marksLeft"`

	// The numbers the screens show as they are, each floored to whole minutes the one way (FloorMin).
	StudyMin   int `json:"studyMin"`   // study today; the week view's bar for today is the same number
	OffUsedMin int `json:"offUsedMin"` // off-task plus untracked today
	OffLeftMin int `json:"offLeftMin"` // max(0, limitMin - offUsedMin)
	// PassLeftSec: whole seconds left on the open pass (0 when none).
	PassLeftSec int `json:"passLeftSec"`
	// OfflineElapsedSec: offline study counted since the timer started (pauses and checks not included);
	// 0 when offline study isn't running.
	OfflineElapsedSec int `json:"offlineElapsedSec"`
	// OfflineAnswerBy: while the offline check waits, the time by which it must be answered.
	OfflineAnswerBy *time.Time `json:"offlineAnswerBy,omitempty"`
	// NoStudyMark: sites ("youtube.com") and programs ("vlc.exe", and its label "vlc") seen today for which
	// "This is study" must not be offered (an off-task rule covers them, or they already count as study).
	NoStudyMark []string `json:"noStudyMark"`
}

func top(m map[string]int64, n int) []Item {
	out := make([]Item, 0, len(m))
	for k, v := range m {
		if v > 0 {
			out = append(out, Item{Label: k, Ms: v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ms != out[j].Ms {
			return out[i].Ms > out[j].Ms
		}
		return out[i].Label < out[j].Label
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// shown fills each item's Display.
func shown(items []Item) []Item {
	for i := range items {
		items[i].Display = DisplayLabel(items[i].Label)
	}
	return items
}

// withDisplay fills Display on segments handed to the API.
func withDisplay(segs []Segment) []Segment {
	for i := range segs {
		if segs[i].Label != "" {
			segs[i].Display = DisplayLabel(segs[i].Label)
		}
		segs[i].Why = CanonWhy(segs[i].Why)
	}
	return segs
}

// forAPI adds the shown names to a day handed to the API (a copy).
func forAPI(d DayState) DayState {
	d.Segments = withDisplay(append([]Segment(nil), d.Segments...))
	d.Names = map[string]string{}
	for _, m := range []map[string]int64{d.StudyTop, d.OffTop} {
		for k := range m {
			d.Names[k] = DisplayLabel(k)
		}
	}
	return d
}

func tp(t time.Time) *time.Time { return &t }

// Snap returns the dashboard data. mono is the agent's monotonic clock now.
func (e *Engine) Snap(mono time.Duration) Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.trusted
	s := e.set()
	d := e.S.Day
	blocking, why := e.blocking(now)
	sn := Snapshot{
		Now: now, Day: d.Day, Ms: map[Bucket]int64{}, OffUsedMs: d.OffUsedMs(), LimitMin: e.effLimitMin(), GoalMin: s.StudyGoalMin,
		Subjects: top(d.SubjectMs, 0), StudyTop: shown(top(d.StudyTop, 8)), OffTop: shown(top(d.OffTop, 8)), SelfMs: d.SelfMs,
		PassesUsed: d.PassesUsed, PassesPerDay: s.PassesPerDay, Blocking: blocking, BlockReason: why, WatchOnly: e.watchOnly(),
		Mode: s.Mode, Current: e.lastAction, Pace: e.pace(now), ExtConnected: e.browser != nil && mono-e.browserAt <= extStale,
		ExtEverSeen: e.everBrowser, Prompt: e.prompt, Titles: append([]TitleLog(nil), d.Titles...), ClockChanges: d.ClockChanges,
		Settings: s, Pending: e.S.Settings.Pending, PendingFrom: e.S.Settings.PendingFromDay, Sentence: passSentence(s),
		RuleMs: map[string]int64{}, FaultMs: d.FaultMs, Marked: append([]string{}, d.Marked...), MarksLeft: e.marksLeft(),
	}
	for k, v := range d.Ms {
		sn.Ms[k] = v
	}
	for k, v := range d.RuleMs {
		sn.RuleMs[k] = v
	}
	if e.passActive(now) {
		sn.PassUntil = tp(e.S.PassUntil)
	}
	if !e.S.PassAsked.IsZero() && now.Sub(e.S.PassAsked) <= 10*time.Minute {
		sn.PassReadyAt = tp(e.S.PassAsked.Add(time.Duration(s.PassWaitSec) * time.Second))
	}
	if e.focusActive(now) {
		sn.FocusUntil = tp(e.S.FocusUntil)
	}
	if e.S.Offline.Active {
		o := e.S.Offline
		sn.Offline = &o
		sn.OfflineElapsedSec = int(o.CountedMs / 1000)
		if e.offlineCheckWaiting(now) {
			sn.OfflineAnswerBy = tp(o.NextCheck.Add(OfflineGrace))
		}
	}
	sn.StudyMin, sn.OffUsedMin, sn.OffLeftMin = FloorMin(d.Ms[BStudy]), FloorMin(d.OffUsedMs()), LeftMin(sn.LimitMin, d.OffUsedMs())
	if sn.PassUntil != nil {
		sn.PassLeftSec = int(sn.PassUntil.Sub(now) / time.Second)
	}
	sn.NoStudyMark = e.noStudyMark()
	tl := append([]Segment(nil), d.Segments...)
	for _, r := range e.Recent {
		sg := r.segment()
		if n := len(tl); n > 0 && tl[n-1].Bucket == sg.Bucket && tl[n-1].Label == sg.Label && tl[n-1].Subject == sg.Subject && sg.Start.Sub(tl[n-1].End) <= 3*time.Second {
			tl[n-1].End = sg.End
			tl[n-1].Ms += sg.Ms
			continue
		}
		tl = append(tl, sg)
	}
	sn.Timeline = withDisplay(tl)
	if sn.Current.Now.Label != "" {
		sn.Current.Now.Display = DisplayLabel(sn.Current.Now.Label)
	}
	ev := d.Events
	if len(ev) > 50 {
		ev = ev[len(ev)-50:]
	}
	sn.Events = append([]string(nil), ev...)
	return sn
}

// DaySummary is one past day for the week screen.
type DaySummary struct {
	Day      string           `json:"day"`
	Ms       map[Bucket]int64 `json:"ms"`
	GoalMin  int              `json:"goalMin"`
	LimitMin int              `json:"limitMin"`
	Subjects []Item           `json:"subjects"`
	SelfMs   int64            `json:"selfMs"`
	Passes   int              `json:"passes"`
	Saved    bool             `json:"saved"`
	// StudyMin is the day's bar: study only, floored (today: the same number as Snapshot.StudyMin).
	StudyMin int `json:"studyMin"`
	// OffUsedMin: off-task plus untracked, floored. GoalMet: StudyMin reached the day's goal.
	OffUsedMin int  `json:"offUsedMin"`
	GoalMet    bool `json:"goalMet"`
}

// Week returns the last n days, oldest first, today included.
func (e *Engine) Week(n int) []DaySummary {
	e.mu.Lock()
	today := e.S.Day.Clone()
	today.GoalMin = e.set().StudyGoalMin
	today.LimitMin = e.effLimitMin()
	arch := e.Arch
	e.mu.Unlock()
	out := make([]DaySummary, 0, n)
	day := today.Day
	for i := 0; i < n; i++ {
		var d DayState
		ok := false
		if i == 0 {
			d, ok = today, true
		} else if arch != nil {
			d, ok = arch.LoadDay(day)
		}
		sum := DaySummary{Day: day, Ms: map[Bucket]int64{}, Saved: ok}
		if ok {
			d.Fix()
			for k, v := range d.Ms {
				sum.Ms[k] = v
			}
			sum.GoalMin, sum.LimitMin, sum.Subjects, sum.SelfMs, sum.Passes = d.GoalMin, d.LimitMin, top(d.SubjectMs, 0), d.SelfMs, d.PassesUsed
			sum.StudyMin, sum.OffUsedMin = FloorMin(d.Ms[BStudy]), FloorMin(d.OffUsedMs())
			sum.GoalMet = d.GoalMin > 0 && sum.StudyMin >= d.GoalMin
		}
		out = append(out, sum)
		day = prevDay(day)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func prevDay(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, -1).Format("2006-01-02")
}

// PastDay returns a saved day for the accuracy check.
func (e *Engine) PastDay(day string) (DayState, error) {
	e.mu.Lock()
	if day == e.S.Day.Day {
		// Today's record runs up to the last tick: the last hour (still open to idle correction) included.
		d := e.S.Day.Clone()
		d.Segments = e.recordSegments()
		e.mu.Unlock()
		return forAPI(d), nil
	}
	arch := e.Arch
	e.mu.Unlock()
	if arch == nil {
		return DayState{}, ErrNoDay
	}
	d, ok := arch.LoadDay(day)
	if !ok {
		return DayState{}, ErrNoDay
	}
	d.Fix()
	return forAPI(d), nil
}

// StateCopy returns a deep-enough copy of the state for saving, with the recent ring folded in.
func (e *Engine) StateCopy() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := *e.S
	d := st.Day
	// copy maps and slices so saving doesn't race with ticking
	cp := NewDay(d.Day)
	for k, v := range d.Ms {
		cp.Ms[k] = v
	}
	for _, pair := range []struct{ dst, src map[string]int64 }{{cp.SubjectMs, d.SubjectMs}, {cp.RuleMs, d.RuleMs}, {cp.StudyTop, d.StudyTop}, {cp.OffTop, d.OffTop}} {
		for k, v := range pair.src {
			pair.dst[k] = v
		}
	}
	for k, v := range d.Reasons {
		cp.Reasons[k] = v
	}
	for k, v := range d.Flags {
		cp.Flags[k] = v
	}
	cp.SelfMs, cp.PassesUsed, cp.ClockChanges, cp.GoalMin, cp.LimitMin = d.SelfMs, d.PassesUsed, d.ClockChanges, d.GoalMin, d.LimitMin
	cp.FaultMs = d.FaultMs
	for k, v := range d.Items {
		cp.Items[k] = v
	}
	cp.Marked = append([]string{}, d.Marked...)
	cp.Segments = e.recordSegments()
	cp.Titles = append([]TitleLog(nil), d.Titles...)
	cp.Events = append([]string(nil), d.Events...)
	st.Day = cp
	if st.Settings.Pending != nil {
		p := *st.Settings.Pending
		st.Settings.Pending = &p
	}
	return st
}

// Note adds a line to today's record of events.
func (e *Engine) Note(msg string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.event("%s", msg)
}
