package core

import (
	"fmt"
	"strings"
	"time"
)

// ---------- records ----------

func (r rec) segment() Segment {
	return Segment{Start: r.Start, End: r.End, Bucket: r.Bucket, Label: r.Label, Subject: r.Subject, Why: CanonWhy(r.Why), Self: r.Self, Ms: r.Ms}
}

// bookDay adds (sign 1) or takes back (sign -1) a record's time on a day's totals.
func bookDay(d *DayState, r rec, sign int64) {
	m := r.Ms * sign
	if r.Bucket == BOff {
		if r.Fault {
			if d.FaultMs += m; d.FaultMs < 0 {
				d.FaultMs = 0
			}
		}
		return
	}
	d.Ms[r.Bucket] += m
	add := func(mp map[string]int64, k string) {
		if k == "" {
			return
		}
		if v := mp[k] + m; v > 0 {
			mp[k] = v
		} else {
			delete(mp, k)
		}
	}
	switch r.Bucket {
	case BStudy:
		bookTitle(d, r.Label, r.Title, m)
		add(d.SubjectMs, r.Subject)
		add(d.RuleMs, r.Rule)
		add(d.StudyTop, r.Label)
		if r.Self {
			d.SelfMs += m
		}
	case BOffTask:
		add(d.OffTop, r.Label)
		add(d.RuleMs, r.Rule)
	}
	if r.Name != "" && (r.Bucket == BStudy || r.Bucket == BEssential || r.Bucket == BOffTask) {
		k := ItemKey(r.Bucket, r.Kind, r.Name)
		if _, ok := d.Items[k]; ok || len(d.Items) < 2000 {
			add(d.Items, k)
			if sign > 0 && r.Why != "" {
				if d.ItemWhy == nil {
					d.ItemWhy = map[string]string{}
				}
				d.ItemWhy[k] = CanonWhy(r.Why)
			}
		}
	}
}

func (e *Engine) book(r rec, sign int64) { bookDay(&e.S.Day, r, sign) }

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
		if l.Bucket == r.Bucket && l.Label == r.Label && l.Subject == r.Subject && l.Rule == r.Rule && l.Media == r.Media &&
			l.StudyMedia == r.StudyMedia && l.Self == r.Self && l.Fault == r.Fault && l.Why == r.Why && l.Kind == r.Kind && l.Name == r.Name && l.Title == r.Title &&
			r.Start.Sub(l.End) <= 3*time.Second && !r.Start.Before(l.Start) {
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

func appendSegment(segs *[]Segment, sg Segment) {
	if n := len(*segs); n > 0 {
		l := &(*segs)[n-1]
		if l.Bucket == sg.Bucket && l.Label == sg.Label && l.Subject == sg.Subject && l.Self == sg.Self && l.Why == sg.Why &&
			sg.Start.Sub(l.End) <= 3*time.Second && !sg.Start.Before(l.Start) {
			if sg.End.After(l.End) {
				l.End = sg.End
			}
			l.Ms += sg.Ms
			return
		}
	}
	if len(*segs) < 20000 {
		*segs = append(*segs, sg)
		return
	}
	// Full: the time still has to add up, so it goes on the last stretch.
	if n := len(*segs); n > 0 {
		(*segs)[n-1].Ms += sg.Ms
	}
}

// recordSegments is the day's record up to the last tick: the saved stretches plus the last hour.
func (e *Engine) recordSegments() []Segment {
	segs := append([]Segment(nil), e.S.Day.Segments...)
	for _, r := range e.Recent {
		appendSegment(&segs, r.segment())
	}
	return segs
}

func (e *Engine) commit(r rec) { appendSegment(&e.S.Day.Segments, r.segment()) }

// movable: time that idle correction may turn into away.
func (r rec) movable() bool {
	return !r.Media && !r.StudyMedia && !r.Self && (r.Bucket == BStudy || r.Bucket == BEssential || r.Bucket == BOffTask)
}

// splitAt cuts a record at `from`: the part before (kept) and the part after (moved), with the
// milliseconds shared in proportion.
func (r rec) splitAt(from time.Time) (before, after rec) {
	before, after = r, r
	if !r.Start.Before(from) {
		before.Ms = 0
		return
	}
	span := r.End.Sub(r.Start)
	msAfter := int64(float64(r.Ms) * float64(r.End.Sub(from)) / float64(span))
	before.End, before.Ms = from, r.Ms-msAfter
	after.Start, after.Ms = from, msAfter
	return
}

// retroAway moves time since `from` that was counted while you were already idle into "away".
// It returns the milliseconds moved today. Idle time just before the day start is corrected in the
// saved day as well.
func (e *Engine) retroAway(from time.Time) int64 {
	e.retroAwayPrev(from)
	var moved int64
	out := make([]rec, 0, len(e.Recent)+2)
	for _, r := range e.Recent {
		if !r.movable() || !r.End.After(from) {
			out = append(out, r)
			continue
		}
		keep, mv := r.splitAt(from)
		e.book(r, -1)
		if keep.Ms > 0 {
			e.book(keep, 1)
			out = append(out, keep)
		}
		ar := rec{Start: mv.Start, End: mv.End, Ms: mv.Ms, Bucket: BAway, Label: "Away", Why: e.awayWhy()}
		if ar.Ms > 0 {
			e.book(ar, 1)
			moved += ar.Ms
			if n := len(out); n > 0 && out[n-1].Bucket == BAway && out[n-1].Label == "Away" && out[n-1].Why == ar.Why && ar.Start.Sub(out[n-1].End) <= 3*time.Second {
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

// retroAwayPrev corrects the saved previous day when idle time began before today's day start.
func (e *Engine) retroAwayPrev(from time.Time) {
	if e.prevDay == "" || e.Arch == nil || len(e.prevRecent) == 0 {
		return
	}
	var moves []rec
	var last time.Time
	for _, r := range e.prevRecent {
		if r.movable() && r.End.After(from) {
			moves = append(moves, r)
			if r.End.After(last) {
				last = r.End
			}
		}
	}
	defer func() { e.prevRecent, e.prevDay = nil, "" }()
	if len(moves) == 0 {
		return
	}
	d, ok := e.Arch.LoadDay(e.prevDay)
	if !ok {
		return
	}
	d.Fix()
	var moved int64
	for _, r := range moves {
		_, mv := r.splitAt(from)
		bookDay(&d, mv, -1)
		bookDay(&d, rec{Ms: mv.Ms, Bucket: BAway}, 1)
		moved += mv.Ms
	}
	// Timeline: cut what was counted after `from` and show it as away.
	segs := make([]Segment, 0, len(d.Segments)+1)
	for _, sg := range d.Segments {
		if sg.End.After(from) && !sg.Self && !strings.HasPrefix(sg.Label, "Playing: ") && (sg.Bucket == BStudy || sg.Bucket == BEssential || sg.Bucket == BOffTask) {
			if sg.Start.Before(from) {
				if span := sg.End.Sub(sg.Start); span > 0 {
					sg.Ms = int64(float64(sg.Ms) * float64(from.Sub(sg.Start)) / float64(span))
				}
				sg.End = from
				segs = append(segs, sg)
			}
			continue
		}
		segs = append(segs, sg)
	}
	segs = append(segs, Segment{Start: from, End: last, Bucket: BAway, Label: "Away", Why: e.awayWhy(), Ms: moved})
	d.Segments = segs
	if moved > 0 {
		_ = e.Arch.SaveDay(d)
	}
}

// awayWhy is the reason shown for away time.
func (e *Engine) awayWhy() string {
	return fmt.Sprintf("no keyboard or mouse for %d min", e.set().IdleMin)
}
