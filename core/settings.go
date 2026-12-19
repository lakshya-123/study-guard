package core

import (
	"encoding/json"
	"sort"
	"strings"
)

// Category is how a rule sorts an app, a site or a file.
type Category string

const (
	CatStudy     Category = "study"
	CatEssential Category = "essential"
	CatOffTask   Category = "offtask"
)

// Rule kinds.
const (
	KindSite = "site" // pattern like "claude.ai/artifact/*" or "*.thehindu.com/*"
	KindApp  = "app"  // exe name like "sumatrapdf.exe"
)

// Rule says how one site or app counts.
type Rule struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Pattern   string   `json:"pattern"`
	Cat       Category `json:"cat"`
	Subject   string   `json:"subject,omitempty"` // empty = guess from the page title
	CapMin    int      `json:"capMin,omitempty"`  // study minutes a day before it counts as off-task; 0 = no cap
	LogTitles bool     `json:"logTitles,omitempty"`
	Enabled   bool     `json:"enabled"`
	Note      string   `json:"note,omitempty"`
}

func (r Rule) key() string { return r.Kind + "|" + strings.ToLower(strings.TrimSpace(r.Pattern)) }

// rank orders rules from strictest (0) to loosest.
func (r Rule) rank() int {
	if !r.Enabled {
		return -1 // absent
	}
	switch r.Cat {
	case CatOffTask:
		return 0
	case CatStudy:
		if r.CapMin > 0 {
			return 1
		}
		return 2
	case CatEssential:
		return 3
	}
	return 0
}

// Settings holds everything the person can change.
type Settings struct {
	LimitMin     int    `json:"limitMin"`     // off-task minutes a day
	Mode         string `json:"mode"`         // "block" or "remind"
	PassesPerDay int    `json:"passesPerDay"` // passes a day
	PassMin      int    `json:"passMin"`      // minutes per pass
	PassWaitSec  int    `json:"passWaitSec"`  // wait before the sentence can be typed
	ExamName     string `json:"examName"`

	IdleMin      int `json:"idleMin"`      // no input for this long = away
	DayStartHour int `json:"dayStartHour"` // the day resets at this hour
	DayEndMin    int `json:"dayEndMin"`    // when the study day usually ends (for pace)
	StudyGoalMin int `json:"studyGoalMin"`

	NightEnabled  bool `json:"nightEnabled"`
	NightStartMin int  `json:"nightStartMin"`
	NightEndMin   int  `json:"nightEndMin"`

	FocusMin int `json:"focusMin"`

	EarnedEnabled    bool `json:"earnedEnabled"`
	EarnedBaseMin    int  `json:"earnedBaseMin"`
	EarnedPerHourMin int  `json:"earnedPerHourMin"`

	OfflineEnabled bool `json:"offlineEnabled"`

	StudyFolders []string `json:"studyFolders"`
	PdfApps      []string `json:"pdfApps"` // apps whose window title names an open file
	AnyPdfStudy  bool     `json:"anyPdfStudy"`
	// PdfNameStudy: a PDF named after a subject ("Polity notes.pdf" is GA) counts as study in a PDF reader.
	// On by default; a saved or sent Settings without the field reads as on (see UnmarshalJSON), so an
	// install from before the setting keeps the rule it already had.
	PdfNameStudy bool `json:"pdfNameStudy"`

	Rules    []Rule              `json:"rules"`
	Keywords map[string][]string `json:"keywords"` // subject -> words in a title
}

// Modes.
const (
	ModeBlock  = "block"
	ModeRemind = "remind"
)

// Limits for numbers people type.
const (
	MinLimit = 0
	MaxLimit = 240
)

// UnmarshalJSON reads Settings, taking a missing "pdfNameStudy" as true: the PDF-name rule was always on
// before it became a setting, so an older saved state (or an older page that doesn't send it) keeps it.
func (s *Settings) UnmarshalJSON(b []byte) error {
	type plain Settings
	p := plain{PdfNameStudy: true}
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = Settings(p)
	return nil
}

// DefaultSettings are the choices shown on the design page.
func DefaultSettings() Settings {
	return Settings{
		LimitMin: 30, Mode: ModeBlock, PassesPerDay: 2, PassMin: 5, PassWaitSec: 60, ExamName: "IBPS SO",
		IdleMin: 5, DayStartHour: 4, DayEndMin: 23 * 60, StudyGoalMin: 12 * 60,
		NightEnabled: false, NightStartMin: 23*60 + 30, NightEndMin: 5 * 60,
		FocusMin:      50,
		EarnedEnabled: false, EarnedBaseMin: 10, EarnedPerHourMin: 5,
		OfflineEnabled: true,
		StudyFolders:   []string{},
		PdfApps:        []string{"acrord32.exe", "acrobat.exe", "sumatrapdf.exe", "foxitpdfreader.exe", "foxitreader.exe", "pdfxedit.exe", "msedge.exe"},
		AnyPdfStudy:    false,
		PdfNameStudy:   true,
		Rules:          DefaultRules(),
		Keywords: map[string][]string{
			"Maths":     {"math", "maths", "mathematics", "ncert maths", "trigonometry", "calculus", "algebra", "matrices", "probability", "integrals", "derivatives", "conic", "sequences", "permutations", "binomial"},
			"Quant":     {"quant", "quantitative", "arithmetic", "percentage", "profit", "simple interest", "compound interest", "time and work", "data interpretation", "mensuration", "ratio"},
			"Reasoning": {"reasoning", "puzzle", "seating", "syllogism", "blood relation", "coding-decoding", "inequality", "direction"},
			"English":   {"english", "grammar", "vocabulary", "reading comprehension", "cloze", "para jumble", "idioms"},
			"Newspaper": {"the hindu", "indian express", "editorial", "epaper", "e-paper", "newspaper"},
			"GA":        {"current affairs", "general awareness", "polity", "economy", "banking awareness", "ga companion"},
			"IT":        {"gate", "dbms", "operating system", "computer networks", "data structures", "algorithms", "compiler", "toc"},
		},
	}
}

// DefaultRules: study list at install. Anything not here counts as off-task.
func DefaultRules() []Rule {
	r := func(id, kind, pat string, cat Category, subj string, capMin int, logT, on bool, note string) Rule {
		return Rule{ID: id, Kind: kind, Pattern: pat, Cat: cat, Subject: subj, CapMin: capMin, LogTitles: logT, Enabled: on, Note: note}
	}
	paper := "Newspaper, 60 min a day"
	hindi := "Hindi newspaper, 60 min a day (switch on in Setup)"
	return []Rule{
		r("claude-artifact", KindSite, "claude.ai/artifact/*", CatStudy, "", 0, true, true, "Your Claude study pages (titles saved in the report)"),
		r("claude-public", KindSite, "claude.ai/public/artifacts/*", CatStudy, "", 0, true, true, "Shared Claude pages (titles saved in the report)"),
		r("claude-site", KindSite, "claude.site/*", CatStudy, "", 0, true, true, "Shared Claude pages (titles saved in the report)"),
		r("claude-usercontent", KindSite, "*.claudeusercontent.com/*", CatStudy, "", 0, true, true, "Claude page content (titles saved in the report)"),
		r("claude-chat", KindSite, "claude.ai/*", CatOffTask, "", 0, false, true, "Claude chat: switch to study if you use it for doubts"),
		r("gemini", KindSite, "gemini.google.com/*", CatStudy, "", 0, true, true, "Chat titles saved in the report"),
		r("google-search", KindSite, "google.com/search*", CatEssential, "", 0, false, true, "Google Search: the pages you open are judged on their own"),
		r("google-search-in", KindSite, "google.co.in/search*", CatEssential, "", 0, false, true, "Google Search: the pages you open are judged on their own"),
		r("thehindu", KindSite, "*.thehindu.com/*", CatStudy, "Newspaper", 60, false, true, paper),
		r("thehindu-ent", KindSite, "*.thehindu.com/entertainment/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("thehindu-life", KindSite, "*.thehindu.com/life-and-style/*", CatOffTask, "", 0, false, true, "Lifestyle pages of the newspaper"),
		r("indianexpress", KindSite, "*.indianexpress.com/*", CatStudy, "Newspaper", 60, false, true, paper),
		r("indianexpress-ent", KindSite, "*.indianexpress.com/section/entertainment/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("indianexpress-life", KindSite, "*.indianexpress.com/section/lifestyle/*", CatOffTask, "", 0, false, true, "Lifestyle pages of the newspaper"),
		r("bhaskar", KindSite, "*.bhaskar.com/*", CatStudy, "Newspaper", 60, false, false, hindi),
		r("bhaskar-ent", KindSite, "*.bhaskar.com/entertainment/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("patrika", KindSite, "*.patrika.com/*", CatStudy, "Newspaper", 60, false, false, hindi),
		r("patrika-ent", KindSite, "*.patrika.com/entertainment-news/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("jagran", KindSite, "*.jagran.com/*", CatStudy, "Newspaper", 60, false, false, hindi),
		r("jagran-ent", KindSite, "*.jagran.com/entertainment/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("amarujala", KindSite, "*.amarujala.com/*", CatStudy, "Newspaper", 60, false, false, hindi),
		r("amarujala-ent", KindSite, "*.amarujala.com/entertainment/*", CatOffTask, "", 0, false, true, "Entertainment pages of the newspaper"),
		r("ncert", KindSite, "*.ncert.nic.in/*", CatStudy, "", 0, false, true, "NCERT books"),
		r("testbook", KindSite, "*.testbook.com/*", CatStudy, "", 0, false, true, "Mock tests"),
		r("oliveboard", KindSite, "*.oliveboard.in/*", CatStudy, "", 0, false, true, "Mock tests"),
		r("adda247", KindSite, "*.adda247.com/*", CatStudy, "", 0, false, true, "Mock tests"),
		r("ibps", KindSite, "*.ibps.in/*", CatEssential, "", 0, false, true, "Exam portal"),
		r("sebi", KindSite, "*.sebi.gov.in/*", CatEssential, "", 0, false, true, "Exam portal"),
		r("ssc", KindSite, "*.ssc.gov.in/*", CatEssential, "", 0, false, true, "Exam portal"),
		r("ssc-nic", KindSite, "*.ssc.nic.in/*", CatEssential, "", 0, false, true, "Exam portal"),
		r("youtube", KindSite, "*.youtube.com/*", CatOffTask, "", 0, false, true, "Off-task by default"),
		r("calc", KindApp, "calculatorapp.exe", CatEssential, "", 0, false, true, "Calculator"),
		r("calc-old", KindApp, "calc.exe", CatEssential, "", 0, false, true, "Calculator"),
		r("phone-link", KindApp, "phoneexperiencehost.exe", CatEssential, "", 0, false, true, "Phone Link, for calls"),
		r("notepad", KindApp, "notepad.exe", CatEssential, "", 0, false, true, "Notes"),
	}
}

// Normalize fills gaps and clamps numbers so a bad value can never break the rules.
func (s Settings) Normalize() Settings {
	d := DefaultSettings()
	clamp := func(v, lo, hi int) int {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	s.LimitMin = clamp(s.LimitMin, MinLimit, MaxLimit)
	if s.Mode != ModeBlock && s.Mode != ModeRemind {
		s.Mode = ModeBlock
	}
	s.PassesPerDay = clamp(s.PassesPerDay, 0, 10)
	s.PassMin = clamp(s.PassMin, 1, 30)
	s.PassWaitSec = clamp(s.PassWaitSec, 10, 600)
	if strings.TrimSpace(s.ExamName) == "" {
		s.ExamName = d.ExamName
	}
	s.IdleMin = clamp(s.IdleMin, 1, 30)
	s.DayStartHour = clamp(s.DayStartHour, 0, 12)
	s.DayEndMin = clamp(s.DayEndMin, 0, 24*60-1)
	s.StudyGoalMin = clamp(s.StudyGoalMin, 0, 20*60)
	s.NightStartMin = clamp(s.NightStartMin, 0, 24*60-1)
	s.NightEndMin = clamp(s.NightEndMin, 0, 24*60-1)
	s.FocusMin = clamp(s.FocusMin, 5, 180)
	s.EarnedBaseMin = clamp(s.EarnedBaseMin, 0, MaxLimit)
	s.EarnedPerHourMin = clamp(s.EarnedPerHourMin, 0, 60)
	if s.StudyFolders == nil {
		s.StudyFolders = []string{}
	}
	if s.PdfApps == nil {
		s.PdfApps = d.PdfApps
	}
	for i := range s.PdfApps {
		s.PdfApps[i] = strings.ToLower(strings.TrimSpace(s.PdfApps[i]))
	}
	if s.Rules == nil {
		s.Rules = []Rule{}
	}
	seen := map[string]bool{}
	out := s.Rules[:0:0]
	for _, r := range s.Rules {
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Kind == KindApp {
			r.Pattern = strings.ToLower(r.Pattern)
		}
		if r.Pattern == "" || (r.Kind != KindSite && r.Kind != KindApp) || seen[r.key()] {
			continue
		}
		if r.Cat != CatStudy && r.Cat != CatOffTask && r.Cat != CatEssential {
			r.Cat = CatOffTask
		}
		r.CapMin = clamp(r.CapMin, 0, 24*60)
		if r.ID == "" {
			r.ID = r.key()
		}
		seen[r.key()] = true
		out = append(out, r)
	}
	s.Rules = out
	if s.Keywords == nil {
		s.Keywords = d.Keywords
	}
	return s
}

// SettingsState: settings in force today, plus the latest choice if part of it starts tomorrow.
// A change that makes things stricter applies at once; one that loosens waits until the next day.
type SettingsState struct {
	Active         Settings  `json:"active"`
	Pending        *Settings `json:"pending,omitempty"`
	PendingFromDay string    `json:"pendingFromDay,omitempty"`
}

// Chosen is what the settings screen shows.
func (st SettingsState) Chosen() Settings {
	if st.Pending != nil {
		return *st.Pending
	}
	return st.Active
}

func minI(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxI(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func setOf(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[strings.ToLower(strings.TrimSpace(x))] = true
	}
	return m
}

func intersect(a, b []string) []string {
	bs := setOf(b)
	out := []string{}
	for _, x := range a {
		if bs[strings.ToLower(strings.TrimSpace(x))] {
			out = append(out, x)
		}
	}
	return out
}

// Immediate returns the part of newS that may apply right now, given active.
func Immediate(active, newS Settings) Settings {
	a, n := active.Normalize(), newS.Normalize()
	out := n
	out.LimitMin = minI(a.LimitMin, n.LimitMin)
	if a.Mode == ModeBlock || n.Mode == ModeBlock {
		out.Mode = ModeBlock
	}
	out.PassesPerDay = minI(a.PassesPerDay, n.PassesPerDay)
	out.PassMin = minI(a.PassMin, n.PassMin)
	out.PassWaitSec = maxI(a.PassWaitSec, n.PassWaitSec)
	out.IdleMin = minI(a.IdleMin, n.IdleMin)
	out.DayStartHour = a.DayStartHour // moving the day boundary waits
	// Night lock: switching on is instant; any other change waits.
	if !a.NightEnabled && n.NightEnabled {
		out.NightEnabled, out.NightStartMin, out.NightEndMin = true, n.NightStartMin, n.NightEndMin
	} else {
		out.NightEnabled, out.NightStartMin, out.NightEndMin = a.NightEnabled, a.NightStartMin, a.NightEndMin
	}
	// Earned off-task time: switching on is stricter; lower numbers are stricter.
	if a.EarnedEnabled || n.EarnedEnabled {
		if a.EarnedEnabled && !n.EarnedEnabled {
			out.EarnedEnabled = true
			out.EarnedBaseMin, out.EarnedPerHourMin = a.EarnedBaseMin, a.EarnedPerHourMin
		} else if !a.EarnedEnabled && n.EarnedEnabled {
			out.EarnedEnabled = true
		} else {
			out.EarnedEnabled = true
			out.EarnedBaseMin = minI(a.EarnedBaseMin, n.EarnedBaseMin)
			out.EarnedPerHourMin = minI(a.EarnedPerHourMin, n.EarnedPerHourMin)
		}
	}
	out.OfflineEnabled = a.OfflineEnabled && n.OfflineEnabled // switching on counts more study: waits
	out.StudyFolders = intersect(a.StudyFolders, n.StudyFolders)
	out.PdfApps = intersect(a.PdfApps, n.PdfApps)
	out.AnyPdfStudy = a.AnyPdfStudy && n.AnyPdfStudy
	out.PdfNameStudy = a.PdfNameStudy && n.PdfNameStudy // off is stricter (now); on counts more study (tomorrow)
	out.Rules = immediateRules(a.Rules, n.Rules)
	return out.Normalize()
}

// immediateRules keeps, per pattern, the stricter of the two; rules that only loosen wait.
func immediateRules(a, n []Rule) []Rule {
	am := map[string]Rule{}
	for _, r := range a {
		am[r.key()] = r
	}
	nm := map[string]Rule{}
	for _, r := range n {
		nm[r.key()] = r
	}
	keys := map[string]bool{}
	for k := range am {
		keys[k] = true
	}
	for k := range nm {
		keys[k] = true
	}
	out := []Rule{}
	for k := range keys {
		ar, aok := am[k]
		nr, nok := nm[k]
		switch {
		case aok && nok:
			ak, nk := ar.rank(), nr.rank()
			// absent (-1) means the default, which is off-task: as strict as 0 for study purposes.
			effA, effN := ak, nk
			if effA < 0 {
				effA = 0
			}
			if effN < 0 {
				effN = 0
			}
			pick := ar
			if ar.Enabled && ar.Cat == CatOffTask && !nr.Enabled {
				out = append(out, ar) // switching an off-task rule off waits, like removing it
				continue
			}
			if (ar.Enabled && nr.Enabled) && ((ar.Cat == CatEssential && nr.Cat == CatStudy) || (ar.Cat == CatStudy && nr.Cat == CatEssential)) {
				out = append(out, ar) // moving between study and essential waits either way
				continue
			}
			if effN < effA || (effN == effA && nr.Cat == CatStudy && ar.Cat == CatStudy && nr.CapMin > 0 && (ar.CapMin == 0 || nr.CapMin < ar.CapMin)) {
				pick = nr
			} else if effN == effA {
				// same strictness: take the new wording, subject and title logging
				pick = nr
				if ar.CapMin > 0 && (nr.CapMin == 0 || ar.CapMin < nr.CapMin) {
					pick.CapMin = ar.CapMin
				}
			}
			out = append(out, pick)
		case aok && !nok:
			// Removed: the page falls back to a broader rule or the default (off-task). Removing a study or
			// essential rule is stricter, so it applies at once. Removing an off-task rule can uncover a broader
			// study rule (thehindu.com/entertainment inside thehindu.com), so it waits until tomorrow.
			if ar.Enabled && ar.Cat == CatOffTask {
				out = append(out, ar)
			}
		case !aok && nok:
			if nr.rank() <= 0 { // a new off-task rule (or disabled) is fine at once
				out = append(out, nr)
			} else {
				// a new study or essential rule waits; keep it listed as disabled for today
				nr.Enabled = false
				out = append(out, nr)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// Edit applies a settings change. In setup mode (the watch-only first day) everything applies at once.
func Edit(st SettingsState, newS Settings, today string, setupMode bool) SettingsState {
	newS = keepRuleIDs(st, newS).Normalize()
	if setupMode {
		return SettingsState{Active: newS}
	}
	now := Immediate(st.Active, newS)
	if SameSettings(now, newS) {
		return SettingsState{Active: now}
	}
	return SettingsState{Active: now, Pending: &newS, PendingFromDay: NextDay(today)}
}

// keepRuleIDs gives a rule the ID it already has when its pattern is the same, so deleting and adding
// a rule again can't restart its daily minutes (RuleMs is kept by rule ID).
func keepRuleIDs(st SettingsState, n Settings) Settings {
	ids := map[string]string{}
	if st.Pending != nil {
		for _, r := range st.Pending.Rules {
			ids[r.key()] = r.ID
		}
	}
	for _, r := range st.Active.Rules {
		ids[r.key()] = r.ID // today's IDs win: today's minutes are kept under them
	}
	n.Rules = append([]Rule(nil), n.Rules...)
	for i := range n.Rules {
		n.Rules[i].Pattern = strings.TrimSpace(n.Rules[i].Pattern)
		if n.Rules[i].Kind == KindApp {
			n.Rules[i].Pattern = strings.ToLower(n.Rules[i].Pattern)
		}
		if id, ok := ids[n.Rules[i].key()]; ok && id != "" {
			n.Rules[i].ID = id
		}
	}
	return n
}

// Roll makes yesterday's pending choices active.
func Roll(st SettingsState, today string) SettingsState {
	if st.Pending == nil || st.PendingFromDay == "" {
		st.Pending, st.PendingFromDay = nil, ""
		return st
	}
	if today >= st.PendingFromDay {
		return SettingsState{Active: st.Pending.Normalize()}
	}
	return st
}

// SameSettings compares two settings ignoring rule order.
func SameSettings(a, b Settings) bool {
	return canonJSON(a.Normalize()) == canonJSON(b.Normalize())
}
