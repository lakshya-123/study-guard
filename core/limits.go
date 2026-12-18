package core

import (
	"fmt"
	"time"
)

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
	return s.NightEnabled && InWindow(MinuteOfDay(now, e.zone()), s.NightStartMin, s.NightEndMin)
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

// every returns a note unless the same key was shown less than `gap` ago.
func (e *Engine) every(now time.Time, key string, gap time.Duration, title, text string) []Note {
	if t, ok := e.lastNote[key]; ok && now.Sub(t) < gap && !now.Before(t) {
		return nil
	}
	e.lastNote[key] = now
	return []Note{{Key: key, Title: title, Text: text}}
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
		out = append(out, e.every(now, key, gap, title, text)...)
	}
	if lim >= 15*60000 && used >= lim-10*60000 && used < lim {
		once("left10", "10 minutes of off-task time left", fmt.Sprintf("After that, off-task sites and apps are blocked until %s.", clockStrFull(s.DayStartHour*60)))
	}
	if lim > 0 && used >= lim {
		if s.Mode == ModeBlock && !e.watchOnly() {
			once("used", "Off-task time is used up", "Off-task sites and apps are blocked until the day resets.")
		} else if s.Mode == ModeRemind && o.IdleFor < time.Minute && e.lastAction.Bucket == BOffTask {
			every("remind", remindEvery, "You're past your off-task limit", fmt.Sprintf("%s off-task today. Time to get back to study.", fmtMin(used)))
		}
	}
	if fgIsChrome && e.browserStale(o) && !e.extGrace && !e.fgOurs {
		if e.everBrowser {
			every("ext", 10*time.Minute, "Chrome extension not connected", "Chrome time counts as off-task until the Study Guard extension is back on. Open Study Guard's Help to repair it.")
		} else {
			every("ext-first", 30*time.Minute, "Connect the Chrome extension", "Open Study Guard and follow the Chrome step. Until then Chrome counts as off-task.")
		}
	}
	if s.StudyGoalMin > 0 && d.Ms[BStudy] >= int64(s.StudyGoalMin)*60000 {
		once("goal", "Study goal reached", fmt.Sprintf("%s of study today. Well done.", fmtMin(d.Ms[BStudy])))
	}
	// Pace nudges at 1 PM and 6 PM.
	mod := MinuteOfDay(now, e.zone())
	for _, h := range []int{13, 18} {
		key := fmt.Sprintf("pace%d", h)
		if mod >= h*60 && mod < h*60+30 && !d.Flags[key] {
			p := e.pace(now)
			d.Flags[key] = true
			if p.ProjectedMin < s.StudyGoalMin && s.StudyGoalMin > 0 && d.Ms[BStudy] < int64(s.StudyGoalMin)*60000 {
				out = append(out, Note{Key: key, Title: "Behind your study goal", Text: p.Text})
			}
		}
	}
	return out
}

// FloorMin is the one rounding rule for every number shown: whole minutes, rounded down (never overstate
// study), never below 0.
func FloorMin(ms int64) int {
	if ms <= 0 {
		return 0
	}
	return int(ms / 60000)
}

// LeftMin is what is left of a limit in minutes: the limit minus the used minutes as shown, never below 0.
func LeftMin(limitMin int, usedMs int64) int {
	if l := limitMin - FloorMin(usedMs); l > 0 {
		return l
	}
	return 0
}

// FmtMin writes milliseconds the one way the screens do: "45 min", "4h 59m", "0 min" (floored).
func FmtMin(ms int64) string {
	m := FloorMin(ms)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

// FmtDur writes a duration for the record: FmtMin, or "less than a minute" for a short one.
func FmtDur(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d < time.Minute {
		return "less than a minute"
	}
	return FmtMin(d.Milliseconds())
}

func fmtMin(ms int64) string { return FmtMin(ms) }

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

// clockStrFull always shows the minutes: "4:00 AM".
func clockStrFull(min int) string {
	min = ((min % (24 * 60)) + 24*60) % (24 * 60)
	h, m := min/60, min%60
	ap := "AM"
	if h >= 12 {
		ap = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%d:%02d %s", h12, m, ap)
}

// clockAt is a moment as a clock time in loc: "3:30 PM".
func clockAt(t time.Time, loc *time.Location) string { return clockStrFull(MinuteOfDay(t, loc)) }

// Pace is the study pace for today.
type Pace struct {
	ProjectedMin   int  `json:"projectedMin"`
	NeedPerHourMin int  `json:"needPerHourMin"`
	LeftMin        int  `json:"leftMin"`
	Reachable      bool `json:"reachable"` // the goal can still be reached today
	BestMin        int  `json:"bestMin"`   // study by the end of the day if every remaining minute is study
	AimMin         int  `json:"aimMin"`    // a realistic target when the goal is out of reach
	// Text is the pace line in plain words, honest when the goal is out of reach.
	Text string `json:"text"`
}

func (e *Engine) pace(now time.Time) Pace {
	s := e.set()
	study := int64(FloorMin(e.S.Day.Ms[BStudy]))
	start := DayStart(e.S.Day.Day, s.DayStartHour, e.zone())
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
	p := Pace{ProjectedMin: int(proj), LeftMin: int(left), BestMin: int(study) + int(left), Reachable: true}
	goal := s.StudyGoalMin
	rem := float64(goal) - float64(study)
	if rem > 0 {
		need := int(rem)
		if left >= 60 {
			need = int(rem / (left / 60))
		}
		if rem > left {
			p.Reachable = false
		}
		if need > 60 {
			need = 60
		}
		p.NeedPerHourMin = need
	}
	if p.ProjectedMin > p.BestMin {
		p.ProjectedMin = p.BestMin
	}
	endTxt := clockStr(s.DayEndMin)
	switch {
	case goal <= 0:
		p.Text = fmt.Sprintf("%s studied today.", fmtMin(study*60000))
	case rem <= 0:
		p.Text = fmt.Sprintf("Goal reached: %s studied.", fmtMin(study*60000))
	case !p.Reachable:
		aim := int(study) + int(left*3/4)
		aim -= aim % 15
		if aim < int(study) {
			aim = int(study)
		}
		p.AimMin = aim
		p.Text = fmt.Sprintf("%s studied. Your goal of %s can't be reached today: the best possible by %s is %s. Aim for %s.",
			fmtMin(study*60000), fmtMin(int64(goal)*60000), endTxt, fmtMin(int64(p.BestMin)*60000), fmtMin(int64(aim)*60000))
	case p.ProjectedMin >= goal:
		p.Text = fmt.Sprintf("%s studied. On pace for your goal by %s.", fmtMin(study*60000), endTxt)
	default:
		p.Text = fmt.Sprintf("%s studied. At this pace: %s by %s. You need %d min of study per remaining hour.",
			fmtMin(study*60000), fmtMin(int64(p.ProjectedMin)*60000), endTxt, p.NeedPerHourMin)
	}
	return p
}
