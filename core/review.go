package core

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// MaxMarksPerDay: how many sites or apps can be marked "This is study" in one day (not counted on the
// watch-only first day, when every setting applies at once anyway).
const MaxMarksPerDay = 3

// Errors from MarkSite, shown to him as they are.
var (
	ErrMarkWhat  = errors.New("That isn't a site or program Study Guard can mark.")
	ErrMarkLimit = fmt.Errorf("You can mark %d sites a day as study. Add more in Settings: they count from tomorrow.", MaxMarksPerDay)
)

// markTarget turns what the screens send ("www.example.com", a URL, or "program.exe") into a rule kind
// and a name: the host without "www.", or the lower-case program file name.
func markTarget(raw string) (kind, name string, ok bool) {
	x := strings.ToLower(strings.TrimSpace(raw))
	if x == "" || len(x) > 253 {
		return "", "", false
	}
	if strings.HasSuffix(x, ".exe") && !strings.ContainsAny(x, "/\\: ") {
		return KindApp, x, true
	}
	if strings.Contains(x, "://") {
		u, err := url.Parse(x)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return "", "", false
		}
		x = u.Hostname()
	}
	if i := strings.IndexAny(x, "/?#:"); i >= 0 {
		x = x[:i]
	}
	x = strings.TrimSuffix(strings.TrimPrefix(x, "www."), ".")
	if x == "" || !strings.Contains(x, ".") || x == "localhost" || strings.HasPrefix(x, "127.") {
		return "", "", false
	}
	for _, c := range x {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return "", "", false
		}
	}
	return KindSite, x, true
}

func upsertRule(rules []Rule, r Rule) []Rule {
	out := append([]Rule(nil), rules...)
	for i := range out {
		if ruleKey(out[i]) == r.key() {
			r.ID = out[i].ID
			out[i] = r
			return out
		}
	}
	return append(out, r)
}

func (e *Engine) marksLeft() int {
	if e.watchOnly() {
		return MaxMarksPerDay
	}
	if n := MaxMarksPerDay - len(e.S.Day.Marked); n > 0 {
		return n
	}
	return 0
}

// MarkSite is the one-tap correction. host is a site ("example.com", or a URL) or a program ("vlc.exe").
//
// "Not study" (study false) makes it off-task at once.
//
// "This is study" makes it Essential for the rest of today (no charge, no study credit, the block lifts)
// and Study from tomorrow. It is refused for anything an off-task rule covers (YouTube, Claude chat, ...),
// for something that already counts as study, and after MaxMarksPerDay marks today. Time already counted
// stays as it was. On the watch-only first day it counts as study at once, like every other setting.
func (e *Engine) MarkSite(host string, study bool, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	kind, name, ok := markTarget(host)
	if !ok {
		return ErrMarkWhat
	}
	today := e.S.Day.Day
	setup := e.watchOnly()
	chosen := e.S.Settings.Chosen()

	if !study {
		pat := name
		if kind == KindSite {
			pat = "*." + name + "/*"
		}
		r := Rule{ID: "marked-" + name, Kind: kind, Pattern: pat, Cat: CatOffTask, Enabled: true, Note: "Marked by you: not study"}
		chosen.Rules = upsertRule(chosen.Rules, r)
		if kind == KindSite {
			// A "this is study" mark from earlier today uses the narrower pattern: turn it off-task too.
			for _, x := range chosen.Rules {
				if x.Kind == KindSite && ruleKey(x) == KindSite+"|"+name+"/*" {
					x.Cat, x.Enabled, x.Note = CatOffTask, true, "Marked by you: not study"
					chosen.Rules = upsertRule(chosen.Rules, x)
				}
			}
		}
		e.S.Settings = Edit(e.S.Settings, chosen, today, setup)
		e.rebuild()
		e.event("marked %s as not study", name)
		return nil
	}

	// "This is study": never for anything an off-task rule covers.
	if e.offTaskCovers(kind, name) {
		return fmt.Errorf("%s is on your off-task list, so it can't be marked as study here. You can change it in Settings (from tomorrow).", name)
	}
	if e.countsAsStudy(kind, name) {
		return fmt.Errorf("%s already counts as study.", name)
	}
	if !setup && len(e.S.Day.Marked) >= MaxMarksPerDay {
		return ErrMarkLimit
	}
	pat := name
	if kind == KindSite {
		pat = name + "/*"
	}
	sr := Rule{ID: "marked-" + name, Kind: kind, Pattern: pat, Cat: CatStudy, Enabled: true, Note: "Marked by you"}
	chosen.Rules = upsertRule(chosen.Rules, sr)
	if setup {
		e.S.Settings = Edit(e.S.Settings, chosen, today, true)
	} else {
		active := e.S.Settings.Active
		er := sr
		er.Cat, er.Note = CatEssential, "Marked by you: not counted today, study from tomorrow"
		active.Rules = upsertRule(active.Rules, er)
		active = active.Normalize()
		pending := keepRuleIDs(SettingsState{Active: active}, chosen).Normalize()
		e.S.Settings = SettingsState{Active: active, Pending: &pending, PendingFromDay: NextDay(today)}
		e.S.Day.Marked = append(e.S.Day.Marked, name)
	}
	e.rebuild()
	if setup {
		e.event("marked %s as study", name)
	} else {
		e.event("marked %s as study: not counted today, study from tomorrow", name)
	}
	return nil
}

// offTaskCovers: an off-task rule, today's or the one chosen for tomorrow, covers this site or program.
func (e *Engine) offTaskCovers(kind, name string) bool {
	chosen := e.S.Settings.Chosen()
	for _, rules := range [][]Rule{e.S.Settings.Active.Rules, chosen.Rules} {
		for _, r := range rules {
			if !r.Enabled || r.Cat != CatOffTask || r.Kind != kind {
				continue
			}
			if (kind == KindSite && SiteMatch(r.Pattern, name, "/") > 0) || (kind == KindApp && ruleKey(r) == KindApp+"|"+name) {
				return true
			}
		}
	}
	return false
}

// countsAsStudy: the site's front page or the program already counts as study.
func (e *Engine) countsAsStudy(kind, name string) bool {
	if kind == KindSite {
		return e.cls.ClassifyURL("https://"+name+"/", "").Cat == CatStudy
	}
	return e.cls.ClassifyApp(name, "").Cat == CatStudy
}

// canMarkStudy: would "This is study" be accepted for this site ("youtube.com", a URL) or program
// ("vlc.exe")? False for anything an off-task rule covers, anything that already counts as study and
// anything that can't be marked at all. The marks left today aren't looked at (MarkSite says so itself).
func (e *Engine) canMarkStudy(target string) bool {
	kind, name, ok := markTarget(target)
	if ok && kind == KindApp && isOurs(name) {
		return false // Study Guard's own programs are never study or off-task
	}
	return ok && !e.offTaskCovers(kind, name) && !e.countsAsStudy(kind, name)
}

// CanMarkStudy is canMarkStudy for callers outside the engine.
func (e *Engine) CanMarkStudy(target string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.canMarkStudy(target)
}

// noStudyMark lists the sites and programs in today's record for which "This is study" must not be
// offered. Programs are listed by file name ("vlc.exe") and by the label the record shows ("vlc").
func (e *Engine) noStudyMark() []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(x string) {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	for k := range e.S.Day.Items {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) == 3 && parts[1] == ItemOurs {
			add(OursItem) // Study Guard's own window is never study
			continue
		}
		if len(parts) != 3 || (parts[1] != ItemSite && parts[1] != ItemApp) || seen[parts[2]] {
			continue
		}
		if e.canMarkStudy(parts[2]) {
			continue
		}
		add(parts[2])
		if parts[1] == ItemApp {
			add(appLabel(parts[2]))
		}
	}
	sort.Strings(out)
	return out
}

// BlockInfo says why off-task things are blocked and until when, in plain words.
type BlockInfo struct {
	Reason   string `json:"reason"`   // limit, focus, night, or other (nothing is blocked right now)
	EndsText string `json:"endsText"` // "until 4 AM", "until the focus block ends at 3:30 PM", ...
	BackURL  string `json:"backUrl"`  // the last study page seen in Chrome, or ""
	// BackTitle is that page's title ("" when unknown), for "Back to <title>".
	BackTitle string `json:"backTitle,omitempty"`
	// CanMarkStudy: offer "This is study" for the blocked site (false for anything an off-task rule
	// covers, anything already counted as study, or when no site was named).
	CanMarkStudy bool `json:"canMarkStudy"`
}

// BlockInfo describes the block in force. It goes by Study Guard's own trusted time once it has ticked;
// now is used only before the first tick.
func (e *Engine) BlockInfo(now time.Time) BlockInfo { return e.BlockInfoFor(now, "") }

// BlockInfoFor is BlockInfo for one blocked site (a host or URL; "" for none), with CanMarkStudy for it.
func (e *Engine) BlockInfoFor(now time.Time, site string) BlockInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.have {
		now = e.trusted
	}
	s := e.set()
	z := e.zone()
	bi := BlockInfo{Reason: "other", BackURL: e.S.LastStudyURL, BackTitle: e.S.LastStudyTitle, CanMarkStudy: site != "" && e.canMarkStudy(site)}
	on, why := e.blocking(now)
	if !on {
		return bi
	}
	bi.Reason = why
	switch why {
	case "focus":
		bi.EndsText = "until the focus block ends at " + clockAt(e.S.FocusUntil, z)
	case "night":
		bi.EndsText = "until the night lock ends at " + clockStrFull(s.NightEndMin)
		if s.LimitMin > 0 && e.S.Day.OffUsedMs() >= int64(e.effLimitMin())*60000 {
			// Off-task time is used up too: the night lock ending doesn't lift it.
			bi.EndsText = "until " + clockStrFull(s.DayStartHour*60)
		}
	case "limit":
		bi.EndsText = "until " + clockStrFull(s.DayStartHour*60)
	}
	return bi
}

// ReviewRow is one line of "Review your day": an app, site or file and the time it got in one bucket.
type ReviewRow struct {
	// Name: host without "www." (site), program file name (app), file name (file); "" on a "more" row.
	Name string `json:"name"`
	// Kind: "site", "app", "file" (a PDF or study-folder file), "chrome" (Chrome without the extension),
	// "ours" (Study Guard's own window) or "more" (the rest of a bucket past ReviewMaxRows, one row a bucket).
	Kind string `json:"kind"`
	// Display is the name as shown: the friendly program name for an app ("VLC media player"), the host for a
	// site, the file name for a file, "12 more items" on a "more" row.
	Display string `json:"display"`
	Bucket  Bucket `json:"bucket"`
	Seconds int64  `json:"seconds"` // Ms rounded down
	// Ms is the row's exact time: the rows of a bucket add up to the day's named time in that bucket.
	Ms     int64 `json:"ms"`
	Marked bool  `json:"marked,omitempty"` // marked "This is study" today
	// CanMarkStudy: offer "This is study" on this row (false for off-task-list items, study, files, Study
	// Guard's own window and "more" rows).
	CanMarkStudy bool `json:"canMarkStudy"`
	// Why is the engine's reason for the row, the same words the Record gives the item's stretches.
	Why string `json:"why,omitempty"`
	// Count is how many items a "more" row stands for (0 on other rows).
	Count int `json:"count,omitempty"`
}

// ReviewMaxRows: Review your day lists this many rows at most; the rest of each bucket is one "more" row,
// so the rows still add up to the totals. A day rarely has more than a few dozen items.
const ReviewMaxRows = 200

// ItemMore is the Kind of a "more" row in Review your day.
const ItemMore = "more"

// chromeRowName names a Chrome row (ItemChrome) as the Record does: "Chrome (other pages)" for off-task
// Chrome time before the extension connects, "Chrome (essential pages)" for the few seconds it is waited
// for, and Study Guard's own window by its name.
func chromeRowName(name string, b Bucket) string {
	if name != ChromeItem {
		return name
	}
	if b == BEssential {
		return "Chrome (essential pages)"
	}
	return "Chrome (other pages)"
}

// DayReview lists today's apps, sites and files by time, study, essential and off-task alike, so each can be
// corrected with MarkSite (sites and programs; a file can't be marked). Chrome time that isn't tied to a
// site (the extension not connected yet) has its own row that can't be marked, so the rows add up to the
// day's totals. Past ReviewMaxRows rows, the rest of each bucket is one "more" row.
func (e *Engine) DayReview() []ReviewRow {
	e.mu.Lock()
	defer e.mu.Unlock()
	marked := map[string]bool{}
	for _, m := range e.S.Day.Marked {
		marked[m] = true
	}
	var rows []ReviewRow
	for k, ms := range e.S.Day.Items {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) != 3 || ms <= 0 {
			continue
		}
		b, kind, name := Bucket(parts[0]), parts[1], parts[2]
		if kind == ItemChrome && name == OursItem {
			kind = ItemOurs // booked before round 5 as a Chrome row
		}
		disp, can := name, false
		switch kind {
		case ItemApp:
			disp, can = DisplayName(name), e.canMarkStudy(name)
		case ItemSite:
			can = e.canMarkStudy(name)
		case ItemChrome:
			disp = chromeRowName(name, b)
		case ItemOurs:
			disp = OursItem
		case ItemFile:
			// listed, never marked: a file's rule is its folder or its name
		default:
			continue
		}
		why := e.itemWhy(k, b, kind, name)
		if i := findRow(rows, name, kind, b); i >= 0 {
			rows[i].Ms += ms // an old Chrome row and a new one for the same window
			rows[i].Seconds = rows[i].Ms / 1000
			continue
		}
		rows = append(rows, ReviewRow{Name: name, Kind: kind, Display: disp, Bucket: b, Seconds: ms / 1000, Ms: ms, Marked: marked[name], CanMarkStudy: can, Why: why})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Ms != rows[j].Ms {
			return rows[i].Ms > rows[j].Ms
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Bucket < rows[j].Bucket
	})
	if len(rows) <= ReviewMaxRows {
		return rows
	}
	// Keep the longest, leaving room for one "more" row per bucket that has any left over.
	rest := map[Bucket]*ReviewRow{}
	var order []Bucket
	keep := ReviewMaxRows
	for {
		seen := map[Bucket]bool{}
		for _, r := range rows[keep:] {
			seen[r.Bucket] = true
		}
		if keep+len(seen) <= ReviewMaxRows {
			break
		}
		keep--
	}
	for _, r := range rows[keep:] {
		m := rest[r.Bucket]
		if m == nil {
			m = &ReviewRow{Kind: ItemMore, Bucket: r.Bucket}
			rest[r.Bucket] = m
			order = append(order, r.Bucket)
		}
		m.Ms += r.Ms
		m.Count++
	}
	out := append([]ReviewRow(nil), rows[:keep]...)
	for _, b := range order {
		m := rest[b]
		m.Seconds = m.Ms / 1000
		m.Display = fmt.Sprintf("%d more items", m.Count)
		m.Why = "too many to list here: see Record"
		out = append(out, *m)
	}
	return out
}

// itemWhy is the reason for an item of the day review: the engine's own, as booked with its time; for a
// day booked before reasons were kept, the item's latest stretch in the record, or how its rule sorts it now.
func (e *Engine) itemWhy(key string, b Bucket, kind, name string) string {
	if w := e.S.Day.ItemWhy[key]; w != "" {
		return w
	}
	if kind == ItemOurs {
		return WhyOurs
	}
	label := name
	if kind == ItemApp {
		label = appLabel(name)
	}
	segs := e.S.Day.Segments
	for i := len(segs) - 1; i >= 0; i-- {
		if sg := segs[i]; sg.Bucket == b && sg.Why != "" && (sg.Label == label || sg.Label == name) {
			return CanonWhy(sg.Why)
		}
	}
	var v Verdict
	switch kind {
	case ItemSite:
		v = e.cls.ClassifyURL("https://"+name+"/", "")
	case ItemApp:
		v = e.cls.ClassifyApp(name, "")
	default:
		return ""
	}
	if Bucket(v.Cat) == b {
		return v.Why
	}
	return ""
}

// findRow: the index of the row for that name, kind and bucket, or -1.
func findRow(rows []ReviewRow, name, kind string, b Bucket) int {
	for i, r := range rows {
		if r.Name == name && r.Kind == kind && r.Bucket == b {
			return i
		}
	}
	return -1
}

// Info is what /api/info reports for the watchdog's heartbeat copy.
type Info struct {
	Day    string    `json:"day"`    // the current study day
	OffSec int       `json:"offSec"` // off-task plus charged untracked seconds today (rounded down)
	Tick   time.Time `json:"tick"`   // the Windows clock at the last engine step (zero before the first)
}

// Info returns the current day, off-task seconds used and the time of the last tick.
func (e *Engine) Info() Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	return Info{Day: e.S.Day.Day, OffSec: int(e.S.Day.OffUsedMs() / 1000), Tick: e.lastWall}
}
