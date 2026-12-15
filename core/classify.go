package core

import (
	"net/url"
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
		return Verdict{Cat: CatEssential, Label: "Empty tab"}
	case scheme == "chrome" || scheme == "edge":
		return Verdict{Cat: CatEssential, Label: "Chrome page"}
	case scheme == "chrome-extension":
		if host == ExtensionID {
			return Verdict{Cat: CatEssential, Label: "Study Guard"}
		}
		return Verdict{Cat: CatOffTask, Label: "Extension page", Why: "not on your study list"}
	case scheme == "devtools" || scheme == "view-source":
		return Verdict{Cat: CatOffTask, Label: "Developer tools", Why: "not on your study list"}
	case scheme == "file":
		return c.classifyFile(p, title)
	}
	if u, err := url.Parse(raw); err == nil && c.isOurUI(host, p, u.Port()) {
		return Verdict{Cat: CatEssential, Label: "Study Guard"}
	}
	if host == "www.google.com" && strings.HasPrefix(p, "/_/chrome/newtab") {
		return Verdict{Cat: CatEssential, Label: "New tab"}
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
		return Verdict{Cat: CatOffTask, Label: label, Why: "not on your study list"}
	}
	v := Verdict{Cat: best.Cat, Label: label, RuleID: best.ID, CapMin: best.CapMin, LogTitle: best.LogTitles}
	if best.Cat == CatStudy {
		v.Subject = best.Subject
		if v.Subject == "" {
			v.Subject = c.GuessSubject(title + " " + host + p)
		}
	}
	if best.Cat == CatOffTask {
		v.Why = "on your list as off-task"
	}
	return v
}

func (c Classifier) classifyFile(p, title string) Verdict {
	np := normPath(p)
	name := path.Base(np)
	for _, f := range c.S.StudyFolders {
		nf := normPath(f)
		if nf != "" && (strings.HasPrefix(np, strings.TrimSuffix(nf, "/")+"/")) {
			return Verdict{Cat: CatStudy, Label: name, Subject: c.GuessSubject(name + " " + title), RuleID: "folder"}
		}
	}
	if c.S.AnyPdfStudy && strings.HasSuffix(np, ".pdf") {
		return Verdict{Cat: CatStudy, Label: name, Subject: c.GuessSubject(name + " " + title), RuleID: "anypdf"}
	}
	return Verdict{Cat: CatOffTask, Label: name, Why: "file is not in a study folder"}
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
func (c Classifier) ClassifyApp(exe, title string) Verdict {
	e := strings.ToLower(strings.TrimSpace(exe))
	if e == "" {
		return Verdict{Cat: "", Label: "Unknown program"}
	}
	if builtinEssentialApps[e] {
		return Verdict{Cat: CatEssential, Label: appLabel(e)}
	}
	tl := strings.ToLower(title)
	for _, pa := range c.S.PdfApps {
		if pa != e {
			continue
		}
		for f := range c.StudyFiles {
			if len(f) >= 5 && strings.Contains(tl, f) {
				return Verdict{Cat: CatStudy, Label: f, Subject: c.GuessSubject(f + " " + title), RuleID: "folder"}
			}
		}
		if c.S.AnyPdfStudy && strings.Contains(tl, ".pdf") {
			return Verdict{Cat: CatStudy, Label: title, Subject: c.GuessSubject(title), RuleID: "anypdf"}
		}
	}
	for i := range c.S.Rules {
		r := c.S.Rules[i]
		if !r.Enabled || r.Kind != KindApp || r.Pattern != e {
			continue
		}
		v := Verdict{Cat: r.Cat, Label: appLabel(e), RuleID: r.ID, CapMin: r.CapMin, LogTitle: r.LogTitles}
		if r.Cat == CatStudy {
			v.Subject = r.Subject
			if v.Subject == "" {
				v.Subject = c.GuessSubject(title)
			}
		}
		if r.Cat == CatOffTask {
			v.Why = "on your list as off-task"
		}
		return v
	}
	return Verdict{Cat: CatOffTask, Label: appLabel(e), Why: "not on your study list"}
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
	if w == "" || t == "" {
		return true // nothing to compare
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
