package core

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

const dayLayout = "2006-01-02"

// DayKey is the study day a moment belongs to. The day starts at startHour local time.
func DayKey(t time.Time, startHour int, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	return lt.Add(-time.Duration(startHour) * time.Hour).Format(dayLayout)
}

// DayStart is the moment the study day `day` starts.
func DayStart(day string, startHour int, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	d, err := time.ParseInLocation(dayLayout, day, loc)
	if err != nil {
		return time.Time{}
	}
	return time.Date(d.Year(), d.Month(), d.Day(), startHour, 0, 0, 0, loc)
}

// NextDay returns the day after `day` (YYYY-MM-DD).
func NextDay(day string) string {
	d, err := time.Parse(dayLayout, day)
	if err != nil {
		return day
	}
	return d.AddDate(0, 0, 1).Format(dayLayout)
}

// MinuteOfDay is the local clock minute 0..1439.
func MinuteOfDay(t time.Time, loc *time.Location) int {
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	return lt.Hour()*60 + lt.Minute()
}

// InWindow: is minute m inside [start, end)? The window may run past midnight.
func InWindow(m, start, end int) bool {
	switch {
	case start == end:
		return false
	case start < end:
		return m >= start && m < end
	default:
		return m >= start || m < end
	}
}

func canonJSON(s Settings) string {
	c := s
	c.Rules = append([]Rule(nil), s.Rules...)
	sort.SliceStable(c.Rules, func(i, j int) bool { return c.Rules[i].key() < c.Rules[j].key() })
	c.StudyFolders = sortedLower(s.StudyFolders)
	c.PdfApps = sortedLower(s.PdfApps)
	b, _ := json.Marshal(c)
	return string(b)
}

func sortedLower(xs []string) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, strings.ToLower(strings.TrimSpace(x)))
	}
	sort.Strings(out)
	return out
}
