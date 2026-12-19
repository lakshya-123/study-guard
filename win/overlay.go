//go:build windows

package win

import (
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Window is what an overlay or prompt shows.
type Window struct {
	Name     string // "block", "away", "offline", "uninstall" ...
	Title    string
	Stats    []Stat // key numbers shown large, side by side
	Body     string
	Emph     string    // a line in bold just above the text box (the sentence to type)
	Buttons  []string  // by number (OnButton gets the number); none is a default button
	Styles   []string  // one per button: StylePrimary, StyleSecondary, StyleQuiet, StyleDanger
	State    string    // StateBlock, StateFocus, ...: the colour of the bar at the top
	Esc      string    // the button Esc presses ("" = Esc does nothing); only a safe choice
	Edit     bool      // a text box under the body; Enter in it presses the first button
	EnableAt time.Time // the first button stays greyed until then (it counts down); the text box takes typing at once
	// Match: with a text box, the first button also stays greyed until the box holds this sentence
	// (SentenceMatches), so "Remove" never looks ready while the box is empty.
	Match      string
	Note       string    // a small text-3 line under the numbers (Content.Note)
	ExpireAt   time.Time // closes by itself then, reported as ButtonTimeout
	FullScreen bool      // covers the monitor of OverHwnd
	OverHwnd   uintptr
}

type overlay struct {
	w         Window
	hwnd      uintptr
	edit      uintptr
	buttons   []uintptr // by button number
	labels    []string  // what each button says now (a countdown while it waits)
	enabled   bool
	dpi       int
	screen    rect   // the monitor (full screen) or its work area (a dialog)
	lay       Layout // the last layout the controls were moved to
	hot       int    // the button under the mouse, or -1
	kbNav     bool   // the keyboard moved the focus (Tab): show the focus ring, let Enter press it
	editFocus bool
	buf       paintBuf
	closeBtn  uintptr // the caption's × (dialogs only)
	hotClose  bool
}

const (
	btnBase   = 1000
	editID    = 900
	closeID   = 990
	timerTick = 1
)

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

func sameStrings(a, b []string) bool {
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

func sameStats(a, b []Stat) bool {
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
			if sameStrings(o.w.Buttons, w.Buttons) && sameStrings(o.w.Styles, w.Styles) && o.w.Edit == w.Edit && o.w.FullScreen == w.FullScreen {
				changed := o.w.Title != w.Title || o.w.Body != w.Body || o.w.Emph != w.Emph || o.w.State != w.State || o.w.Note != w.Note || !sameStats(o.w.Stats, w.Stats)
				enableMoved := !o.w.EnableAt.Equal(w.EnableAt) || o.w.Match != w.Match
				o.w.Title, o.w.Body, o.w.Emph, o.w.State, o.w.Stats, o.w.Esc, o.w.Note, o.w.Match = w.Title, w.Body, w.Emph, w.State, w.Stats, w.Esc, w.Note, w.Match
				o.w.ExpireAt, o.w.EnableAt, o.w.OverHwnd = w.ExpireAt, w.EnableAt, w.OverHwnd
				if enableMoved {
					u.refreshButtons(o)
				}
				if changed || enableMoved || w.FullScreen {
					u.place(o)
				}
				if changed {
					// Paint now, whole, from the back buffer: no erase, no half-drawn frame.
					call(pInvalidateRect, o.hwnd, 0, 0)
					call(pUpdateWindow, o.hwnd)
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

func (o *overlay) content() Content {
	c := Content{Title: o.w.Title, Stats: o.w.Stats, Body: o.w.Body, Emph: o.w.Emph, Edit: o.w.Edit, Note: o.w.Note,
		Buttons: append([]string(nil), o.w.Buttons...), Styles: o.w.Styles, State: o.w.State, FullScreen: o.w.FullScreen}
	// A button that counts down is laid out at its widest ("Remove in 1:28"), so it doesn't move each second.
	if !o.w.EnableAt.IsZero() && len(c.Buttons) > 0 {
		c.Buttons[0] = CountdownLabel(c.Buttons[0], 88)
	}
	return c
}

func (o *overlay) style() (style, ex uintptr) {
	ex = wsExTopmost | wsExToolWindow
	if o.w.FullScreen {
		return wsPopup | wsClipChildren, ex
	}
	return wsPopup | wsCaption | wsClipChildren, ex
}

func (u *UI) open(w Window) {
	o := &overlay{w: w, hot: -1}
	style, ex := o.style()
	// Made hidden: it is shown only once it is laid out and painted whole (bug #10).
	h := call(pCreateWindowExW, ex, uintptr(unsafe.Pointer(u16("StudyGuardOverlay"))), uintptr(unsafe.Pointer(u16("Study Guard"))), style, 0, 0, 1, 1, 0, 0, u.inst, 0)
	if h == 0 {
		return
	}
	o.hwnd = h
	u.wins[h] = o
	u.byName[w.Name] = o
	darkFrame(h, w.FullScreen)
	if w.Edit {
		o.edit = call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16("EDIT"))), 0, wsChild|wsVisible|wsTabStop|esAutoHScroll, 0, 0, 10, 10, h, editID, u.inst, 0)
		// The hint in the empty box ("Type the sentence above", #6B7580) is drawn by hintEdit, shown even while
		// the box has the keyboard. EM_SETCUEBANNER isn't used: it needs Common Controls 6, which the program
		// doesn't load, so the hint never showed (round 4).
		hintEdit(o.edit)
	}
	// Buttons are made left to right as they are shown, so Tab goes the same way. None is a default
	// button: Enter never presses one by itself.
	o.buttons = make([]uintptr, len(w.Buttons))
	o.labels = append([]string(nil), w.Buttons...)
	for _, i := range ButtonOrder(o.content()) {
		bs := uintptr(wsChild | wsVisible | wsTabStop | bsOwnerDraw)
		o.buttons[i] = call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16(w.Buttons[i]))), bs, 0, 0, 10, 10, h, uintptr(btnBase+i), u.inst, 0)
	}
	if !w.FullScreen {
		// The caption's ×, made last so it is last in the Tab order. It closes the window as Alt+F4 does.
		o.closeBtn = call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16("Close"))),
			uintptr(wsChild|wsVisible|wsTabStop|bsOwnerDraw), 0, 0, 10, 10, h, closeID, u.inst, 0)
		// Windows' own caption goes (WM_NCCALCSIZE makes the whole window client area) but the frame stays for
		// DWM: the drop shadow, and on Windows 11 the rounded corners and the border colour.
		extendFrame(h)
		call(pSetWindowPos, h, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpNoZOrder|swpFrameChanged)
	}
	u.refreshButtons(o)
	u.place(o)
	// Show it cloaked, paint it, then uncloak: the first frame on screen is the whole window.
	cloak(h, true)
	call(pSetWindowPos, h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow|swpNoActivate)
	call(pUpdateWindow, h)
	cloak(h, false)
	call(pSetTimer, h, timerTick, 500, 0)
	call(pSetForegroundWindow, h)
	// The keyboard goes to the text box, or to the window itself: never to a button, so typing or Enter
	// carried over from another program can't answer.
	if o.edit != 0 {
		call(pSetFocus, o.edit)
	} else {
		call(pSetFocus, h)
	}
}

// The EDIT controls that show a hint while empty, and the EDIT class's own window procedure.
var (
	hintEdits    = map[uintptr]bool{}
	editOrigProc uintptr
	editHintProc uintptr
)

const (
	gwlpWndProc   = ^uintptr(3) // GWLP_WNDPROC (-4)
	wmGetFont     = 0x0031
	wmNcDestroy   = 0x0082
	emGetMargins  = 0x00D4
	bkTransparent = 1
)

// hintEdit makes an EDIT draw EditHint in ColHint while it is empty, after its own painting, with or
// without the keyboard. Called on the UI thread.
func hintEdit(edit uintptr) {
	if edit == 0 {
		return
	}
	if editHintProc == 0 {
		editHintProc = syscall.NewCallback(func(h uintptr, m uint32, wp, lp uintptr) uintptr {
			r := call(pCallWindowProcW, editOrigProc, h, uintptr(m), wp, lp)
			switch m {
			case wmPaint:
				if hintEdits[h] && call(pGetWindowTextLengthW, h) == 0 {
					drawHint(h)
				}
			case wmNcDestroy:
				delete(hintEdits, h)
			}
			return r
		})
	}
	prev := call(pSetWindowLongPtrW, edit, gwlpWndProc, editHintProc)
	if prev == 0 {
		return
	}
	if editOrigProc == 0 {
		editOrigProc = prev
	}
	hintEdits[edit] = true
}

// drawHint writes the hint where the typed text starts, in the box's own font, ellipsised to fit.
func drawHint(h uintptr) {
	dc := call(pGetDC, h)
	if dc == 0 {
		return
	}
	defer call(pReleaseDC, h, dc)
	call(pHideCaret, h)
	defer call(pShowCaret, h)
	var r rect
	call(pGetClientRect, h, uintptr(unsafe.Pointer(&r)))
	r.Left += int32(call(pSendMessageW, h, emGetMargins, 0, 0) & 0xFFFF)
	if f := call(pSendMessageW, h, wmGetFont, 0, 0); f != 0 {
		old := call(pSelectObject, dc, f)
		defer call(pSelectObject, dc, old)
	}
	call(pSetTextColor, dc, colorref(ColHint))
	call(pSetBkMode, dc, bkTransparent)
	t := utf16.Encode([]rune(EditHint))
	call(pDrawTextW, dc, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)), uintptr(unsafe.Pointer(&r)), dtSingleLine|dtNoPrefix|dtEndEllips)
}

func (u *UI) close(o *overlay) {
	call(pKillTimer, o.hwnd, timerTick)
	delete(u.wins, o.hwnd)
	if u.byName[o.w.Name] == o {
		delete(u.byName, o.w.Name)
	}
	call(pDestroyWindow, o.hwnd)
	o.buf.free()
}

// monitorOf finds the monitor to show on: the one with the window being covered, or the one in front.
func (o *overlay) monitorOf() (uintptr, monitorInfo) {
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
	return mon, mi
}

// place sizes and moves the window for its content on its monitor, and moves its controls.
func (u *UI) place(o *overlay) {
	mon, mi := o.monitorOf()
	o.dpi = monitorDPI(mon, o.hwnd)
	if o.w.FullScreen {
		o.screen = mi.Monitor
	} else {
		o.screen = mi.Work
	}
	L := Lay(o.content(), u.measurer(o.dpi), o.dpi, o.screen)
	var x, y, w, h int32
	if o.w.FullScreen {
		x, y, w, h = mi.Monitor.Left, mi.Monitor.Top, L.ClientW, L.ClientH
	} else {
		// The whole window is client area (WM_NCCALCSIZE), so its size is the layout's.
		w, h = L.ClientW, L.ClientH
		workW, workH := mi.Work.Right-mi.Work.Left, mi.Work.Bottom-mi.Work.Top
		if h > workH {
			h = workH
		}
		x = mi.Work.Left + (workW-w)/2
		y = mi.Work.Top + (workH-h)/2
	}
	var cur rect
	call(pGetWindowRect, o.hwnd, uintptr(unsafe.Pointer(&cur)))
	if cur != (rect{x, y, x + w, y + h}) {
		call(pSetWindowPos, o.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate)
	}
	u.moveControls(o, L)
}

// moveControls puts the buttons and the text box where the layout says, when anything moved.
func (u *UI) moveControls(o *overlay, L Layout) {
	same := o.lay.DPI == L.DPI && o.lay.Edit == L.Edit && o.lay.Close == L.Close && len(o.lay.Buttons) == len(L.Buttons)
	if same {
		for i := range L.Buttons {
			if o.lay.Buttons[i] != L.Buttons[i] {
				same = false
			}
		}
	}
	if same {
		return
	}
	dpiMoved := o.lay.DPI != L.DPI
	o.lay = L
	const noZ = 0x4 // SWP_NOZORDER
	for i, b := range o.buttons {
		if i < len(L.Buttons) {
			r := L.Buttons[i]
			call(pSetWindowPos, b, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), noZ|swpNoActivate)
			call(pInvalidateRect, b, 0, 0)
		}
	}
	if o.closeBtn != 0 {
		r := L.Close
		call(pSetWindowPos, o.closeBtn, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), noZ|swpNoActivate)
		call(pInvalidateRect, o.closeBtn, 0, 0)
	}
	if o.edit != 0 {
		r := L.Edit
		call(pSetWindowPos, o.edit, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), noZ|swpNoActivate)
		if dpiMoved {
			call(pSendMessageW, o.edit, wmSetFont, u.font(L.DPI, FontEdit), 1)
		}
	}
	call(pInvalidateRect, o.hwnd, 0, 0)
}

func (u *UI) refreshButtons(o *overlay) {
	waiting := !o.w.EnableAt.IsZero() && time.Now().Before(o.w.EnableAt)
	on := FirstButtonOn(waiting, o.w.Match, u.editText(o))
	o.enabled = on
	for i, b := range o.buttons {
		label := o.w.Buttons[i]
		e := uintptr(1)
		if !on && i == 0 {
			e = 0
			if waiting {
				label = CountdownLabel(label, int(time.Until(o.w.EnableAt).Seconds())+1)
			}
		}
		if o.labels[i] != label {
			o.labels[i] = label
			call(pSetWindowTextW, b, uintptr(unsafe.Pointer(u16(label)))) // for screen readers
		}
		call(pEnableWindow, b, e)
		call(pInvalidateRect, b, 0, 0)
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
	if i < 0 || i >= len(o.buttons) {
		return
	}
	if i == 0 && !o.enabled {
		return
	}
	text := u.editText(o)
	if i == 0 && o.w.Match != "" && !SentenceMatches(text, o.w.Match) {
		return // never the first button for a sentence that doesn't match, whatever its look
	}
	name := o.w.Name
	if u.OnButton != nil {
		go u.OnButton(name, i, text)
	}
}

func (o *overlay) buttonIndex(h uintptr) int {
	if h == 0 {
		return -1
	}
	for i, b := range o.buttons {
		if b == h {
			return i
		}
	}
	return -1
}

// escIndex is the button Esc presses, or -1.
func (o *overlay) escIndex() int {
	if o.w.Esc == "" {
		return -1
	}
	for i, b := range o.w.Buttons {
		if b == o.w.Esc {
			return i
		}
	}
	return -1
}

// key handles a key pressed in one of our windows (from the message loop). It returns true when the key
// is used up. Enter presses a button only when the person moved to it with Tab (or types in the text box),
// never by itself: a stray Enter can't answer "Yes, I was studying" or close a block screen.
func (u *UI) key(o *overlay, m *msg) bool {
	switch m.WParam {
	case vkReturn:
		if o.edit != 0 && m.Hwnd == o.edit {
			if len(o.buttons) > 0 && call(pIsWindowVisible, o.buttons[0]) != 0 {
				u.pressed(o, 0)
			}
		} else if i := o.buttonIndex(call(pGetFocus)); i >= 0 && o.kbNav {
			u.pressed(o, i)
		}
		return true
	case vkEscape:
		if i := o.escIndex(); i >= 0 {
			u.pressed(o, i)
		}
		return true
	case vkTab:
		if !o.kbNav {
			o.kbNav = true
			for _, b := range o.buttons {
				call(pInvalidateRect, b, 0, 0)
			}
		}
	}
	return false
}

// mouse tracks hover and clicks on our buttons (from the message loop).
func (u *UI) mouse(o *overlay, m *msg) {
	if o.closeBtn != 0 && m.Hwnd == o.closeBtn {
		switch m.Message {
		case wmMouseMove:
			if !o.hotClose {
				o.hotClose = true
				tme := trackMouseEvent{Flags: 2 /*TME_LEAVE*/, Hwnd: m.Hwnd}
				tme.Size = uint32(unsafe.Sizeof(tme))
				call(pTrackMouseEvent, uintptr(unsafe.Pointer(&tme)))
				call(pInvalidateRect, m.Hwnd, 0, 0)
			}
		case wmMouseLeave:
			o.hotClose = false
			call(pInvalidateRect, m.Hwnd, 0, 0)
		}
		return
	}
	i := o.buttonIndex(m.Hwnd)
	switch m.Message {
	case wmMouseMove:
		if i >= 0 && o.hot != i {
			old := o.hot
			o.hot = i
			tme := trackMouseEvent{Flags: 2 /*TME_LEAVE*/, Hwnd: m.Hwnd}
			tme.Size = uint32(unsafe.Sizeof(tme))
			call(pTrackMouseEvent, uintptr(unsafe.Pointer(&tme)))
			call(pInvalidateRect, m.Hwnd, 0, 0)
			if old >= 0 {
				call(pInvalidateRect, o.buttons[old], 0, 0)
			}
		}
	case wmMouseLeave:
		if i >= 0 && o.hot == i {
			o.hot = -1
			call(pInvalidateRect, m.Hwnd, 0, 0)
		}
	case wmLButtonDown:
		if o.kbNav {
			o.kbNav = false
			for _, b := range o.buttons {
				call(pInvalidateRect, b, 0, 0)
			}
		}
	}
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	Hwnd      uintptr
	HoverTime uint32
}

type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type drawItemStruct struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	HwndItem, Hdc                                 uintptr
	RcItem                                        rect
	ItemData                                      uintptr
}

const (
	odsSelected = 0x1
	odsDisabled = 0x4
	odsFocus    = 0x10
)

// layoutNow lays the window out for its client area as it is now. WM_PAINT uses it, so a paint always
// draws the full content, whatever happened before.
func (u *UI) layoutNow(o *overlay) Layout {
	if o.dpi == 0 {
		o.dpi = monitorDPI(0, o.hwnd)
	}
	screen := o.screen
	if o.w.FullScreen || screen.empty() {
		var cr rect
		call(pGetClientRect, o.hwnd, uintptr(unsafe.Pointer(&cr)))
		screen = cr
	}
	return Lay(o.content(), u.measurer(o.dpi), o.dpi, screen)
}

func (u *UI) paint(o *overlay, h uintptr) {
	var ps paintStruct
	dc := call(pBeginPaint, h, uintptr(unsafe.Pointer(&ps)))
	defer call(pEndPaint, h, uintptr(unsafe.Pointer(&ps)))
	var cr rect
	call(pGetClientRect, h, uintptr(unsafe.Pointer(&cr)))
	if cr.empty() {
		return
	}
	L := u.layoutNow(o)
	u.moveControls(o, L)
	cv, mdc := o.buf.get(dc, int(cr.Right), int(cr.Bottom))
	if cv == nil {
		// No back buffer (out of memory): paint straight onto the window, still whole.
		call(pFillRect, dc, uintptr(unsafe.Pointer(&cr)), u.brush(ColSurface))
		u.drawTexts(dc, L)
		return
	}
	PaintBackground(cv, L, o.editFocus)
	call(pGdiFlush)
	u.drawTexts(mdc, L)
	call(pBitBlt, dc, 0, 0, uintptr(cr.Right), uintptr(cr.Bottom), mdc, 0, 0, srcCopy)
}

// drawItem paints an owner-drawn button: rounded, by style, with hover, pressed, focus and greyed states.
func (u *UI) drawItem(o *overlay, d *drawItemStruct) {
	if d.CtlID == closeID {
		u.drawClose(o, d)
		return
	}
	i := int(d.CtlID) - btnBase
	if i < 0 || i >= len(o.buttons) {
		return
	}
	w, h := int(d.RcItem.Right-d.RcItem.Left), int(d.RcItem.Bottom-d.RcItem.Top)
	var b paintBuf
	defer b.free()
	cv, mdc := b.get(d.Hdc, w, h)
	if cv == nil {
		return
	}
	dpi := o.dpi
	if dpi == 0 {
		dpi = 96
	}
	st := BtnState{Hover: o.hot == i, Pressed: d.ItemState&odsSelected != 0, Focus: d.ItemState&odsFocus != 0 && o.kbNav, Disabled: d.ItemState&odsDisabled != 0}
	style := o.content().ButtonStyle(i)
	look := ButtonLook(style, st, ColSurface)
	ring := Scale(spRing, dpi)
	radius := Scale(spRadiusBtn, dpi)
	if style == StyleChip {
		radius = (int32(h) - 2*ring) / 2 // a pill
	}
	cv.PaintButton(look, ColSurface, ring, radius, max(1, Scale(1, dpi)))
	call(pGdiFlush)
	inner := rect{0, 0, int32(w), int32(h)}.inset(ring)
	if st.Pressed {
		inner = inner.offset(0, 1)
	}
	call(pSetBkMode, mdc, 1)
	old := call(pSelectObject, mdc, u.font(dpi, FontButton))
	call(pSetTextColor, mdc, colorref(look.Text))
	call(pDrawTextW, mdc, uintptr(unsafe.Pointer(u16(o.labels[i]))), ^uintptr(0), uintptr(unsafe.Pointer(&inner)), dtCenter|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllips)
	call(pSelectObject, mdc, old)
	call(pBitBlt, d.Hdc, uintptr(d.RcItem.Left), uintptr(d.RcItem.Top), uintptr(w), uintptr(h), mdc, 0, 0, srcCopy)
}

// drawClose paints the caption's ×: text-2 on the caption, text on surface-2 when hovered or focused.
func (u *UI) drawClose(o *overlay, d *drawItemStruct) {
	w, h := int(d.RcItem.Right-d.RcItem.Left), int(d.RcItem.Bottom-d.RcItem.Top)
	var b paintBuf
	defer b.free()
	cv, mdc := b.get(d.Hdc, w, h)
	if cv == nil {
		return
	}
	dpi := o.dpi
	if dpi == 0 {
		dpi = 96
	}
	bg, fg := ColSurface, ColText2
	if o.hotClose || d.ItemState&odsSelected != 0 || (d.ItemState&odsFocus != 0 && o.kbNav) {
		bg, fg = ColSurface2, ColText
	}
	PaintCloseGlyph(cv, dpi, bg, fg)
	call(pGdiFlush)
	call(pBitBlt, d.Hdc, uintptr(d.RcItem.Left), uintptr(d.RcItem.Top), uintptr(w), uintptr(h), mdc, 0, 0, srcCopy)
}

// drawTexts draws the layout's lines of text.
func (u *UI) drawTexts(dc uintptr, L Layout) {
	call(pSetBkMode, dc, 1)
	old := call(pSelectObject, dc, u.font(L.DPI, FontBody))
	for _, t := range L.Texts {
		call(pSelectObject, dc, u.font(L.DPI, t.Font))
		call(pSetTextColor, dc, colorref(t.Color))
		r := t.R
		if !t.Tabular {
			call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(t.Text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllips)
			continue
		}
		// Digits each in a cell as wide as the widest digit, so "28:14" doesn't jiggle as it counts.
		cell := u.digitCell(L.DPI, t.Font)
		x := r.Left
		for _, ch := range t.Text {
			s := string(ch)
			adv := u.textWidth(L.DPI, t.Font, s)
			if ch >= '0' && ch <= '9' {
				adv = cell
			}
			box := rect{x, r.Top, x + adv, r.Bottom}
			call(pDrawTextW, dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&box)), dtSingleLine|dtVCenter|dtCenter|dtNoPrefix)
			x += adv
		}
	}
	call(pSelectObject, dc, old)
}

func (u *UI) overlayProc(o *overlay, h uintptr, m uint32, wp, lp uintptr) (uintptr, bool) {
	switch m {
	case wmNcCalcSize:
		if wp != 0 && !o.w.FullScreen {
			return 0, true // the whole window is client area: our own caption replaces Windows'
		}
		return 0, false
	case wmNcHitTest:
		if o.w.FullScreen {
			return 0, false
		}
		// Our caption drags the window, as Windows' did; the rest is client area (no resizing).
		var wr rect
		call(pGetWindowRect, h, uintptr(unsafe.Pointer(&wr)))
		x, y := int32(int16(lp&0xFFFF))-wr.Left, int32(int16((lp>>16)&0xFFFF))-wr.Top
		if c := o.lay.Caption; x >= c.Left && x < c.Right && y >= 0 && y < c.Bottom && !(x >= o.lay.Close.Left && y >= o.lay.Close.Top) {
			return 2 /*HTCAPTION*/, true
		}
		return 1 /*HTCLIENT*/, true
	case 0x0086: // WM_NCACTIVATE: let Windows track activation without painting its caption over ours
		if o.w.FullScreen {
			return 0, false
		}
		r, _, _ := pDefWindowProcW.Call(h, uintptr(m), wp, ^uintptr(0))
		return r, true
	case wmEraseBkgnd:
		return 1, true // WM_PAINT paints everything from the back buffer
	case wmPaint:
		u.paint(o, h)
		return 0, true
	case wmDrawItem:
		// lp points at a DRAWITEMSTRUCT owned by Windows for this call.
		u.drawItem(o, *(**drawItemStruct)(unsafe.Pointer(&lp)))
		return 1, true
	case wmCtlColorEdit, wmCtlColorStatic:
		if lp != 0 && lp == o.edit {
			call(pSetTextColor, wp, colorref(ColText))
			call(pSetBkColor, wp, colorref(ColSurface2))
			return u.brush(ColSurface2), true
		}
		return 0, false
	case wmCommand:
		id := int(wp & 0xFFFF)
		if id == editID && o.edit != 0 {
			switch (wp >> 16) & 0xFFFF {
			case 0x100: // EN_SETFOCUS
				o.editFocus = true
				call(pInvalidateRect, h, 0, 0)
			case 0x200: // EN_KILLFOCUS
				o.editFocus = false
				call(pInvalidateRect, h, 0, 0)
			case 0x300: // EN_CHANGE: the first button wakes only once the sentence matches
				// Repaint the whole box, so the hint goes with the first letter and comes back when it is empty.
				call(pInvalidateRect, o.edit, 0, 1)
				if o.w.Match != "" {
					u.refreshButtons(o)
				}
			}
			return 0, true
		}
		if id >= btnBase && id < btnBase+len(o.buttons) && (wp>>16)&0xFFFF == 0 /*BN_CLICKED*/ {
			u.pressed(o, id-btnBase)
		}
		if id == closeID && (wp>>16)&0xFFFF == 0 {
			return u.overlayProc(o, h, wmClose, 0, 0)
		}
		return 0, true
	case wmDpiChanged:
		u.place(o)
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
		if !o.enabled || o.w.Match != "" { // counting down, or waiting for the sentence
			u.refreshButtons(o)
		}
		if was != o.enabled {
			call(pInvalidateRect, h, 0, 0)
		}
		if o.w.FullScreen {
			call(pSetWindowPos, h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		}
		return 0, true
	case wmClose:
		// Alt+F4 is reported as ButtonClosed; the program decides what it means (the offline timer pauses,
		// the away prompt answers No, the uninstall check keeps Study Guard). The full-screen block can't be
		// closed this way.
		if !o.w.FullScreen && u.OnButton != nil {
			name, text := o.w.Name, u.editText(o)
			go u.OnButton(name, ButtonClosed, text)
		}
		return 0, true
	}
	return 0, false
}

// ---------- drawing helpers ----------

const srcCopy = 0x00CC0020

func colorref(c Color) uintptr { return rgb(c.R, c.G, c.B) }

// brush is a solid brush in a token colour, made once.
func (u *UI) brush(c Color) uintptr {
	if b, ok := u.brushes[c]; ok {
		return b
	}
	b := call(pCreateSolidBrush, colorref(c))
	u.brushes[c] = b
	return b
}

type bitmapInfo struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	ClrUsed, ClrImportant  uint32
	Colors                 [1]uint32
}

// paintBuf is a back buffer: a memory DC with a 32-bit DIB section whose pixels a Canvas draws into.
type paintBuf struct {
	dc, bmp, old uintptr
	cv           *Canvas
}

func (b *paintBuf) get(ref uintptr, w, h int) (*Canvas, uintptr) {
	if w <= 0 || h <= 0 {
		return nil, 0
	}
	if b.cv != nil && b.cv.W == w && b.cv.H == h {
		return b.cv, b.dc
	}
	b.free()
	dc := call(pCreateCompatDC, ref)
	if dc == 0 {
		return nil, 0
	}
	bi := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bmp := call(pCreateDIBSection, ref, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		if bmp != 0 {
			call(pDeleteObject, bmp)
		}
		call(pDeleteDC, dc)
		return nil, 0
	}
	b.dc, b.bmp = dc, bmp
	b.old = call(pSelectObject, dc, bmp)
	b.cv = &Canvas{W: w, H: h, Pix: unsafe.Slice((*uint32)(bits), w*h)}
	return b.cv, b.dc
}

func (b *paintBuf) free() {
	if b.dc != 0 {
		call(pSelectObject, b.dc, b.old)
		call(pDeleteDC, b.dc)
	}
	if b.bmp != 0 {
		call(pDeleteObject, b.bmp)
	}
	*b = paintBuf{}
}

// ---------- fonts and measuring ----------

type fontKey struct {
	dpi  int
	role FontRole
}

// font is a font role at a DPI, made once: Segoe UI Variable (Display or Text), or Segoe UI where that
// isn't installed (CreateFont silently gives another face, so the face we got is checked).
func (u *UI) font(dpi int, role FontRole) uintptr {
	k := fontKey{dpi, role}
	if f, ok := u.fonts[k]; ok {
		return f
	}
	spec := Fonts[role]
	var f uintptr
	for _, ch := range FaceChoices(role) {
		f = mkFont(Scale(spec.Size, dpi), int(ch.Weight), ch.Face)
		// CreateFont silently gives another face when the one asked for isn't there: check what we got.
		if strings.EqualFold(u.faceOf(f), ch.Face) {
			break
		}
		if ch.Face != FaceFallback {
			call(pDeleteObject, f)
		}
	}
	u.fonts[k] = f
	return f
}

func (u *UI) faceOf(f uintptr) string {
	if u.mdc == 0 || f == 0 {
		return ""
	}
	old := call(pSelectObject, u.mdc, f)
	defer call(pSelectObject, u.mdc, old)
	buf := make([]uint16, 64)
	n := call(pGetTextFaceW, u.mdc, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

type size struct{ CX, CY int32 }

func (u *UI) textWidth(dpi int, role FontRole, s string) int32 {
	if s == "" || u.mdc == 0 {
		return 0
	}
	old := call(pSelectObject, u.mdc, u.font(dpi, role))
	defer call(pSelectObject, u.mdc, old)
	w := utf16.Encode([]rune(s))
	var sz size
	call(pGetTextExtent, u.mdc, uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)), uintptr(unsafe.Pointer(&sz)))
	return sz.CX
}

// digitCell is the width of the widest digit in a font.
func (u *UI) digitCell(dpi int, role FontRole) int32 {
	k := fontKey{dpi, role}
	if c, ok := u.cells[k]; ok {
		return c
	}
	var c int32
	for d := '0'; d <= '9'; d++ {
		c = max(c, u.textWidth(dpi, role, string(d)))
	}
	u.cells[k] = c
	return c
}

type winMeasurer struct {
	u   *UI
	dpi int
}

func (m winMeasurer) Width(f FontRole, s string) int32 {
	if !Fonts[f].Tabular {
		return m.u.textWidth(m.dpi, f, s)
	}
	var w int32
	for _, ch := range s {
		if ch >= '0' && ch <= '9' {
			w += m.u.digitCell(m.dpi, f)
		} else {
			w += m.u.textWidth(m.dpi, f, string(ch))
		}
	}
	return w
}

func (u *UI) measurer(dpi int) Measurer { return winMeasurer{u, dpi} }

// ---------- DPI and the window frame ----------

// monitorDPI is the DPI of a monitor (GetDpiForMonitor, Windows 8.1+), else of the window (Windows 10
// 1607+), else of the system.
func monitorDPI(mon, h uintptr) int {
	if mon != 0 && pGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := pGetDpiForMonitor.Call(mon, 0 /*MDT_EFFECTIVE_DPI*/, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dy >= 72 {
			return int(dy)
		}
	}
	if h != 0 {
		if d := int(call(pGetDpiForWindow, h)); d >= 72 {
			return d
		}
	}
	return systemDPI()
}

func dwmSet(h uintptr, attr uintptr, v uint32) bool {
	if pDwmSetWindowAttribute.Find() != nil {
		return false
	}
	r, _, _ := pDwmSetWindowAttribute.Call(h, attr, uintptr(unsafe.Pointer(&v)), 4)
	return r == 0
}

// darkFrame gives a dialog a dark caption that matches the card (Windows 10 1809+ / 11) and rounded
// corners (Windows 11); the full-screen block gets square corners. Older Windows ignores what it lacks.
func darkFrame(h uintptr, fullScreen bool) {
	if !dwmSet(h, 20 /*DWMWA_USE_IMMERSIVE_DARK_MODE*/, 1) {
		dwmSet(h, 19 /*the same, before Windows 10 20H1*/, 1)
	}
	if fullScreen {
		dwmSet(h, 33 /*DWMWA_WINDOW_CORNER_PREFERENCE*/, 1 /*DWMWCP_DONOTROUND*/)
		return
	}
	dwmSet(h, 33, 2 /*DWMWCP_ROUND*/)
	dwmSet(h, 34 /*DWMWA_BORDER_COLOR*/, uint32(colorref(ColBorder)))
	dwmSet(h, 35 /*DWMWA_CAPTION_COLOR*/, uint32(colorref(ColSurface)))
	dwmSet(h, 36 /*DWMWA_TEXT_COLOR*/, uint32(colorref(ColText2)))
}

var pDwmExtendFrameIntoClientArea = dwmapi.NewProc("DwmExtendFrameIntoClientArea")

// extendFrame keeps DWM's drop shadow on a window without Windows' caption: a 1px frame margin is enough.
// The painted pixels are opaque (Canvas sets alpha), so that 1px edge shows the window's border colour.
func extendFrame(h uintptr) {
	if pDwmExtendFrameIntoClientArea.Find() != nil {
		return
	}
	m := [4]int32{1, 1, 1, 1}
	pDwmExtendFrameIntoClientArea.Call(h, uintptr(unsafe.Pointer(&m[0])))
}

// cloak hides a shown window from the screen while it paints its first frame (Windows 8+).
func cloak(h uintptr, on bool) {
	v := uint32(0)
	if on {
		v = 1
	}
	dwmSet(h, 13 /*DWMWA_CLOAK*/, v)
}
