package win

// This file has no build tag so the layout sums are tested on any OS.
//
// Every native window is laid out here, from its content, a text measurer and the window's DPI, by pure
// functions. The Windows side only measures text, paints what the layout says and moves the controls.
// WM_PAINT lays the window out again from scratch every time, so a paint never depends on a layout that
// hasn't happened yet (bug #10: the full-screen block was once captured with no text).

import (
	"strconv"
	"strings"
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

// Scale turns 96-DPI pixels into pixels at dpi (rounded).
func Scale(n int32, dpi int) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	v := int64(n) * int64(dpi)
	if v >= 0 {
		return int32((v + 48) / 96)
	}
	return -int32((-v + 48) / 96)
}

// Measurer gives the width of a line of text in a font role, in pixels at the layout's DPI.
type Measurer interface {
	Width(f FontRole, s string) int32
}

// Stat is a key number with its label, shown large ("Studied today" / "4h 59m").
type Stat struct {
	Label, Value string
	Tone         string // ToneStudy, ToneAccent, ... ("" = plain text colour)
}

// Content is what a window shows.
type Content struct {
	Title      string
	Stats      []Stat
	Body       string // paragraphs split by "\n"
	Emph       string // a line in bold above the text box (the sentence to type)
	Edit       bool
	Buttons    []string
	Styles     []string // one per button; missing ones are secondary
	State      string
	FullScreen bool
}

// TextRun is one line of text to draw.
type TextRun struct {
	Font    FontRole
	Color   Color
	Text    string
	R       rect // the line's box; text is drawn at its top left
	Tabular bool
}

// Layout is where everything in a window goes, in client pixels.
type Layout struct {
	DPI              int
	ClientW, ClientH int32
	Card             rect
	Radius           int32
	Bar              int32
	BarColor         Color
	FullScreen       bool
	Texts            []TextRun
	Buttons          []rect // each button's window, by button number (the visible button is inset by Ring)
	Ring             int32
	Order            []int // button numbers left to right; also the Tab order
	Field            rect  // the text box's painted frame
	Edit             rect  // the EDIT control inside it
}

// CountdownLabel is the label of a button that wakes up later: "Remove in 57 s" (the button is greyed
// and says why, instead of a bare greyed label).
func CountdownLabel(label string, secs int) string {
	if secs < 1 {
		secs = 1
	}
	return label + " in " + strconv.Itoa(secs) + " s"
}

// ButtonStyle is the style of button i (secondary when not given).
func (c Content) ButtonStyle(i int) string {
	if i < len(c.Styles) && c.Styles[i] != "" {
		return c.Styles[i]
	}
	return StyleSecondary
}

// ButtonOrder puts buttons left to right: text buttons and destructive ones on the left (in their own
// order), then secondary ones, then the primary button last, on the right where the eye ends. Tab goes in
// the same order.
func ButtonOrder(c Content) []int {
	var left, mid, right []int
	for i := range c.Buttons {
		switch c.ButtonStyle(i) {
		case StyleQuiet, StyleDanger:
			left = append(left, i)
		case StylePrimary:
			right = append(right, i)
		default:
			mid = append(mid, i)
		}
	}
	return append(append(left, mid...), right...)
}

// WrapText breaks text into lines no wider than w. "\n" starts a new line. A word wider than a line is
// broken between characters.
func WrapText(m Measurer, f FontRole, s string, w int32) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			continue
		}
		line := ""
		for _, word := range words {
			try := word
			if line != "" {
				try = line + " " + word
			}
			if m.Width(f, try) <= w {
				line = try
				continue
			}
			if line != "" {
				out = append(out, line)
				line = ""
			}
			// The word alone: break it if it doesn't fit.
			for m.Width(f, word) > w {
				r := []rune(word)
				n := len(r) - 1
				for n > 1 && m.Width(f, string(r[:n])) > w {
					n--
				}
				out = append(out, string(r[:n]))
				word = string(r[n:])
			}
			line = word
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// Lay lays a window out. screen is the monitor (full screen) or its work area (a dialog), in pixels.
func Lay(c Content, m Measurer, dpi int, screen rect) Layout {
	px := func(n int32) int32 { return Scale(n, dpi) }
	line := func(f FontRole) int32 { return px(Fonts[f].Line) }
	sw, sh := screen.Right-screen.Left, screen.Bottom-screen.Top
	L := Layout{DPI: dpi, Bar: px(spBar), BarColor: StateColor(c.State), FullScreen: c.FullScreen, Ring: px(spRing)}

	cardW := px(spDialogW)
	if c.FullScreen {
		cardW = px(spCardW)
		L.Radius = px(spRadiusCard)
	}
	if lim := sw - 2*px(spScreenEdge); cardW > lim && lim > 0 {
		cardW = lim
	}
	pad := px(spPad)
	cw := cardW - 2*pad
	x0 := pad
	y := L.Bar + pad

	// Title.
	tf := FontTitle
	if c.FullScreen {
		tf = FontTitleFull
	}
	for _, ln := range WrapText(m, tf, c.Title, cw) {
		L.Texts = append(L.Texts, TextRun{Font: tf, Color: ColText, Text: ln, R: rect{x0, y, x0 + cw, y + line(tf)}})
		y += line(tf)
	}

	// The key numbers, side by side when they fit, else one under another.
	if len(c.Stats) > 0 {
		y += px(spGap)
		n := int32(len(c.Stats))
		colW := (cw - px(spGap)*(n-1)) / n
		side := true
		for _, s := range c.Stats {
			if m.Width(FontStat, s.Value) > colW || m.Width(FontMeta, s.Label) > colW {
				side = false
			}
		}
		rowH := line(FontMeta) + px(spStatLabel) + line(FontStat)
		for i, s := range c.Stats {
			sx, sy, w := x0, y, cw
			if side {
				sx, w = x0+int32(i)*(colW+px(spGap)), colW
			} else {
				sy = y + int32(i)*(rowH+px(spPara))
			}
			L.Texts = append(L.Texts,
				TextRun{Font: FontMeta, Color: ColText3, Text: s.Label, R: rect{sx, sy, sx + w, sy + line(FontMeta)}},
				TextRun{Font: FontStat, Color: ToneColor(s.Tone), Text: s.Value, Tabular: true,
					R: rect{sx, sy + line(FontMeta) + px(spStatLabel), sx + w, sy + rowH}})
		}
		if side {
			y += rowH
		} else {
			y += n*rowH + (n-1)*px(spPara)
		}
	}

	// Body paragraphs.
	if strings.TrimSpace(c.Body) != "" {
		y += px(spGap)
		first := true
		for _, para := range strings.Split(c.Body, "\n") {
			lines := WrapText(m, FontBody, para, cw)
			if len(lines) == 0 {
				continue
			}
			if !first {
				y += px(spPara)
			}
			first = false
			for _, ln := range lines {
				L.Texts = append(L.Texts, TextRun{Font: FontBody, Color: ColText2, Text: ln, R: rect{x0, y, x0 + cw, y + line(FontBody)}})
				y += line(FontBody)
			}
		}
	}

	// The sentence to type, then the text box.
	if c.Emph != "" {
		y += px(spGap)
		for _, ln := range WrapText(m, FontEmph, c.Emph, cw) {
			L.Texts = append(L.Texts, TextRun{Font: FontEmph, Color: ColText, Text: ln, R: rect{x0, y, x0 + cw, y + line(FontEmph)}})
			y += line(FontEmph)
		}
	}
	if c.Edit {
		y += px(spPara)
		L.Field = rect{x0, y, x0 + cw, y + px(spEditH)}
		eh := line(FontEdit)
		ey := y + (px(spEditH)-eh)/2
		L.Edit = rect{x0 + px(spEditPadX), ey, x0 + cw - px(spEditPadX), ey + eh}
		y += px(spEditH)
	}

	// Buttons: a footer row, widths fitted to their labels.
	if n := len(c.Buttons); n > 0 {
		y += px(spAboveBtns)
		gap, bh := px(spBtnGap), px(spBtnH)
		ws := make([]int32, n)
		var total int32
		for i, lb := range c.Buttons {
			ws[i] = max(px(spBtnMinW), m.Width(FontButton, lb)+2*px(spBtnPadX))
			total += ws[i]
		}
		total += gap * int32(n-1)
		if total > cw {
			each := (cw - gap*int32(n-1)) / int32(n)
			for i := range ws {
				ws[i] = each
			}
		}
		L.Order = ButtonOrder(c)
		L.Buttons = make([]rect, n)
		// The left group from the left edge, the rest from the right edge.
		lx := x0
		k := 0
		for ; k < len(L.Order); k++ {
			i := L.Order[k]
			if s := c.ButtonStyle(i); s != StyleQuiet && s != StyleDanger {
				break
			}
			L.Buttons[i] = rect{lx, y, lx + ws[i], y + bh}
			lx += ws[i] + gap
		}
		rx := x0 + cw
		for j := len(L.Order) - 1; j >= k; j-- {
			i := L.Order[j]
			L.Buttons[i] = rect{rx - ws[i], y, rx, y + bh}
			rx -= ws[i] + gap
		}
		if rx+gap < lx { // the two groups would meet: one even row instead
			bx := x0
			for _, i := range L.Order {
				L.Buttons[i] = rect{bx, y, bx + ws[i], y + bh}
				bx += ws[i] + gap
			}
		}
		for i := range L.Buttons {
			L.Buttons[i] = L.Buttons[i].inset(-L.Ring)
		}
		y += bh
	}
	y += pad
	cardH := y

	// Place the card: a dialog is all card; the full-screen card sits a little above the middle.
	var dx, dy int32
	if c.FullScreen {
		L.ClientW, L.ClientH = sw, sh
		dx = (sw - cardW) / 2
		dy = (sh - cardH) * 9 / 20
		if dy < 0 {
			dy = 0
		}
	} else {
		L.ClientW, L.ClientH = cardW, cardH
	}
	L.Card = rect{dx, dy, dx + cardW, dy + cardH}
	for i := range L.Texts {
		L.Texts[i].R = L.Texts[i].R.offset(dx, dy)
	}
	for i := range L.Buttons {
		L.Buttons[i] = L.Buttons[i].offset(dx, dy)
	}
	if c.Edit {
		L.Field, L.Edit = L.Field.offset(dx, dy), L.Edit.offset(dx, dy)
	}
	return L
}

// PaintBackground paints everything that isn't text or a control: the screen, the card with its state
// bar, and the text box's frame.
func PaintBackground(cv *Canvas, L Layout, editFocused bool) {
	if L.FullScreen {
		cv.Fill(ColBg)
		cv.PaintCard(L.Card, L.Radius, L.Bar, L.BarColor, true)
	} else {
		cv.Fill(ColSurface)
		cv.PaintCard(L.Card, 0, L.Bar, L.BarColor, false)
	}
	if !L.Field.empty() {
		cv.PaintField(L.Field, Scale(spRadiusBtn, L.DPI), max(1, Scale(1, L.DPI)), editFocused)
	}
}
