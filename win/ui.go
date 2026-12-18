//go:build windows

package win

import (
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// UI runs the tray icon, notifications and Study Guard's own windows on one thread.

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	TimeoutVersion  uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        windows.GUID
	BalloonIcon     uintptr
}

const (
	nimAdd      = 0
	nimModify   = 1
	nimDelete   = 2
	nifMessage  = 0x1
	nifIcon     = 0x2
	nifTip      = 0x4
	nifInfo     = 0x10
	nifShowTip  = 0x80
	niifInfo    = 0x1
	niifWarning = 0x2
	trayMsg     = wmApp + 1
	wakeMsg     = wmApp + 2
)

// MenuOpen is the menu item a click on the tray icon sends (the agent's MenuOpen too). The other items
// come from MenuItems.
const MenuOpen = 100

// IconApp is the grey tray tile, used until the first state arrives. The tray icons are drawn in tile.go.
const IconApp = TileIdle

// Button numbers OnButton gets besides the buttons themselves.
const (
	ButtonTimeout = -1 // the window closed by itself (ExpireAt)
	ButtonClosed  = -2 // closed by the person (close box, Alt+F4)
)

// UI is the window thread.
type UI struct {
	OnMenu   func(id int)
	OnPower  func(resumed bool)
	OnButton func(window string, button int, text string) // a button in an overlay or prompt

	mu             sync.Mutex
	jobs           []func()
	hwnd           uintptr
	icons          map[string]uintptr
	appIcon        uintptr
	iconSet        string
	tip            string
	inst           uintptr
	taskbarCreated uint32
	ready          chan struct{}
	wins           map[uintptr]*overlay
	byName         map[string]*overlay
	mdc            uintptr             // a memory DC for measuring text
	fonts          map[fontKey]uintptr // font roles by DPI, made when first used
	cells          map[fontKey]int32   // widest digit of a font
	brushes        map[Color]uintptr
	queryEnd       func()
	endSession     func()
}

// OnEndSession sets what runs when Windows signs out or shuts down: query when it asks whether it may
// (keep it quick: saving), end when it really ends (give back sound, stop). Both run on the window thread
// and Windows waits for them.
func (u *UI) OnEndSession(query, end func()) {
	u.mu.Lock()
	u.queryEnd, u.endSession = query, end
	u.mu.Unlock()
}

var (
	theUI   *UI
	wndProc = syscall.NewCallback(func(h uintptr, m uint32, wp, lp uintptr) uintptr {
		if theUI != nil {
			if r, done := theUI.proc(h, m, wp, lp); done {
				return r
			}
		}
		r, _, _ := pDefWindowProcW.Call(h, uintptr(m), wp, lp)
		return r
	})
)

// StartUI starts the window thread and waits until it is ready.
func StartUI(iconFiles map[string][]byte, onMenu func(int), onPower func(bool), onButton func(string, int, string)) *UI {
	u := &UI{OnMenu: onMenu, OnPower: onPower, OnButton: onButton, icons: map[string]uintptr{}, ready: make(chan struct{}), wins: map[uintptr]*overlay{}, byName: map[string]*overlay{},
		fonts: map[fontKey]uintptr{}, cells: map[fontKey]int32{}, brushes: map[Color]uintptr{}}
	theUI = u
	go u.run(iconFiles)
	select {
	case <-u.ready:
	case <-time.After(10 * time.Second):
	}
	return u
}

// Do runs f on the window thread.
func (u *UI) Do(f func()) {
	u.mu.Lock()
	u.jobs = append(u.jobs, f)
	h := u.hwnd
	u.mu.Unlock()
	if h != 0 {
		call(pPostMessageW, h, wakeMsg, 0, 0)
	}
}

func (u *UI) run(iconFiles map[string][]byte) {
	runtime.LockOSThread()
	// Per-monitor DPI (v2) where Windows has it, so each window is sharp at its own monitor's scale;
	// else the system DPI.
	if call(pSetProcessDpiAwarenessCtx, ^uintptr(3) /*PER_MONITOR_AWARE_V2 = -4*/) == 0 &&
		call(pSetProcessDpiAwarenessCtx, ^uintptr(2) /*PER_MONITOR_AWARE = -3*/) == 0 {
		call(pSetProcessDPIAware)
	}
	u.mdc = call(pCreateCompatDC, 0)
	u.inst = call(pGetModuleHandleW, 0)
	if b, ok := iconFiles["app"]; ok {
		u.appIcon = iconFromICO(b, 32)
	}
	// Tray icons: filled tiles drawn at the size the tray uses (16 px at 100%, 24 at 150%, ...).
	small := int(call(pGetSystemMetrics, 49 /*SM_CXSMICON*/))
	if small <= 0 {
		small = 16
	}
	for _, st := range TileAll {
		if h := iconFromICO(TileICO(st, small), small); h != 0 {
			u.icons[st] = h
		}
	}
	cls := u16("StudyGuardMain")
	wc := wndClassEx{WndProc: wndProc, Instance: u.inst, ClassName: cls, Cursor: call(pLoadCursorW, 0, 32512), Icon: u.appIcon, IconSm: u.appIcon}
	wc.Size = uint32(unsafe.Sizeof(wc))
	call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
	oc := wndClassEx{WndProc: wndProc, Instance: u.inst, ClassName: u16("StudyGuardOverlay"), Cursor: call(pLoadCursorW, 0, 32512), Icon: u.appIcon, IconSm: u.appIcon, Background: call(pCreateSolidBrush, colorref(ColBg))}
	oc.Size = uint32(unsafe.Sizeof(oc))
	call(pRegisterClassExW, uintptr(unsafe.Pointer(&oc)))

	h := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("Study Guard"))), wsOverlapped, 0, 0, 0, 0, 0, 0, u.inst, 0)
	u.mu.Lock()
	u.hwnd = h
	u.mu.Unlock()
	u.taskbarCreated = uint32(call(pRegisterWindowMessageW, uintptr(unsafe.Pointer(u16("TaskbarCreated")))))
	call(pWTSRegisterSessionNotification, h, 0)
	if !NoTray {
		u.addTray()
	}
	close(u.ready)
	var m msg
	for {
		r := call(pGetMessageW, uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || r == ^uintptr(0) {
			return
		}
		if o := u.wins[ancestor(m.Hwnd)]; o != nil {
			// Enter acts in the text box (it presses the first button) or on a button the person moved to with
			// Tab; nowhere else, so a stray Enter can never answer "Yes, I was studying". Esc presses only the
			// window's safe choice, if it has one.
			if m.Message == wmKeyDown && u.key(o, &m) {
				continue
			}
			if m.Message == wmMouseMove || m.Message == wmMouseLeave || m.Message == wmLButtonDown {
				u.mouse(o, &m)
			}
			// Tab and Shift+Tab move between the buttons and the text box; Space presses the focused button.
			if call(pIsDialogMessageW, o.hwnd, uintptr(unsafe.Pointer(&m))) != 0 {
				continue
			}
		}
		call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
		call(pDispatchMessageW, uintptr(unsafe.Pointer(&m)))
	}
}

func ancestor(h uintptr) uintptr { return call(pGetAncestor, h, 2) }

// systemDPI is the screen's DPI (96 = 100%).
func systemDPI() int {
	if d := int(call(pGetDpiForSystem)); d >= 72 {
		return d
	}
	dc := call(pGetDC, 0)
	if dc == 0 {
		return 96
	}
	defer call(pReleaseDC, 0, dc)
	if d := int(call(pGetDeviceCaps, dc, 90 /*LOGPIXELSY*/)); d >= 72 {
		return d
	}
	return 96
}

// mkFont makes a font px pixels high (character height) with ClearType.
func mkFont(px int32, weight int, face string) uintptr {
	return call(pCreateFontW, uintptr(uint32(-px)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16(face))))
}

func (u *UI) proc(h uintptr, m uint32, wp, lp uintptr) (uintptr, bool) {
	switch {
	case m == wakeMsg && h == u.hwnd:
		u.mu.Lock()
		jobs := u.jobs
		u.jobs = nil
		u.mu.Unlock()
		for _, f := range jobs {
			func() {
				defer func() { recover() }()
				f()
			}()
		}
		return 0, true
	case m == trayMsg && h == u.hwnd:
		// With NOTIFYICON_VERSION_4 a right click sends both WM_RBUTTONUP and WM_CONTEXTMENU (the keyboard
		// only the second): answer WM_CONTEXTMENU alone so the menu opens once.
		switch uint32(lp) & 0xFFFF {
		case wmLButtonUp:
			if u.OnMenu != nil {
				go u.OnMenu(MenuOpen)
			}
		case wmContextMenu:
			u.showMenu()
		}
		return 0, true
	case m == wmQueryEndSession && h == u.hwnd:
		u.mu.Lock()
		f := u.queryEnd
		u.mu.Unlock()
		if f != nil {
			safeRun(f)
		}
		return 1, true // yes, Windows may end the session
	case m == wmEndSession && h == u.hwnd:
		if wp != 0 {
			u.mu.Lock()
			f := u.endSession
			u.mu.Unlock()
			if f != nil {
				safeRun(f)
			}
		}
		return 0, true
	case m == u.taskbarCreated && u.taskbarCreated != 0 && h == u.hwnd:
		if !NoTray {
			u.addTray()
		}
		return 0, true
	case m == wmPowerBroadcast && h == u.hwnd:
		if (wp == pbtResumeAutomatic || wp == pbtResumeSuspend) && u.OnPower != nil {
			go u.OnPower(true)
		}
		return 1, true
	case m == wmWtsSessionChange && h == u.hwnd:
		return 0, true
	}
	if o := u.wins[h]; o != nil {
		return u.overlayProc(o, h, m, wp, lp)
	}
	return 0, false
}

func safeRun(f func()) {
	defer func() { recover() }()
	f()
}

func (u *UI) addTray() {
	nid := u.nid()
	nid.Flags = nifMessage | nifIcon | nifTip | nifShowTip
	nid.CallbackMessage = trayMsg
	nid.Icon = u.icons[u.iconOr(u.iconSet)]
	copy(nid.Tip[:127], windows.StringToUTF16(orStr(u.tip, "Study Guard")))
	call(pShellNotifyIconW, nimAdd, uintptr(unsafe.Pointer(nid)))
	nid.TimeoutVersion = 4
	call(pShellNotifyIconW, 4 /*NIM_SETVERSION*/, uintptr(unsafe.Pointer(nid)))
}

func (u *UI) iconOr(k string) string {
	if _, ok := u.icons[k]; ok {
		return k
	}
	return IconApp
}

func orStr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func (u *UI) nid() *notifyIconData {
	n := &notifyIconData{Wnd: u.hwnd, ID: 1}
	n.Size = uint32(unsafe.Sizeof(*n))
	return n
}

// SetTray changes the tray icon and its hover text.
func (u *UI) SetTray(icon, tip string) {
	u.Do(func() {
		if icon == u.iconSet && tip == u.tip {
			return
		}
		u.iconSet, u.tip = icon, tip
		nid := u.nid()
		nid.Flags = nifIcon | nifTip | nifShowTip
		nid.Icon = u.icons[u.iconOr(icon)]
		copy(nid.Tip[:127], windows.StringToUTF16(tip))
		call(pShellNotifyIconW, nimModify, uintptr(unsafe.Pointer(nid)))
	})
}

// Notify shows a Windows notification from the tray icon.
func (u *UI) Notify(title, text string, warn bool) {
	u.Do(func() {
		nid := u.nid()
		nid.Flags = nifInfo
		nid.InfoFlags = niifInfo
		if warn {
			nid.InfoFlags = niifWarning
		}
		copy(nid.Info[:255], windows.StringToUTF16(text))
		copy(nid.InfoTitle[:63], windows.StringToUTF16(title))
		call(pShellNotifyIconW, nimModify, uintptr(unsafe.Pointer(nid)))
	})
}

// RemoveTray takes the icon away (on exit).
func (u *UI) RemoveTray() {
	u.Do(func() { call(pShellNotifyIconW, nimDelete, uintptr(unsafe.Pointer(u.nid()))) })
}

// NoTray starts the window thread without a tray icon (for the uninstall check).
var NoTray bool

// MenuItems gives the tray menu as it is now (the program fills it in; the agent decides the items).
var MenuItems = func() []MenuItem {
	return []MenuItem{{Text: "Study Guard", Grayed: true}, {Sep: true}, {ID: MenuOpen, Text: "Open Study Guard", Default: true}}
}

func (u *UI) showMenu() {
	m := call(pCreatePopupMenu)
	if m == 0 {
		return
	}
	defer call(pDestroyMenu, m)
	const mfString, mfGrayed, mfSep = 0x0, 0x1, 0x800
	var items []MenuItem
	func() {
		defer func() { recover() }()
		items = MenuItems()
	}()
	if len(items) == 0 {
		items = []MenuItem{{ID: MenuOpen, Text: "Open Study Guard", Default: true}}
	}
	for _, it := range items {
		switch {
		case it.Sep:
			call(pAppendMenuW, m, mfSep, 0, 0)
		case it.Grayed || it.ID == 0:
			call(pAppendMenuW, m, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(u16(it.Text))))
		default:
			call(pAppendMenuW, m, mfString, uintptr(it.ID), uintptr(unsafe.Pointer(u16(it.Text))))
			if it.Default {
				call(pSetMenuDefaultItem, m, uintptr(it.ID), 0) // bold: what a click on the icon does
			}
		}
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWindow, u.hwnd)
	const tpmReturnCmd, tpmRightButton = 0x100, 0x2
	id := call(pTrackPopupMenu, m, tpmReturnCmd|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, u.hwnd, 0)
	call(pPostMessageW, u.hwnd, wmNull, 0, 0) // lets the menu close properly when clicking elsewhere
	if id != 0 && u.OnMenu != nil {
		go u.OnMenu(int(id))
	}
}

// iconFromICO picks the image nearest `size` from an .ico file and makes an icon from it.
func iconFromICO(b []byte, size int) uintptr {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return 0
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	best, bestDiff := -1, 1<<30
	for i := 0; i < n; i++ {
		e := 6 + i*16
		if e+16 > len(b) {
			break
		}
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		d := w - size
		if d < 0 {
			d = -d * 2
		}
		if d < bestDiff {
			best, bestDiff = i, d
		}
	}
	if best < 0 {
		return 0
	}
	e := 6 + best*16
	ln := int(binary.LittleEndian.Uint32(b[e+8:]))
	off := int(binary.LittleEndian.Uint32(b[e+12:]))
	if off < 0 || ln <= 0 || off+ln > len(b) {
		return 0
	}
	img := b[off : off+ln]
	w := int(b[e])
	if w == 0 {
		w = 256
	}
	return call(pCreateIconFromResourceEx, uintptr(unsafe.Pointer(&img[0])), uintptr(ln), 1, 0x00030000, uintptr(w), uintptr(w), 0)
}
