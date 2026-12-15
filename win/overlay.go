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
	Name       string // "block", "away", "offline", "uninstall" ...
	Title      string
	Body       string
	Emph       string    // a line in bold just above the text box (the sentence to type)
	Buttons    []string  // left to right; none is a default button
	Edit       bool      // a text box under the body; Enter in it presses the first button
	EnableAt   time.Time // the first button and the text box stay greyed until then (the button counts down)
	ExpireAt   time.Time // closes by itself then, reported as ButtonTimeout
	FullScreen bool      // covers the monitor of OverHwnd
	OverHwnd   uintptr
}

type overlay struct {
	w       Window
	hwnd    uintptr
	edit    uintptr
	buttons []uintptr
	enabled bool
	// laid out by place() for windows that aren't full screen
	titleR, bodyR, emphR rect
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

func sameButtons(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Show opens a window, or updates the one with the same name in place (no flicker, focus kept).
func (u *UI) Show(w Window) {
	u.Do(func() {
		if o := u.byName[w.Name]; o != nil {
			if sameButtons(o.w.Buttons, w.Buttons) && o.w.Edit == w.Edit && o.w.FullScreen == w.FullScreen {
				changed := o.w.Title != w.Title || o.w.Body != w.Body || o.w.Emph != w.Emph
				enableMoved := !o.w.EnableAt.Equal(w.EnableAt)
				o.w.Title, o.w.Body, o.w.Emph = w.Title, w.Body, w.Emph
				o.w.ExpireAt, o.w.EnableAt, o.w.OverHwnd = w.ExpireAt, w.EnableAt, w.OverHwnd
				if changed || w.FullScreen {
					u.place(o)
				}
				if enableMoved {
					u.refreshButtons(o)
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
	h := call(pCreateWindowExW, ex, uintptr(unsafe.Pointer(u16("StudyGuardOverlay"))), uintptr(unsafe.Pointer(u16("Study Guard"))), style, 0, 0, uintptr(u.px(640)), uintptr(u.px(320)), 0, 0, u.inst, 0)
	if h == 0 {
		return
	}
	o.hwnd = h
	u.wins[h] = o
	u.byName[w.Name] = o
	if w.Edit {
		o.edit = call(pCreateWindowExW, 0x200 /*WS_EX_CLIENTEDGE*/, uintptr(unsafe.Pointer(u16("EDIT"))), 0, wsChild|wsVisible|wsTabStop|esAutoHScroll, 0, 0, 10, 10, h, 900, u.inst, 0)
		call(pSendMessageW, o.edit, wmSetFont, u.fontSmall, 1)
	}
	for i, label := range w.Buttons {
		// No default button: Enter must never press one by itself.
		bs := uintptr(wsChild | wsVisible | wsTabStop | bsPushButton)
		b := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16(label))), bs, 0, 0, 10, 10, h, uintptr(btnBase+i), u.inst, 0)
		call(pSendMessageW, b, wmSetFont, u.fontSmall, 1)
		o.buttons = append(o.buttons, b)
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

// textHeight measures wrapped text in a font at a width (DT_CALCRECT).
func (u *UI) textHeight(h uintptr, font uintptr, text string, width int32) int32 {
	if text == "" {
		return 0
	}
	dc := call(pGetDC, h)
	if dc == 0 {
		return u.px(24)
	}
	defer call(pReleaseDC, h, dc)
	old := call(pSelectObject, dc, font)
	r := rect{0, 0, width, 0}
	call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtWordBreak|dtNoPrefix|dtCenter)
	call(pSelectObject, dc, old)
	return r.Bottom - r.Top
}

// place sizes the window to its text and lays out its controls.
func (u *UI) place(o *overlay) {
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
	bh, gap := u.px(40), u.px(14)
	if o.w.FullScreen {
		x, y, w, h := mi.Monitor.Left, mi.Monitor.Top, mi.Monitor.Right-mi.Monitor.Left, mi.Monitor.Bottom-mi.Monitor.Top
		call(pSetWindowPos, o.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpShowWindow|swpNoActivate)
		var cr rect
		call(pGetClientRect, o.hwnd, uintptr(unsafe.Pointer(&cr)))
		u.layoutButtons(o, cr.Right, cr.Bottom/2+u.px(130), bh, gap)
		call(pInvalidateRect, o.hwnd, 0, 1)
		return
	}
	workW, workH := mi.Work.Right-mi.Work.Left, mi.Work.Bottom-mi.Work.Top
	w := u.px(620)
	if w > workW-u.px(20) {
		w = workW - u.px(20)
	}
	// First pass: learn the frame size (caption and borders) from a guess.
	guessH := u.px(300)
	call(pSetWindowPos, o.hwnd, hwndTopmost, uintptr(mi.Work.Left), uintptr(mi.Work.Top), uintptr(w), uintptr(guessH), swpNoActivate)
	var cr rect
	call(pGetClientRect, o.hwnd, uintptr(unsafe.Pointer(&cr)))
	cw := cr.Right
	frameH := guessH - cr.Bottom
	m := u.px(30)
	iw := cw - 2*m
	// Top to bottom: title, body, the line to type, the text box, the buttons.
	y := u.px(22)
	th := u.textHeight(o.hwnd, u.fontTitle, o.w.Title, iw)
	o.titleR = rect{m, y, cw - m, y + th}
	y += th + u.px(12)
	bodyH := u.textHeight(o.hwnd, u.fontBody, o.w.Body, iw)
	o.bodyR = rect{m, y, cw - m, y + bodyH}
	y += bodyH
	o.emphR = rect{}
	if o.w.Emph != "" {
		y += u.px(14)
		eh := u.textHeight(o.hwnd, u.fontBold, o.w.Emph, iw)
		o.emphR = rect{m, y, cw - m, y + eh}
		y += eh
	}
	editH := u.px(34)
	if o.edit != 0 {
		y += u.px(10)
		call(pSetWindowPos, o.edit, 0, uintptr(u.px(40)), uintptr(y), uintptr(cw-2*u.px(40)), uintptr(editH), 0x4 /*NOZORDER*/)
		y += editH
	}
	clientH := y + u.px(24) + bh + u.px(22)
	h := clientH + frameH
	if h > workH {
		h = workH
	}
	x := mi.Work.Left + (workW-w)/2
	top := mi.Work.Top + (workH-h)/2
	call(pSetWindowPos, o.hwnd, hwndTopmost, uintptr(x), uintptr(top), uintptr(w), uintptr(h), swpShowWindow|swpNoActivate)
	call(pGetClientRect, o.hwnd, uintptr(unsafe.Pointer(&cr)))
	u.layoutButtons(o, cr.Right, cr.Bottom-bh-u.px(22), bh, gap)
	call(pInvalidateRect, o.hwnd, 0, 1)
}

func (u *UI) layoutButtons(o *overlay, cw, by, bh, gap int32) {
	n := len(o.buttons)
	if n == 0 {
		return
	}
	bw := ButtonWidth(cw, gap, u.px(230), u.px(48), n)
	total := int32(n)*bw + int32(n-1)*gap
	bx := (cw - total) / 2
	for _, b := range o.buttons {
		call(pSetWindowPos, b, 0, uintptr(bx), uintptr(by), uintptr(bw), uintptr(bh), 0x4 /*NOZORDER*/)
		bx += bw + gap
	}
}

func (u *UI) refreshButtons(o *overlay) {
	on := o.w.EnableAt.IsZero() || !time.Now().Before(o.w.EnableAt)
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

func (u *UI) editText(o *overlay) string {
	if o.edit == 0 {
		return ""
	}
	n := call(pSendMessageW, o.edit, wmGetTextLength, 0, 0)
	if n > 500 {
		n = 500
	}
	buf := make([]uint16, n+1)
	call(pSendMessageW, o.edit, wmGetText, n+1, uintptr(unsafe.Pointer(&buf[0])))
	return windows.UTF16ToString(buf)
}

func (u *UI) pressed(o *overlay, i int) {
	if i == 0 && !o.enabled {
		return
	}
	text := u.editText(o)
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
		top := rect{0, 0, cr.Right, u.px(6)}
		call(pFillRect, dc, uintptr(unsafe.Pointer(&top)), bar)
		call(pDeleteObject, bar)
		call(pSetBkMode, dc, 1)
		titleFont, bodyFont := u.fontTitle, u.fontBody
		tr, brc := o.titleR, o.bodyR
		if o.w.FullScreen {
			titleFont, bodyFont = u.fontBig, u.fontMid
			tr = rect{u.px(60), cr.Bottom/2 - u.px(170), cr.Right - u.px(60), cr.Bottom/2 - u.px(80)}
			brc = rect{cr.Right/2 - u.px(440), cr.Bottom/2 - u.px(60), cr.Right/2 + u.px(440), cr.Bottom/2 + u.px(115)}
		}
		old := call(pSelectObject, dc, titleFont)
		call(pSetTextColor, dc, rgb(238, 241, 243))
		call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(o.w.Title))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), dtCenter|dtWordBreak|dtNoPrefix)
		call(pSelectObject, dc, bodyFont)
		call(pSetTextColor, dc, rgb(190, 198, 205))
		call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(o.w.Body))), ^uintptr(0), uintptr(unsafe.Pointer(&brc)), dtCenter|dtWordBreak|dtNoPrefix)
		if o.w.Emph != "" && !o.w.FullScreen {
			call(pSelectObject, dc, u.fontBold)
			call(pSetTextColor, dc, rgb(255, 255, 255))
			er := o.emphR
			call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(o.w.Emph))), ^uintptr(0), uintptr(unsafe.Pointer(&er)), dtCenter|dtWordBreak|dtNoPrefix)
		}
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
				go u.OnButton(name, ButtonTimeout, "")
			}
			return 0, true
		}
		was := o.enabled
		if !o.enabled { // counting down
			u.refreshButtons(o)
		}
		if was != o.enabled {
			call(pInvalidateRect, h, 0, 1)
		}
		if o.w.FullScreen {
			call(pSetWindowPos, h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		}
		return 0, true
	case wmClose:
		// The close box (or Alt+F4) is reported as ButtonClosed; the program decides what it means
		// (the offline timer pauses, the away prompt answers No, the uninstall check keeps Study Guard).
		// The full-screen block can't be closed this way.
		if !o.w.FullScreen && u.OnButton != nil {
			name, text := o.w.Name, u.editText(o)
			go u.OnButton(name, ButtonClosed, text)
		}
		return 0, true
	case wmCtlColorStatic:
		return 0, false
	}
	return 0, false
}
