package core

import (
	"fmt"
	"strings"
)

// migrate brings a state saved by an older version up to StateVersion, once. New default rules are merged
// into his settings without loosening anything today: what loosens (a newly allowed site, a mock-test site
// switched on) waits until tomorrow, as any other looser change does; what tightens applies now. A rule he
// changed himself is never touched (except that the Claude page rules start saving titles).
func (e *Engine) migrate() {
	s := e.S
	if s.Version >= StateVersion {
		return
	}
	from := s.Version
	if s.InstalledAt.IsZero() && dayRe.MatchString(s.InstallDay) {
		// 1.0 kept only the install day: take its start, so the watch-only period is never longer than before.
		s.InstalledAt = DayStart(s.InstallDay, s.Settings.Active.DayStartHour, e.Loc)
	}
	target := mergeDefaults(s.Settings.Chosen())
	if !SameSettings(target, s.Settings.Chosen()) {
		s.Settings = Edit(s.Settings, target, s.Day.Day, e.watchOnly())
	}
	s.Version = StateVersion
	e.startNotes = append(e.startNotes, fmt.Sprintf("updated the saved record from version %d to %d (new default rules merged)", from, StateVersion))
}

// mergeDefaults adds this version's new default rules to cur, and replaces 1.0 default rules that he never
// changed with their new form.
func mergeDefaults(cur Settings) Settings {
	out := cur
	out.Rules = append([]Rule(nil), cur.Rules...)
	idx := map[string]int{}
	for i, r := range out.Rules {
		idx[ruleKey(r)] = i
	}
	v1 := map[string]Rule{}
	for _, r := range v1DefaultRules() {
		v1[r.key()] = r
	}
	for _, d := range DefaultRules() {
		i, ok := idx[d.key()]
		if !ok {
			if _, was := v1[d.key()]; was {
				continue // a 1.0 default he deleted stays deleted
			}
			out.Rules = append(out.Rules, d)
			continue
		}
		have := out.Rules[i]
		if old, was := v1[d.key()]; was && sameRule(have, old) {
			d.ID = have.ID
			out.Rules[i] = d // an untouched 1.0 default takes its new form
			continue
		}
		if d.LogTitles && strings.HasPrefix(d.ID, "claude-") && have.Cat == CatStudy {
			out.Rules[i].LogTitles = true // seeing what a Claude page was is never looser
		}
	}
	return out
}

func ruleKey(r Rule) string {
	r.Pattern = strings.TrimSpace(r.Pattern)
	if r.Kind == KindApp {
		r.Pattern = strings.ToLower(r.Pattern)
	}
	return r.key()
}

func sameRule(a, b Rule) bool {
	return a.ID == b.ID && ruleKey(a) == ruleKey(b) && a.Cat == b.Cat && a.Subject == b.Subject && a.CapMin == b.CapMin &&
		a.LogTitles == b.LogTitles && a.Enabled == b.Enabled && a.Note == b.Note
}

// v1DefaultRules are the default rules of Study Guard 1.0, to recognise the ones he never changed.
func v1DefaultRules() []Rule {
	r := func(id, kind, pat string, cat Category, subj string, capMin int, logT, on bool, note string) Rule {
		return Rule{ID: id, Kind: kind, Pattern: pat, Cat: cat, Subject: subj, CapMin: capMin, LogTitles: logT, Enabled: on, Note: note}
	}
	return []Rule{
		r("claude-artifact", KindSite, "claude.ai/artifact/*", CatStudy, "", 0, false, true, "Your Claude study pages"),
		r("claude-public", KindSite, "claude.ai/public/artifacts/*", CatStudy, "", 0, false, true, "Shared Claude pages"),
		r("claude-site", KindSite, "claude.site/*", CatStudy, "", 0, false, true, "Shared Claude pages"),
		r("claude-usercontent", KindSite, "*.claudeusercontent.com/*", CatStudy, "", 0, false, true, "Claude page content"),
		r("claude-chat", KindSite, "claude.ai/*", CatOffTask, "", 0, false, true, "Claude chat: switch to study if you use it for doubts"),
		r("gemini", KindSite, "gemini.google.com/*", CatStudy, "", 0, true, true, "Chat titles saved in the report"),
		r("thehindu", KindSite, "*.thehindu.com/*", CatStudy, "Newspaper", 60, false, true, "Newspaper, 60 min a day"),
		r("indianexpress", KindSite, "*.indianexpress.com/*", CatStudy, "Newspaper", 60, false, true, "Newspaper, 60 min a day"),
		r("ncert", KindSite, "*.ncert.nic.in/*", CatStudy, "", 0, false, true, "NCERT books"),
		r("testbook", KindSite, "*.testbook.com/*", CatStudy, "", 0, false, false, "Mock tests (off until you switch it on)"),
		r("oliveboard", KindSite, "*.oliveboard.in/*", CatStudy, "", 0, false, false, "Mock tests (off until you switch it on)"),
		r("adda247", KindSite, "*.adda247.com/*", CatStudy, "", 0, false, false, "Mock tests (off until you switch it on)"),
		r("youtube", KindSite, "*.youtube.com/*", CatOffTask, "", 0, false, true, "Off-task by default"),
		r("calc", KindApp, "calculatorapp.exe", CatEssential, "", 0, false, true, "Calculator"),
		r("calc-old", KindApp, "calc.exe", CatEssential, "", 0, false, true, "Calculator"),
		r("phone-link", KindApp, "phoneexperiencehost.exe", CatEssential, "", 0, false, true, "Phone Link, for calls"),
		r("notepad", KindApp, "notepad.exe", CatOffTask, "", 0, false, true, "Switch to study if you take notes in it"),
	}
}
