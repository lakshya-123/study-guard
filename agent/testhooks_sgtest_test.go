//go:build sgtest

package agent

import (
	"encoding/json"
	"testing"
	"time"

	"studyguard/core"
)

// Every scenario is made by the engine and leaves the agent in the state it promises.
func TestScenariosMakeTheirState(t *testing.T) {
	TestHooksOn = true
	defer func() { TestHooksOn = false }()
	testc = newTestCtl()
	dir, store := setup(t)
	now := time.Date(2026, 12, 15, 20, 30, 0, 0, ist)
	f := newFake("a", &fakeLock{}, now)
	a := New(f, store, ist, quiet(), dir, "")
	a.Scan = func([]string) map[string]bool { return map[string]bool{} }
	run(a, f, 3*time.Second)
	if testc.a != a {
		t.Fatal("hooks not on")
	}
	if len(f.opened) != 0 {
		t.Fatalf("the first run opened %v", f.opened)
	}
	min := func(ms int64) float64 { return float64(ms) / 60000 }
	near := func(name string, got, want, tol float64) {
		t.Helper()
		if got < want-tol || got > want+tol {
			t.Errorf("%s = %.1f, want %.1f ± %.1f", name, got, want, tol)
		}
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			began := time.Now()
			testc.run(testReq{id: 1, name: sc.name, done: make(chan struct{})})
			st := testc.status
			if st.State != "done" {
				t.Fatalf("status %+v", st)
			}
			if d := time.Since(began); d > 8*time.Second {
				t.Errorf("took %s: the HTTP answer would come too late", d)
			}
			run(a, f, 5*time.Second)
			if sc.paused {
				if a.Engine() != nil {
					t.Fatal("still holding the data")
				}
				return
			}
			e := a.Engine()
			if e == nil {
				t.Fatal("no engine")
			}
			sn := e.Snap(f.mono)
			b, _ := json.Marshal(testc.state())
			t.Logf("%s (%d ticks, %s): %s", sc.name, st.Ticks, time.Since(began).Round(time.Millisecond), b)
			if sn.Day != "2026-12-15" {
				t.Errorf("day %s", sn.Day)
			}
			watchOnly := sc.name == "first-run" || sc.name == "watch-only-review"
			if sn.WatchOnly != watchOnly {
				t.Errorf("watch-only %v", sn.WatchOnly)
			}
			if sn.ExtConnected == (sc.name == "first-run") {
				t.Errorf("extension connected %v", sn.ExtConnected)
			}
			days := e.Week(7)
			saved := 0
			for _, d := range days {
				if d.Saved {
					saved++
				}
			}
			if !watchOnly && saved != 7 {
				t.Errorf("%d of 7 days saved", saved)
			}
			switch sc.name {
			case "first-run":
				// Study Guard's own window is in front: Essential, as in the real program (not Chrome off-task).
				if sn.Current.Bucket != core.BEssential || sn.Current.Now.Label != "Study Guard" || sn.Current.Now.Why != core.WhyOurs {
					t.Errorf("now %+v", sn.Current)
				}
			case "watch-only-review":
				if n := len(e.DayReview()); n < 10 {
					t.Errorf("%d review rows", n)
				}
			case "normal-day", "paused":
				near("study", min(sn.Ms[core.BStudy]), 300, 3)
				near("self-reported", min(sn.SelfMs), 20, 1)
				near("off-task used", min(sn.OffUsedMs), 12, 1)
				near("untracked", min(sn.Ms[core.BUntracked]), 3, 0.5)
				near("lost (fault)", min(sn.FaultMs), 6, 0.5)
				near("essential", min(sn.Ms[core.BEssential]), 18, 1)
				near("away", min(sn.Ms[core.BAway]), 35, 2)
				if sn.Blocking || sn.Current.Bucket != core.BStudy || f.tray != TrayStudy {
					t.Errorf("blocking %v, now %+v, tray %s", sn.Blocking, sn.Current, f.tray)
				}
			case "near-limit":
				near("off-task used", min(sn.OffUsedMs), 24, 1)
				if sn.Blocking {
					t.Error("blocking")
				}
			case "blocked":
				if !sn.Blocking || sn.BlockReason != "limit" || f.tray != TrayBlock {
					t.Errorf("blocking %v %q, tray %s", sn.Blocking, sn.BlockReason, f.tray)
				}
				if _, err := testc.control("fg", "POST", map[string]any{"fg": "offtask-app"}); err != nil {
					t.Fatal(err)
				}
				run(a, f, 4*time.Second)
				if _, ok := f.shown["block"]; !ok {
					t.Errorf("no block window: %v", f.shown)
				}
				testc.control("fg", "POST", map[string]any{"fg": "study"})
				run(a, f, 4*time.Second)
				if _, ok := f.shown["block"]; ok {
					t.Error("block window stayed")
				}
			case "focus-block":
				if sn.FocusUntil == nil || sn.BlockReason != "focus" {
					t.Errorf("focus %v %q", sn.FocusUntil, sn.BlockReason)
				} else {
					near("focus left", sn.FocusUntil.Sub(sn.Now).Minutes(), 38, 1)
				}
			case "offline-timer":
				if sn.Offline == nil || sn.Offline.Paused || f.shown["offline"].Title != "Offline study: Quant" {
					t.Errorf("offline %+v, window %+v", sn.Offline, f.shown["offline"])
				}
			case "offline-check":
				if sn.Offline == nil || f.shown[WinOfflineCheck].Title != "Still studying Quant?" {
					t.Errorf("offline %+v, window %+v", sn.Offline, f.shown["offline"])
				}
			case "away-prompt":
				if sn.Prompt == nil || f.shown["away"].Title == "" {
					t.Errorf("prompt %+v, windows %v", sn.Prompt, f.shown)
				} else {
					near("away for", min(sn.Prompt.Ms), 13, 1)
				}
			case "pending-settings":
				if sn.Pending == nil || sn.Pending.LimitMin != 45 || sn.LimitMin != 30 {
					t.Errorf("pending %+v, limit %d", sn.Pending, sn.LimitMin)
				}
			case "goal-reached":
				if sn.Ms[core.BStudy] < 12*3600000 {
					t.Errorf("study %.0f min", min(sn.Ms[core.BStudy]))
				}
			case "pass-open":
				if sn.PassUntil == nil || sn.Blocking {
					t.Errorf("pass %v, blocking %v", sn.PassUntil, sn.Blocking)
				}
			case "over-limit-remind":
				near("off-task used", min(sn.OffUsedMs), 34, 1.5)
				if sn.Blocking || sn.Settings.Mode != core.ModeRemind || sn.OffLeftMin != 0 {
					t.Errorf("blocking %v, mode %q, left %d", sn.Blocking, sn.Settings.Mode, sn.OffLeftMin)
				}
				// An off-task page gets the strip (the red pill), not the block page.
				dec := e.Browser(core.BrowserReport{FocusedWindow: 1, Tabs: []core.Tab{{ID: 7, WindowID: 1, URL: "https://www.youtube.com/watch?v=1", Title: "x", Active: true}}}, f.mono)
				if len(dec) != 1 || dec[0].Do != "strip" {
					t.Errorf("decision %+v", dec)
				}
			}
		})
	}
	// realopen: off by default (no Chrome window at first run); on, the tray's Open really opens.
	a.OnMenu(MenuOpen)
	if n := len(f.opened); n != 0 {
		t.Errorf("opened %d windows with realopen off", n)
	}
	if _, err := testc.control("realopen", "POST", map[string]any{"on": true}); err != nil || !testc.realOpen {
		t.Fatalf("realopen: %v", err)
	}
	later := time.Now().Add(10 * time.Second)
	a.Clock = func() time.Time { return later } // past the double-click guard
	a.OnMenu(MenuOpen)
	if n := len(f.opened); n != 1 {
		t.Errorf("opened %d windows with realopen on", n)
	}
	testc.control("realopen", "POST", map[string]any{"on": false})
	// Back from paused: the next scenario takes the data again.
	testc.run(testReq{id: 2, name: "normal-day", done: make(chan struct{})})
	run(a, f, 3*time.Second)
	if a.Engine() == nil || testc.status.State != "done" {
		t.Fatalf("after paused: %+v", testc.status)
	}
}

// Round 4, item 11: the first-run picture shows Study Guard's own window as Essential, before the tray
// click (the scenario's own window has a handle and is claimed) and after it (with realopen, the real Chrome
// window in front is reported).
func TestFirstRunOwnWindowFromTray(t *testing.T) {
	TestHooksOn = true
	defer func() { TestHooksOn = false }()
	testc = newTestCtl()
	oldSpawn := spawn
	spawn = func(f func()) { f() }
	defer func() { spawn = oldSpawn }()
	dir, store := setup(t)
	now := time.Date(2026, 12, 15, 20, 30, 0, 0, ist)
	f := newFake("a", &fakeLock{}, now)
	a := New(f, store, ist, quiet(), dir, "")
	a.Scan = func([]string) map[string]bool { return map[string]bool{} }
	run(a, f, 3*time.Second)
	testc.run(testReq{id: 1, name: "first-run", done: make(chan struct{})})
	run(a, f, 5*time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.Current.Now.Label != "Study Guard" || sn.Current.Bucket != core.BEssential {
		t.Fatalf("before the tray click: now %+v", sn.Current)
	}
	if off := sn.Ms[core.BOffTask]; off > 0 {
		t.Errorf("Study Guard's own window charged %d ms off-task", off)
	}
	tp := a.P.(*testPlat)
	if _, _, fg, _ := tp.Observe(); fg.Hwnd != sgWindowHwnd {
		t.Fatalf("scenario window %+v", fg)
	}

	testc.control("realopen", "POST", map[string]any{"on": true})
	a.Clock = func() time.Time { return time.Now().Add(time.Minute) }
	a.OnMenu(MenuOpen)
	if len(f.opened) != 1 {
		t.Fatalf("opened %v", f.opened)
	}
	f.fg = core.Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 4321, Pid: 77}
	if _, _, fg, _ := tp.Observe(); fg.Hwnd != 4321 {
		t.Fatalf("real window not reported: %+v", fg)
	}
	run(a, f, 3*time.Second)
	sn = a.Engine().Snap(f.mono)
	if sn.Current.Now.Label != "Study Guard" || sn.Current.Bucket != core.BEssential || sn.Current.Now.Why != core.WhyOurs {
		t.Fatalf("real window from the tray: now %+v", sn.Current)
	}
	// Something other than Chrome in front (the taskbar, the capture script): the scenario's window stays.
	f.fg = core.Window{Exe: "explorer.exe", Title: "", Hwnd: 9}
	if _, _, fg, _ := tp.Observe(); fg.Hwnd != sgWindowHwnd {
		t.Fatalf("non-Chrome real window used: %+v", fg)
	}
	testc.control("realopen", "POST", map[string]any{"on": false})
	f.fg = core.Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 4321}
	if _, _, fg, _ := tp.Observe(); fg.Hwnd != sgWindowHwnd {
		t.Fatalf("realopen off, real window still used: %+v", fg)
	}
}

// B18: the pill pictures had Calculator in front (the scenario's made-up window) beside the live YouTube
// page, so the tray showed the essential dot: a picture artefact, not the product. With "chrome-ext" the
// harness reports Chrome in front showing the tab the real extension reports, and the tray shows what that
// page counts as: off-task on YouTube (the practice day's off-task tile on a watch-only day), study on a
// study page.
func TestChromeExtForegroundFollowsTheExtension(t *testing.T) {
	TestHooksOn = true
	defer func() { TestHooksOn = false }()
	testc = newTestCtl()
	dir, store := setup(t)
	now := time.Date(2026, 12, 15, 20, 30, 0, 0, ist)
	f := newFake("a", &fakeLock{}, now)
	a := New(f, store, ist, quiet(), dir, "")
	a.Scan = func([]string) map[string]bool { return map[string]bool{} }
	run(a, f, 3*time.Second)
	report := func(url, title string) core.BrowserReport {
		return core.BrowserReport{FocusedWindow: 7, Version: Version, Tabs: []core.Tab{{ID: 70, WindowID: 7, URL: url, Title: title, Active: true, Visible: true}}}
	}
	live := func(rep core.BrowserReport, d time.Duration) {
		for s := time.Duration(0); s < d; s += time.Second {
			a.Engine().Browser(rep, f.mono) // what the real extension sends, about once a second
			run(a, f, time.Second)
		}
	}
	yt := report("https://www.youtube.com/watch?v=Xq3j9", "India vs Australia, 3rd ODI highlights - YouTube")
	for _, c := range []struct{ scen, essential, offtask string }{
		{"normal-day", TrayEssential, TrayOffTask},
		{"watch-only-review", TrayPractice, TrayOffTask},
	} {
		testc.run(testReq{id: 1, name: c.scen, done: make(chan struct{})})
		run(a, f, 3*time.Second)
		// What the pictures did before: Calculator in front, YouTube open in the real Chrome.
		testc.control("fg", "POST", map[string]any{"fg": "essential"})
		live(yt, 6*time.Second)
		if f.tray != c.essential {
			t.Errorf("%s, Calculator in front: tray %q, want %q", c.scen, f.tray, c.essential)
		}
		if _, err := testc.control("fg", "POST", map[string]any{"fg": "chrome-ext"}); err != nil {
			t.Fatal(err)
		}
		live(yt, 6*time.Second)
		sn := a.Engine().Snap(f.mono)
		if f.tray != c.offtask || sn.Current.Bucket != core.BOffTask || sn.Current.Now.Name != "youtube.com" {
			t.Errorf("%s, live YouTube in front: tray %q, now %+v", c.scen, f.tray, sn.Current)
		}
		live(report("https://claude.ai/artifact/7f3c2a91-quant", "Profit and loss: 40 practice questions"), 6*time.Second)
		if f.tray != TrayStudy && f.tray != TrayStudy+DotNear && f.tray != TrayStudy+DotOver {
			t.Errorf("%s, live study page in front: tray %q", c.scen, f.tray)
		}
		testc.control("fg", "POST", map[string]any{"fg": "study"})
	}
}
