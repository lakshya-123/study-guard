package core

import (
	"sort"
	"time"
)

// anchorOffset runs on the first tick of a process. In the same Windows boot, the time Study Guard trusted
// carries on from the last tick by the time elapsed since then, so changing the clock (or keeping a change
// made while it ran) and restarting it gains nothing. It returns the clock offset to use.
func (e *Engine) anchorOffset(o Obs) time.Duration {
	s := e.S
	if o.BootID == "" || s.ClockBoot != o.BootID || s.LastTrusted.IsZero() {
		return 0 // another boot, or the agent can't tell: take the Windows clock as it is
	}
	since := o.SinceBoot.Milliseconds()
	if since < s.ClockTickMs {
		return 0
	}
	t := s.LastTrusted.Add(time.Duration(since-s.ClockTickMs) * time.Millisecond)
	off := t.Sub(o.Wall)
	if off <= clockSlack && off >= -clockSlack {
		return 0
	}
	if d := off - time.Duration(s.ClockOffsetMs)*time.Millisecond; d > clockSlack || d < -clockSlack {
		// The clock was changed while Study Guard wasn't running.
		e.trusted = t
		s.Day.ClockChanges++
		e.event("clock changed by %s while Study Guard was stopped", roundDur(-d))
	}
	return off
}

const (
	gapSkip   = iota // no usable session: not counted
	gapCharge        // Study Guard not running in a usable session: untracked
	gapFault         // Study Guard running but not counting (crash, hang): our fault, within the allowance
)

func gapClass(agent string) int {
	switch agent {
	case HBNone:
		return gapSkip
	case HBUp, HBHung:
		return gapFault
	}
	return gapCharge // HBDown, and old lines that don't say
}

// handleGap books the time between the last saved tick and this process's first tick from the watchdog
// service's heartbeats: untracked where Study Guard wasn't running, not counted (up to FaultAllowance a day)
// where it was running but stuck, and nothing where no session was usable.
func (e *Engine) handleGap(from, to time.Time) {
	if e.HB == nil {
		return
	}
	// Heartbeats carry the Windows clock; map them onto trusted time with the offset in force.
	off := e.offset
	raw := e.HB(from.Add(-off), to.Add(-off))
	beats := make([]Heartbeat, 0, len(raw))
	for _, b := range raw {
		b.T = b.T.Add(off)
		if b.T.After(from) && !b.T.After(to) {
			beats = append(beats, b)
		}
	}
	if len(beats) == 0 {
		return
	}
	sort.SliceStable(beats, func(i, j int) bool { return beats[i].T.Before(beats[j].T) })
	final := e.dayKey(to)
	type run struct {
		day        string
		cls        int
		start, end time.Time
	}
	var runs []run
	prevEnd := from
	for _, b := range beats {
		st := b.T.Add(-HeartbeatEvery)
		if st.Before(prevEnd) {
			st = prevEnd
		}
		prevEnd = b.T
		if !b.T.After(st) {
			continue
		}
		cls := gapClass(b.Agent)
		if cls == gapSkip {
			continue
		}
		day := e.dayKey(b.T)
		if n := len(runs); n > 0 && runs[n-1].day == day && runs[n-1].cls == cls && !st.After(runs[n-1].end) {
			runs[n-1].end = b.T
			continue
		}
		runs = append(runs, run{day: day, cls: cls, start: st, end: b.T})
	}
	var charged, fault time.Duration
	for _, r := range runs {
		if r.cls == gapFault {
			f := e.bookFault(r.day, final, r.start, r.end)
			fault += f
			charged += r.end.Sub(r.start) - f
			continue
		}
		e.bookTo(r.day, final, rec{Start: r.start, End: r.end, Ms: r.end.Sub(r.start).Milliseconds(), Bucket: BUntracked,
			Label: LabelNotTracked, Why: NotTrackedWhy + " while the laptop was in use, so this counts as off-task"})
		charged += r.end.Sub(r.start)
	}
	if charged > 0 {
		e.event("Not tracked for %s: Study Guard wasn't running while the laptop was in use. Counted as off-task.", FmtDur(charged))
	}
	if fault > 0 {
		e.event("Study Guard was off for %s by its own fault. Not charged.", FmtDur(fault))
	}
	if charged+fault > 0 {
		e.saveNow = true
	}
}

// The two kinds of gap have one name each, everywhere (round-3 rule):
//   - LabelWasOff: Study Guard's own fault (it stopped or stalled). Not charged, up to FaultAllowance a day.
//   - LabelNotTracked: Study Guard wasn't running (by the person's doing, or by its own fault past the
//     allowance). Charged against the off-task limit. One reason everywhere: "Study Guard wasn't running".
//
// legacyNotTracked is LabelNotTracked as records saved before round 4 have it.
const legacyNotTracked = "Not tracked: Study Guard couldn't see"

const (
	LabelWasOff     = "Study Guard was off"
	LabelNotTracked = "Not tracked: Study Guard wasn't running"
	// NotTrackedWhy is the one reason given for Not tracked time, in every Go text.
	NotTrackedWhy = "Study Guard wasn't running"
)

// bookFault books Study Guard's own lost time on `day`: not charged up to the day's FaultAllowance,
// not tracked (charged) beyond it. It returns the part that wasn't charged.
func (e *Engine) bookFault(day, final string, start, end time.Time) time.Duration {
	total := end.Sub(start)
	if total <= 0 {
		return 0
	}
	left := FaultAllowance - time.Duration(e.faultUsed(day, final))*time.Millisecond
	if left < 0 {
		left = 0
	}
	f := total
	if f > left {
		f = left
	}
	if f > 0 {
		e.bookTo(day, final, rec{Start: start, End: start.Add(f), Ms: f.Milliseconds(), Bucket: BOff, Fault: true, Label: LabelWasOff,
			Why: "Study Guard's own fault: not charged (up to 15 minutes a day)"})
	}
	if rest := total - f; rest > 0 {
		e.bookTo(day, final, rec{Start: start.Add(f), End: end, Ms: rest.Milliseconds(), Bucket: BUntracked, Label: LabelNotTracked,
			Why: NotTrackedWhy + " past the 15 minutes a day it may lose without charging, so this counts as off-task"})
	}
	return f
}

// faultUsed: our-fault time already not counted on `day`.
func (e *Engine) faultUsed(day, final string) int64 {
	switch {
	case day == e.S.Day.Day:
		return e.S.Day.FaultMs
	case day > e.S.Day.Day && day == final:
		var n int64
		for _, r := range e.pending[day] {
			if r.Fault {
				n += r.Ms
			}
		}
		return n
	case e.Arch != nil:
		if d, ok := e.Arch.LoadDay(day); ok {
			return d.FaultMs
		}
	}
	return 0
}

// bookTo adds a record to `day`: today, the day about to start (final), or a day in the archive.
func (e *Engine) bookTo(day, final string, r rec) {
	if r.Ms <= 0 {
		return
	}
	switch {
	case day == e.S.Day.Day:
		e.addRec(r)
	case day > e.S.Day.Day && day == final:
		if e.pending == nil {
			e.pending = map[string][]rec{}
		}
		e.pending[day] = append(e.pending[day], r)
	case e.Arch != nil:
		d, ok := e.Arch.LoadDay(day)
		if !ok {
			d = NewDay(day)
		}
		d.Fix()
		bookDay(&d, r, 1)
		d.Segments = append(d.Segments, r.segment())
		_ = e.Arch.SaveDay(d)
	}
}

// restoreOffUsed: on start, today's off-task time is raised to the highest copy the watchdog wrote into
// its heartbeats for today, so editing or deleting the saved record can't hand back used minutes.
// It only ever raises the number.
func (e *Engine) restoreOffUsed(now time.Time) {
	if e.HB == nil {
		return
	}
	day := e.S.Day.Day
	start := DayStart(day, e.set().DayStartHour, e.zone())
	if start.IsZero() || !now.After(start) {
		return
	}
	// The watchdog writes the Windows clock: widen the window by the offset and go by the day it names.
	pad := e.offset
	if pad < 0 {
		pad = -pad
	}
	pad += time.Minute
	best := -1
	for _, b := range e.HB(start.Add(-pad), now.Add(pad)) {
		if b.Day == day && b.OffSec > best {
			best = b.OffSec
		}
	}
	if best < 0 {
		return
	}
	want := int64(best) * 1000
	have := e.S.Day.OffUsedMs()
	if want <= have {
		return
	}
	e.addRec(rec{Start: now, End: now, Ms: want - have, Bucket: BUntracked, Label: "Off-task time from the watchdog's copy",
		Why: "the saved record had less off-task time than the watchdog's copy of today"})
	e.event("off-task time raised by %s to the watchdog's copy of today", FmtDur(time.Duration(want-have)*time.Millisecond))
	e.saveNow = true
}
