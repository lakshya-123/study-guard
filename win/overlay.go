//go:build windows

package win

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Window is what an overlay or prompt shows.
type Window struct {
	Name       string // "block", "away", "offline-check", "uninstall" ...
	Title      string
	Body       string
	Buttons    []string  // left to right; the first is the main one
	Edit       bool      // a text box under the body
	EnableAt   time.Time // buttons stay greyed until then (shows a countdown)
	ExpireAt   time.Time // closes by itself then, reported as button -1
	FullScreen bool      // covers the monitor of OverHwnd
	OverHwnd   uintptr
}

type overlay struct {
	w       Window
	hwnd    uintptr
	edit    uintptr
	buttons []uintptr
	enabled bool
}

const (
	btnBase   = 1000
	timerTick = 1
)

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

// Show opens a window, or updates the one with the same name.
func (u *UI) Show(w Window) {
	u.Do(func() {
		if o := u.byName[w.Name]; o != nil {
			same := o.w.Title == w.Title && o.w.Body == w.Body && len(o.w.Buttons) == len(w.Buttons) && o.w.FullScreen == w.FullScreen
			o.w.ExpireAt, o.w.EnableAt = w.ExpireAt, w.EnableAt
			if same {
				if w.FullScreen {
					u.place(o)
				}
				// Keep it on top without taking the keyboard from what the person is typing in.
				call(pSetWindowPos, o.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow|swpNoActivate)
				return
			}
			u.close(o)
		}
		u.open(w)
	})
}

// Hide closes a window by name.
func (u *UI) Hide(name string) {
	u.Do(func() {
		if o := u.byName[name]; o != nil {
			u.close(o)
		}
	})
}

// Visible reports whether a window is open (call from any thread).
func (u *UI) Visible(name string) bool {
	ch := make(chan bool, 1)
	u.Do(func() { ch <- u.byName[name] != nil })
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		return false
	}
}

func (u *UI) open(w Window) {
	o := &overlay{w: w}
	style := uintptr(wsPopup | wsVisible)
	ex := uintptr(wsExTopmost | wsExToolWindow)
	if !w.FullScreen {
		style = wsPopup | wsVisible | wsCaption | wsBorder
	}
	h := call(pCreateWindowExW, ex, uintptr(unsafe.Pointer(u16("StudyGuardOverlay"))), uintptr(unsafe.Pointer(u16("Study Guard"))), style, 0, 0, 640, 320, 0, 0, u.inst, 0)
	if h == 0 {
		return
	}
	o.hwnd = h
	u.wins[h] = o
	u.byName[w.Name] = o
	for i, label := range w.Buttons {
		bs := uintptr(wsChild | wsVisible | wsTabStop | bsPushButton)
		if i == 0 {
			bs |= bsDefPushButton
		}
		b := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16(label))), bs, 0, 0, 10, 10, h, uintptr(btnBase+i), u.inst, 0)
		call(pSendMessageW, b, wmSetFont, u.fontSmall, 1)
		o.buttons = append(o.buttons, b)
	}
	if w.Edit {
		o.edit = call(pCreateWindowExW, 0x200 /*WS_EX_CLIENTEDGE*/, uintptr(unsafe.Pointer(u16("EDIT"))), 0, wsChild|wsVisible|wsTabStop|esAutoHScroll, 0, 0, 10, 10, h, 900, u.inst, 0)
		call(pSendMessageW, o.edit, wmSetFont, u.fontSmall, 1)
	}
	u.place(o)
	u.refreshButtons(o)
	call(pSetTimer, h, timerTick, 500, 0)
	call(pSetForegroundWindow, h)
	if o.edit != 0 {
		call(pSetFocus, o.edit)
	}
}

func (u *UI) close(o *overlay) {
	call(pKillTimer, o.hwnd, timerTick)
	delete(u.wins, o.hwnd)
	if u.byName[o.w.Name] == o {
		delete(u.byName, o.w.Name)
	}
	call(pDestroyWindow, o.hwnd)
}

// place sizes the window and lays out its controls.
func (u *UI) place(o *overlay) {
	var x, y, w, h int32
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	ref := o.w.OverHwnd
	if ref == 0 {
		ref = call(pGetForegroundWindow)
	}
	mon := call(pMonitorFromWindow, ref, 2 /*nearest*/)
	if mon == 0 || call(pGetMonitorInfoW, mon, uintptr(unsafe.Pointer(&mi))) == 0 {
		mi.Monitor = rect{0, 0, int32(call(pGetSystemMetrics, 0)), int32(call(pGetSystemMetrics, 1))}
		mi.Work = mi.Monitor
	}
	if o.w.FullScreen {
		x, y, w, h = mi.Monitor.Left, mi.Monitor.Top, mi.Monitor.Right-mi.Monitor.Left, mi.Monitor.Bottom-mi.Monitor.Top
	} else {
		w, h = 620, 300
		if o.w.Edit {
			h = 360
		}
		x = mi.Work.Left + (mi.Work.Right-mi.Work.Left-w)/2
		y = mi.Work.Top + (mi.Work.Bottom-mi.Work.Top-h)/2
	}
	call(pSetWindowPos, o.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpShowWindow|swpNoActivate)
	var cr rect
	call(pGetClientRect, o.hwnd, uintptr(unsafe.Pointer(&cr)))
	cw, ch := cr.Right, cr.Bottom
	bw, bh, gap := int32(230), int32(40), int32(14)
	total := int32(len(o.buttons))*bw + int32(max(len(o.buttons)-1, 0))*gap
	bx := (cw - total) / 2
	by := ch - bh - 28
	if o.w.FullScreen {
		by = ch/2 + 120
	}
	for _, b := range o.buttons {
		call(pSetWindowPos, b, 0, uintptr(bx), uintptr(by), uintptr(bw), uintptr(bh), 0x4 /*NOZORDER*/)
		bx += bw + gap
	}
	if o.edit != 0 {
		ew := cw - 80
		call(pSetWindowPos, o.edit, 0, 40, uintptr(by-56), uintptr(ew), 34, 0x4)
	}
	call(pInvalidateRect, o.hwnd, 0, 1)
}

func (u *UI) refreshButtons(o *overlay) {
	on := o.w.EnableAt.IsZero() || !time.Now().Before(o.w.EnableAt)
	if on != o.enabled || true {
		o.enabled = on
		for i, b := range o.buttons {
			label := o.w.Buttons[i]
			e := uintptr(1)
			if !on && i == 0 {
				e = 0
				label = fmt.Sprintf("%s (%d)", label, int(time.Until(o.w.EnableAt).Seconds())+1)
			}
			call(pEnableWindow, b, e)
			call(pSetWindowTextW, b, uintptr(unsafe.Pointer(u16(label))))
		}
		if o.edit != 0 {
			e := uintptr(0)
			if on {
				e = 1
			}
			call(pEnableWindow, o.edit, e)
		}
	}
}

func (u *UI) pressed(o *overlay, i int) {
	if i >= 0 && i == 0 && !o.enabled {
		return
	}
	text := ""
	if o.edit != 0 {
		n := call(pSendMessageW, o.edit, wmGetTextLength, 0, 0)
		if n > 500 {
			n = 500
		}
		buf := make([]uint16, n+1)
		call(pSendMessageW, o.edit, wmGetText, n+1, uintptr(unsafe.Pointer(&buf[0])))
		text = windows.UTF16ToString(buf)
	}
	name := o.w.Name
	if u.OnButton != nil {
		go u.OnButton(name, i, text)
	}
}

type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

func (u *UI) overlayProc(o *overlay, h uintptr, m uint32, wp, lp uintptr) (uintptr, bool) {
	switch m {
	case wmPaint:
		var ps paintStruct
		dc := call(pBeginPaint, h, uintptr(unsafe.Pointer(&ps)))
		var cr rect
		call(pGetClientRect, h, uintptr(unsafe.Pointer(&cr)))
		br := call(pCreateSolidBrush, rgb(13, 15, 17))
		call(pFillRect, dc, uintptr(unsafe.Pointer(&cr)), br)
		call(pDeleteObject, br)
		bar := call(pCreateSolidBrush, rgb(232, 37, 26))
		top := rect{0, 0, cr.Right, 6}
		call(pFillRect, dc, uintptr(unsafe.Pointer(&top)), bar)
		call(pDeleteObject, bar)
		call(pSetBkMode, dc, 1)
		call(pSetTextColor, dc, rgb(238, 241, 243))
		titleFont, bodyFont := u.fontSmall, u.fontSmall
		tr := rect{30, 24, cr.Right - 30, 70}
		brc := rect{30, 74, cr.Right - 30, cr.Bottom - 140}
		if o.w.FullScreen {
			titleFont, bodyFont = u.fontBig, u.fontMid
			tr = rect{60, cr.Bottom/2 - 170, cr.Right - 60, cr.Bottom/2 - 80}
			brc = rect{cr.Right/2 - 420, cr.Bottom/2 - 60, cr.Right/2 + 420, cr.Bottom/2 + 100}
		}
		old := call(pSelectObject, dc, titleFont)
		call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(o.w.Title))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), dtCenter|dtWordBreak|dtNoPrefix)
		call(pSelectObject, dc, bodyFont)
		call(pSetTextColor, dc, rgb(169, 179, 187))
		body := o.w.Body
		if !o.w.EnableAt.IsZero() && time.Now().Before(o.w.EnableAt) {
			body += fmt.Sprintf("\n\nWait %d seconds.", int(time.Until(o.w.EnableAt).Seconds())+1)
		}
		call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(body))), ^uintptr(0), uintptr(unsafe.Pointer(&brc)), dtCenter|dtWordBreak|dtNoPrefix)
		call(pSelectObject, dc, old)
		call(pEndPaint, h, uintptr(unsafe.Pointer(&ps)))
		return 0, true
	case wmCommand:
		id := int(wp & 0xFFFF)
		if id >= btnBase && id < btnBase+len(o.buttons) {
			u.pressed(o, id-btnBase)
		}
		return 0, true
	case wmTimer:
		if !o.w.ExpireAt.IsZero() && time.Now().After(o.w.ExpireAt) {
			name := o.w.Name
			u.close(o)
			if u.OnButton != nil {
				go u.OnButton(name, -1, "")
			}
			return 0, true
		}
		was := o.enabled
		u.refreshButtons(o)
		if !o.enabled || was != o.enabled {
			call(pInvalidateRect, h, 0, 1)
		}
		if o.w.FullScreen {
			call(pSetWindowPos, h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		}
		return 0, true
	case wmClose:
		// The close box counts as the last button ("No" / "Cancel"); the block screen can't be closed this way.
		if !o.w.FullScreen && len(o.buttons) > 0 {
			u.pressed(o, len(o.buttons)-1)
		}
		return 0, true
	case wmCtlColorStatic:
		return 0, false
	}
	return 0, false
}
