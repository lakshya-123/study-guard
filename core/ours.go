package core

import (
	"net/url"
	"strings"
	"time"
)

// Study Guard's own screens run in Chrome (a --app window the agent opens), so "the program in front is
// studyguard.exe" isn't enough to know that Study Guard itself is in front. Its own window must count as
// Essential, never off-task, and must never pause offline study. It is recognised by, in order:
//
//  1. the extension: the focused tab (matching the window's title) is Study Guard's page, that is
//     http://127.0.0.1 or localhost, on the port our server listens on, path "/" or "/index.html". This
//     also covers the page opened in a normal Chrome tab. When the extension names another page, that
//     settles it: the window isn't ours, whatever its title.
//  2. without a word from the extension (not connected yet, or it doesn't list the window): a Chrome
//     window whose title has the form of our --app window ("Study Guard", "Today · Study Guard", or our
//     page's own address while it loads; an app window's title has no " - Google Chrome") AND that the
//     agent opened: it appeared within appClaimFor of AppOpened, or it was claimed so before (by window
//     handle). A normal tab or a page that only calls itself "Study Guard" is never claimed this way.

// appClaimFor: how long after the agent opens our window a new window with our title is taken as it
// (Chrome may take a while to start).
const appClaimFor = 90 * time.Second

// maxOurWindows: window handles remembered as Study Guard's own.
const maxOurWindows = 16

// AppOpened tells the engine that the agent just asked Chrome to open Study Guard's own window.
func (e *Engine) AppOpened(mono time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.appOpenedAt, e.appOpened = mono, true
}

// isOurPage: is this address Study Guard's own page (not just any page on 127.0.0.1)?
func (c Classifier) isOurPage(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || strings.ToLower(u.Scheme) != "http" || u.User != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h != "127.0.0.1" && h != "localhost" {
		return false
	}
	if p := u.EscapedPath(); p != "" && p != "/" && p != "/index.html" {
		return false
	}
	return c.ourPort(u.Port())
}

func (c Classifier) ourPort(port string) bool {
	for _, x := range c.UIPorts {
		if x > 0 && port == itoa(x) {
			return true
		}
	}
	return false
}

// appTitle: does a Chrome window title have the form of our --app window?
func (c Classifier) appTitle(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	for _, suf := range []string{"Google Chrome", "Chromium"} {
		if strings.HasSuffix(t, suf) {
			return false // a normal tab: "<page title> - Google Chrome"
		}
	}
	const name = "Study Guard"
	if t == name {
		return true
	}
	for _, sep := range []string{" · ", " - ", " – ", " — ", " | ", ": "} {
		if strings.HasPrefix(t, name+sep) || strings.HasSuffix(t, sep+name) {
			return true
		}
	}
	// While the page loads, Chrome shows its address: "127.0.0.1:47615/#setup".
	addr := strings.TrimPrefix(t, "http://")
	for _, host := range []string{"127.0.0.1:", "localhost:"} {
		if rest, ok := strings.CutPrefix(addr, host); ok {
			port := rest
			if i := strings.IndexAny(rest, "/?#"); i >= 0 {
				port = rest[:i]
			}
			return c.ourPort(port)
		}
	}
	return false
}

// ourChromeWindow decides whether the Chrome window in front is Study Guard's own (see the top of this file).
func (e *Engine) ourChromeWindow(o Obs) bool {
	if o.Locked || !strings.EqualFold(o.Fg.Exe, ChromeExe) {
		return false
	}
	appForm := e.cls.appTitle(o.Fg.Title)
	if !e.browserStale(o) {
		if t := e.focusedTab(); t != nil && ChromeTitleMatches(o.Fg.Title, t.Title) {
			if t.Incognito || !e.cls.isOurPage(t.URL) {
				return false
			}
			if appForm {
				e.claimWindow(o.Fg.Hwnd)
			}
			return true
		}
	}
	if !appForm || o.Fg.Hwnd == 0 {
		return false
	}
	if e.ourWins[o.Fg.Hwnd] {
		return true
	}
	if e.appOpened && o.Mono >= e.appOpenedAt && o.Mono-e.appOpenedAt <= appClaimFor {
		e.claimWindow(o.Fg.Hwnd)
		return true
	}
	return false
}

func (e *Engine) claimWindow(h uint64) {
	if h == 0 || e.ourWins[h] {
		return
	}
	if e.ourWins == nil || len(e.ourWins) >= maxOurWindows {
		e.ourWins = map[uint64]bool{}
	}
	e.ourWins[h] = true
}
