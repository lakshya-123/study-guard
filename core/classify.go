package core

import (
	"net/url"
	"os"
	"path"
	"strings"
)

// Verdict is how one window, tab or sound is sorted.
type Verdict struct {
	Cat      Category `json:"cat"`
	Subject  string   `json:"subject,omitempty"`
	Label    string   `json:"label"`
	RuleID   string   `json:"ruleId,omitempty"`
	CapMin   int      `json:"capMin,omitempty"`
	LogTitle bool     `json:"logTitle,omitempty"`
	Why      string   `json:"why,omitempty"`
	Kind     string   `json:"kind,omitempty"` // "site", "app", "file", "chrome" or "ours": what Name is
	Name     string   `json:"name,omitempty"` // host without www., program file name, or file name
	// Display is Label as shown ("VLC media player"); filled in the snapshot's current action.
	Display string `json:"display,omitempty"`
}

// What a Verdict's Name is.
const (
	ItemSite = "site"
	ItemApp  = "app"
	ItemFile = "file"
	// ItemChrome is Chrome time Study Guard couldn't tie to a site: Chrome before the extension connects (or
	// a window it can't see). Name is "Chrome". It is listed in Review your day so the rows add up, and it
	// can never be marked.
	ItemChrome = "chrome"
	// ItemOurs is Study Guard's own window, whatever shows it: the app window in Chrome, its pages in a tab,
	// the extension's pages and the native windows of studyguard.exe. Name is "Study Guard". It is always
	// essential, listed in Review your day, and can never be marked or changed on Rules.
	ItemOurs = "ours"
)

// The names of ItemChrome and ItemOurs rows.
const (
	ChromeItem = "Chrome"
	OursItem   = "Study Guard"
)

// oursVerdict is how Study Guard's own window counts: essential, never a Chrome page or a program row.
func oursVerdict() Verdict {
	return Verdict{Cat: CatEssential, Label: OursItem, Why: WhyOurs, Kind: ItemOurs, Name: OursItem}
}

// Our own pieces, never counted and never blocked.
// ExtensionID is set in extid.go, generated from the extension key by build.sh.

var builtinEssentialApps = map[string]bool{
	"studyguard.exe": true, "sgsvc.exe": true,
	"explorer.exe": true, "systemsettings.exe": true, "taskmgr.exe": true, "lockapp.exe": true,
	"searchhost.exe": true, "searchapp.exe": true, "searchui.exe": true, "startmenuexperiencehost.exe": true,
	"shellexperiencehost.exe": true, "consent.exe": true, "credentialuibroker.exe": true,
	"textinputhost.exe": true, "logonui.exe": true, "dwm.exe": true, "applicationframehost.exe": true,
	"shellhost.exe": true, "rundll32.exe": true, "openwith.exe": true, "pickerhost.exe": true,
	"winver.exe": true, "mmc.exe": true, "control.exe": true, "msiexec.exe": true,
	// Windows' own helpers that pop up by themselves.
	"sechealthui.exe": true, "smartscreen.exe": true, "snippingtool.exe": true, "screenclippinghost.exe": true,
}

// isBuiltinEssential: one of Windows' own programs (or ours). MusNotification*.exe are update prompts.
func isBuiltinEssential(exe string) bool {
	return builtinEssentialApps[exe] || (strings.HasPrefix(exe, "musnotification") && strings.HasSuffix(exe, ".exe"))
}

// systemDirs are the folders a built-in Windows program must run from to count as Essential: a browser
// renamed to explorer.exe somewhere else is just an unknown program. Lower case, forward slashes.
var systemDirs = func() []string {
	env := func(k, def string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return def
	}
	win := normPath(env("SystemRoot", env("WINDIR", `C:\Windows`)))
	pf := normPath(env("ProgramW6432", env("ProgramFiles", `C:\Program Files`)))
	out := []string{strings.TrimSuffix(win, "/") + "/", strings.TrimSuffix(pf, "/") + "/windowsapps/", strings.TrimSuffix(pf, "/") + "/study guard/"}
	if win != "c:/windows" {
		out = append(out, "c:/windows/")
	}
	return out
}()

// systemPathOK: does a program path lie in Windows' own folders (or ours)? An unknown path ("") is
// accepted, so a program Windows won't describe is never punished for it.
func systemPathOK(p string) bool {
	if strings.TrimSpace(p) == "" {
		return true
	}
	np := normPath(p)
	np = strings.TrimPrefix(strings.TrimPrefix(np, "/?/"), "/??/") // \\?\C:\... and \??\C:\...
	if strings.Contains(np, "/../") || strings.Contains(np, "/./") {
		return false
	}
	for _, d := range systemDirs {
		if strings.HasPrefix(np, d) {
			return true
		}
	}
	return false
}

// chromePages are the chrome:// pages that count as Essential. Any other (chrome://dino, the built-in
// game, included) counts as off-task.
var chromePages = map[string]bool{
	"newtab": true, "new-tab-page": true, "new-tab-page-third-party": true,
	"downloads": true, "settings": true, "extensions": true,
}

// Browsers other than Chrome. Off-task unless a rule says otherwise; listed so the label is clear.
var otherBrowsers = map[string]string{
	"msedge.exe": "Microsoft Edge", "firefox.exe": "Firefox", "brave.exe": "Brave", "opera.exe": "Opera",
	"vivaldi.exe": "Vivaldi", "iexplore.exe": "Internet Explorer", "browser.exe": "Yandex", "arc.exe": "Arc",
}

const ChromeExe = "chrome.exe"

// Classifier sorts things using one set of settings.
type Classifier struct {
	S          Settings
	StudyFiles map[string]bool // lower-case file names found in study folders
	UIPorts    []int
}

// splitURL turns "https://www.x.com/a/b?q#f" into host "www.x.com" and path "/a/b".
func splitURL(raw string) (scheme, host, p string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", ""
	}
	scheme = strings.ToLower(u.Scheme)
	host = strings.ToLower(u.Hostname())
	p = u.EscapedPath()
	if dp, err := url.PathUnescape(p); err == nil {
		p = dp
	}
	if p == "" {
		p = "/"
	}
	if scheme == "file" {
		host = ""
		p = u.Path
	}
	return
}

// glob matches s against pattern where * matches any run of characters (slashes included).
func glob(pattern, s string) bool {
	// iterative wildcard match
	pi, si, star, mark := 0, 0, -1, 0
	for si < len(s) {
		if pi < len(pattern) && pattern[pi] != '*' && pattern[pi] == s[si] {
			pi++
			si++
		} else if pi < len(pattern) && pattern[pi] == '*' {
			star = pi
			mark = si
			pi++
		} else if star >= 0 {
			pi = star + 1
			mark++
			si = mark
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

// SiteMatch: does a site pattern match host+path? Returns a specificity score (0 = no match).
// Pattern forms: "claude.ai/artifact/*", "*.thehindu.com/*", "example.com" (whole site).
func SiteMatch(pattern, host, p string) int {
	pat := strings.ToLower(strings.TrimSpace(pattern))
	pat = strings.TrimPrefix(strings.TrimPrefix(pat, "https://"), "http://")
	if pat == "" || host == "" {
		return 0
	}
	hp, pp := pat, "/*"
	if i := strings.Index(pat, "/"); i >= 0 {
		hp, pp = pat[:i], pat[i:]
	}
	h := strings.TrimPrefix(host, "www.")
	switch {
	case strings.HasPrefix(hp, "*."):
		base := strings.TrimPrefix(strings.TrimPrefix(hp, "*."), "www.")
		if h != base && !strings.HasSuffix(h, "."+base) {
			return 0
		}
	default:
		if strings.TrimPrefix(hp, "www.") != h {
			return 0
		}
	}
	lp := strings.ToLower(p)
	if !glob(pp, lp) && !(strings.HasSuffix(pp, "/*") && lp+"/" == strings.TrimSuffix(pp, "*")) {
		return 0
	}
	return len(strings.ReplaceAll(pat, "*", "")) + 1
}

// GuessSubject picks a subject from the title (and url) using the keyword lists.
func (c Classifier) GuessSubject(text string) string {
	t := strings.ToLower(text)
	best, bestLen := "", 0
	for subj, words := range c.S.Keywords {
		for _, w := range words {
			w = strings.ToLower(strings.TrimSpace(w))
			if w == "" {
				continue
			}
			if containsWord(t, w) && len(w) > bestLen {
				best, bestLen = subj, len(w)
			}
		}
	}
	if best == "" {
		return "General"
	}
	return best
}

func containsWord(t, w string) bool {
	for i := 0; ; {
		j := strings.Index(t[i:], w)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !isAlnum(t[j-1])
		after := j+len(w) >= len(t) || !isAlnum(t[j+len(w)])
		if before && after {
			return true
		}
		i = j + 1
		if i >= len(t) {
			return false
		}
	}
}

func isAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z')
}

func (c Classifier) isOurUI(host, p string, port string) bool {
	if host != "127.0.0.1" && host != "localhost" {
		return false
	}
	for _, x := range c.UIPorts {
		if port == itoa(x) {
			return true
		}
	}
	return false
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	b := []byte{}
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// ClassifyURL sorts one Chrome tab.
func (c Classifier) ClassifyURL(raw, title string) Verdict {
	raw = strings.TrimSpace(raw)
	scheme, host, p := splitURL(raw)
	switch {
	case raw == "" || raw == "about:blank" || scheme == "about":
		return Verdict{Cat: CatEssential, Label: "Empty tab", Why: "Essential: an empty tab"}
	case scheme == "chrome" || scheme == "edge":
		if chromePages[host] {
			return Verdict{Cat: CatEssential, Label: "Chrome page", Why: "Essential: Chrome's own page"}
		}
		return Verdict{Cat: CatOffTask, Label: "Chrome page: " + host, Why: WhyNotListed}
	case scheme == "chrome-extension":
		if host == ExtensionID {
			return oursVerdict()
		}
		return Verdict{Cat: CatOffTask, Label: "Extension page", Why: WhyNotListed}
	case scheme == "devtools" || scheme == "view-source":
		return Verdict{Cat: CatOffTask, Label: "Developer tools", Why: WhyNotListed}
	case scheme == "file":
		return c.classifyFile(p, title)
	}
	if u, err := url.Parse(raw); err == nil && c.isOurUI(host, p, u.Port()) {
		return oursVerdict()
	}
	if host == "www.google.com" && strings.HasPrefix(p, "/_/chrome/newtab") {
		return Verdict{Cat: CatEssential, Label: "New tab", Why: "Essential: Chrome's new tab page"}
	}
	var best *Rule
	bestScore := 0
	for i := range c.S.Rules {
		r := &c.S.Rules[i]
		if !r.Enabled || r.Kind != KindSite {
			continue
		}
		if sc := SiteMatch(r.Pattern, host, p); sc > bestScore {
			best, bestScore = r, sc
		}
	}
	label := strings.TrimPrefix(host, "www.")
	if best == nil {
		return Verdict{Cat: CatOffTask, Label: label, Why: WhyNotListed, Kind: ItemSite, Name: label}
	}
	v := Verdict{Cat: best.Cat, Label: label, RuleID: best.ID, CapMin: best.CapMin, LogTitle: best.LogTitles, Kind: ItemSite, Name: label}
	if best.Cat == CatStudy {
		v.Subject = best.Subject
		if v.Subject == "" {
			v.Subject = c.GuessSubject(title + " " + host + p)
		}
	}
	v.Why = ruleWhy(*best)
	return v
}

// WhyOurs is the reason shown for Study Guard's own windows and pages.
const WhyOurs = "Study Guard's own window · always essential"

// One reason per kind of item, in every Go text (the Record's stretches and Review your day alike). Reasons
// are lower-case phrases; a screen starts them with a capital letter and changes nothing else.
const (
	WhyWindows     = "part of Windows"       // File Explorer, Settings, Task Manager, ...
	WhyOffTaskList = "on your off-task list" // youtube.com, Claude chat, Notepad, a site marked not study
	WhyNotListed   = "not on your study list"
)

// CanonWhy turns a reason saved by an older version into today's wording for the same thing, so a day that
// spans an update gives one reason per item.
func CanonWhy(w string) string {
	switch w {
	case "Essential: part of Windows":
		return WhyWindows
	case "on your list as off-task":
		return WhyOffTaskList
	}
	return w
}

// ruleWhy says which rule on the study list decided: "matches claude.ai/artifact/*", "Essential: Calculator".
func ruleWhy(r Rule) string {
	switch r.Cat {
	case CatOffTask:
		return WhyOffTaskList
	case CatEssential:
		if r.Kind == KindApp {
			if n := strings.TrimSpace(r.Note); n != "" {
				return "Essential: " + n
			}
			return "Essential: on your list"
		}
		return "Essential: matches " + r.Pattern
	}
	if r.Kind == KindApp {
		return "on your study list: " + r.Pattern
	}
	return "matches " + r.Pattern
}

func (c Classifier) classifyFile(p, title string) Verdict {
	np := normPath(p)
	name := path.Base(np)
	for _, f := range c.S.StudyFolders {
		nf := normPath(f)
		if nf != "" && (strings.HasPrefix(np, strings.TrimSuffix(nf, "/")+"/")) {
			return Verdict{Cat: CatStudy, Label: name, Subject: c.GuessSubject(name + " " + title), RuleID: "folder", Kind: ItemFile, Name: name, Why: "in a study folder"}
		}
	}
	if c.S.AnyPdfStudy && strings.HasSuffix(np, ".pdf") {
		return Verdict{Cat: CatStudy, Label: name, Subject: c.GuessSubject(name + " " + title), RuleID: "anypdf", Kind: ItemFile, Name: name, Why: "any PDF counts as study"}
	}
	return Verdict{Cat: CatOffTask, Label: name, Why: "file is not in a study folder", Kind: ItemFile, Name: name}
}

// normPath lower-cases a Windows or URL path and uses forward slashes: "/C:/Study/x.pdf" -> "c:/study/x.pdf".
func normPath(p string) string {
	p = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	p = strings.TrimPrefix(p, "file:///")
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return p
}

// ClassifyApp sorts a desktop window by its program and title (Chrome is handled through the extension).
func (c Classifier) ClassifyApp(exe, title string) Verdict { return c.ClassifyAppAt(exe, "", title) }

// ClassifyAppAt sorts a desktop window by its program, the program's full path ("" if unknown) and title.
// Windows' own programs count as Essential only when they run from Windows' folders.
func (c Classifier) ClassifyAppAt(exe, exePath, title string) Verdict {
	e := strings.ToLower(strings.TrimSpace(exe))
	if e == "" {
		return Verdict{Cat: "", Label: "Unknown program"}
	}
	if isBuiltinEssential(e) && systemPathOK(exePath) {
		if isOurs(e) {
			return oursVerdict()
		}
		return Verdict{Cat: CatEssential, Label: appLabel(e), Kind: ItemApp, Name: e, Why: WhyWindows}
	}
	tl := strings.ToLower(title)
	for _, pa := range c.S.PdfApps {
		if pa != e {
			continue
		}
		for f := range c.StudyFiles {
			if len(f) >= 5 && strings.Contains(tl, f) {
				return Verdict{Cat: CatStudy, Label: f, Subject: c.GuessSubject(f + " " + title), RuleID: "folder", Kind: ItemFile, Name: f, Why: "a file from a study folder"}
			}
		}
		if c.S.AnyPdfStudy && strings.Contains(tl, ".pdf") {
			return Verdict{Cat: CatStudy, Label: title, Subject: c.GuessSubject(title), RuleID: "anypdf", Kind: ItemApp, Name: e, Why: "any PDF counts as study"}
		}
		// A PDF named after a study subject ("Polity notes.pdf" is GA) counts as study, under that subject,
		// while the pdfNameStudy setting is on. Other PDFs follow the program's own rule: not every PDF is study.
		if f := pdfName(title); f != "" && c.S.PdfNameStudy {
			if subj := c.GuessSubject(strings.TrimSuffix(strings.ToLower(f), ".pdf")); subj != "General" {
				return Verdict{Cat: CatStudy, Label: f, Subject: subj, RuleID: "pdfname", Kind: ItemFile, Name: f, Why: "a PDF named after a study subject (" + subj + ")"}
			}
		}
	}
	for i := range c.S.Rules {
		r := c.S.Rules[i]
		if !r.Enabled || r.Kind != KindApp || r.Pattern != e {
			continue
		}
		v := Verdict{Cat: r.Cat, Label: appLabel(e), RuleID: r.ID, CapMin: r.CapMin, LogTitle: r.LogTitles, Kind: ItemApp, Name: e}
		if r.Cat == CatStudy {
			v.Subject = r.Subject
			if v.Subject == "" {
				v.Subject = c.GuessSubject(title)
			}
		}
		v.Why = ruleWhy(r)
		return v
	}
	if isBuiltinEssential(e) {
		return Verdict{Cat: CatOffTask, Label: appLabel(e), Why: "a Windows program name, run from outside Windows' folders", Kind: ItemApp, Name: e}
	}
	return Verdict{Cat: CatOffTask, Label: appLabel(e), Why: WhyNotListed, Kind: ItemApp, Name: e}
}

// pdfName is the PDF file name a PDF reader's window title shows ("Polity notes.pdf - SumatraPDF" ->
// "Polity notes.pdf"), or "" when the title names no PDF.
func pdfName(title string) string {
	parts := []string{title}
	for _, sep := range []string{" - ", " – ", " — ", " | "} {
		var next []string
		for _, p := range parts {
			next = append(next, strings.Split(p, sep)...)
		}
		parts = next
	}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p = strings.TrimSpace(strings.TrimPrefix(p, "*")); len(p) > 4 && strings.HasSuffix(strings.ToLower(p), ".pdf") {
			return p
		}
	}
	return ""
}

func appLabel(e string) string {
	if n, ok := otherBrowsers[e]; ok {
		return n
	}
	return strings.TrimSuffix(e, ".exe")
}

// ChromeTitleMatches: does the Windows title of a Chrome window belong to the tab the extension says is focused?
func ChromeTitleMatches(windowTitle, tabTitle string) bool {
	w := strings.TrimSpace(windowTitle)
	t := strings.TrimSpace(tabTitle)
	if w == "" {
		return true // Windows gave no title: nothing to compare
	}
	if t == "" {
		// An empty tab title never vouches for a window (a forged report could match anything).
		// A page that is still loading gets the short mismatch grace instead.
		return false
	}
	for _, suf := range []string{" - Google Chrome", " – Google Chrome", " - Chromium"} {
		if i := strings.LastIndex(w, suf); i >= 0 {
			w = w[:i]
		}
	}
	w, t = strings.TrimSpace(w), strings.TrimSpace(t)
	// Profile names can be added after the title: "Title - Work". Long titles get cut.
	return strings.HasPrefix(w, t) || strings.HasPrefix(t, w) || strings.Contains(w, t)
}
