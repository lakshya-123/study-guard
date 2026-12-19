package win

// This file has no build tag so the layout sums are tested on any OS.
//
// Every native window is laid out here, from its content, a text measurer and the window's DPI, by pure
// functions. The Windows side only measures text, paints what the layout says and moves the controls.
// WM_PAINT lays the window out again from scratch every time, so a paint never depends on a layout that
// hasn't happened yet (bug #10: the full-screen block was once captured with no text).

import (
	"fmt"
	"math"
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
	// Note is one 12px text-3 line under the numbers (the page "Back to ..." opens), cut with "…" to fit.
	Note string
}

// EditHint is the placeholder of a window's text box while it is empty (drawn in ColHint).
const EditHint = "Type the sentence above"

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
	Pad              int32 // the card's padding
	// A dialog's own caption (Windows' caption is turned off): the 16px shield, "Study Guard" and the ×
	// button that closes the window (as Alt+F4). Empty for the full-screen block.
	Caption rect
	Close   rect
	// The shield beside "Study Guard" (the caption's, or the full-screen card's brand line).
	Shield rect
	// The sentence to type sits in a surface-2 chip, in a monospaced face.
	Chip rect
	// Boxed stats (the full-screen block, as the extension's block page): the box and its 1px dividers.
	StatBox  rect
	Dividers []rect
}

// CountdownLabel is the label of a button that wakes up later: "Remove in 0:57" (the button is greyed and
// says why, instead of a bare greyed label). The countdown is m:ss with no leading zero, as every
// countdown in Study Guard.
func CountdownLabel(label string, secs int) string {
	if secs < 1 {
		secs = 1
	}
	return label + " in " + strconv.Itoa(secs/60) + ":" + fmt.Sprintf("%02d", secs%60)
}

// SentenceMatches: has the person typed the sentence (case, spaces and a full stop at the end don't matter)?
func SentenceMatches(typed, want string) bool {
	norm := func(s string) string {
		return strings.Join(strings.Fields(strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!"))), " ")
	}
	return want != "" && norm(typed) == norm(want)
}

// FirstButtonOn: may a window's first button be pressed? Not while it counts down, and, when the window
// asks for a sentence (match), not until the text box holds it.
func FirstButtonOn(waiting bool, match, typed string) bool {
	if waiting {
		return false
	}
	return match == "" || SentenceMatches(typed, match)
}

// FitText cuts s with "…" so it is no wider than w (s as it is when it fits).
func FitText(m Measurer, f FontRole, s string, w int32) string {
	if m.Width(f, s) <= w {
		return s
	}
	r := []rune(s)
	for n := len(r) - 1; n > 0; n-- {
		t := strings.TrimRight(string(r[:n]), " ") + "…"
		if m.Width(f, t) <= w {
			return t
		}
	}
	return ""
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
	var flow, left, mid, right []int
	for i := range c.Buttons {
		switch c.ButtonStyle(i) {
		case StyleChip, StyleLink: // in the text, above the footer: first in Tab order, in their own order
			flow = append(flow, i)
		case StyleQuiet, StyleDanger:
			left = append(left, i)
		case StylePrimary:
			right = append(right, i)
		default:
			mid = append(mid, i)
		}
	}
	return append(append(append(flow, left...), mid...), right...)
}

// words splits text at its spaces, tabs and line ends, never at a no-break space (U+00A0): "9:29\u00a0PM"
// stays one word, so a clock time never breaks from its AM or PM.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' })
}

// WrapText breaks text into lines no wider than w. "\n" starts a new line. A word wider than a line is
// broken between characters. A paragraph that needs more than one line breaks between sentences when
// whole sentences fit on as few lines, and otherwise never leaves one word alone on its last line (an
// orphan): "VLC media player is blocked until 4 AM." / "2 passes left in Study Guard.", at any DPI.
func WrapText(m Measurer, f FontRole, s string, w int32) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		lines := wrapGreedy(m, f, para, w)
		if len(lines) > 1 {
			if bySent := wrapSentences(m, f, para, w); bySent != nil && len(bySent) <= len(lines) {
				lines = bySent
			} else {
				lines = fixOrphan(m, f, lines, w)
			}
		}
		out = append(out, lines...)
	}
	return out
}

// wrapSentences puts whole sentences on lines, as many as fit on each; nil when a sentence doesn't fit on
// a line by itself or the paragraph is one sentence.
func wrapSentences(m Measurer, f FontRole, para string, w int32) []string {
	var sents []string
	cur := ""
	for _, word := range words(para) {
		if cur != "" {
			cur += " "
		}
		cur += word
		if strings.HasSuffix(word, ".") || strings.HasSuffix(word, "?") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, ":") {
			sents = append(sents, cur)
			cur = ""
		}
	}
	if cur != "" {
		sents = append(sents, cur)
	}
	if len(sents) < 2 {
		return nil
	}
	var out []string
	line := ""
	for _, st := range sents {
		if m.Width(f, st) > w {
			return nil
		}
		if line != "" && m.Width(f, line+" "+st) <= w {
			line += " " + st
			continue
		}
		if line != "" {
			out = append(out, line)
		}
		line = st
	}
	return append(out, line)
}

// fixOrphan moves the last word of the line before down to a last line that holds one word, when it fits.
func fixOrphan(m Measurer, f FontRole, lines []string, w int32) []string {
	n := len(lines)
	last := words(lines[n-1])
	prev := words(lines[n-2])
	if len(last) != 1 || len(prev) < 3 {
		return lines
	}
	moved := prev[len(prev)-1] + " " + last[0]
	if m.Width(f, moved) > w {
		return lines
	}
	out := append([]string(nil), lines[:n-2]...)
	return append(out, strings.Join(prev[:len(prev)-1], " "), moved)
}

// wrapGreedy fills each line with as many words as fit.
func wrapGreedy(m Measurer, f FontRole, para string, w int32) []string {
	var out []string
	line := ""
	for _, word := range words(para) {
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
	return out
}

// Lay lays a window out. screen is the monitor (full screen) or its work area (a dialog), in pixels.
//
// A dialog: the state bar, its own 40px caption (shield, "Study Guard", ×), the title, the key number shown
// large, the body, then the buttons on a footer row. The full-screen block is the extension's block page:
// a 560px card with 32px padding, the brand line, a 28px title, the body, the numbers in boxes side by side
// and the buttons on the right.
func Lay(c Content, m Measurer, dpi int, screen rect) Layout {
	px := func(n int32) int32 { return Scale(n, dpi) }
	line := func(f FontRole) int32 { return px(Fonts[f].Line) }
	sw, sh := screen.Right-screen.Left, screen.Bottom-screen.Top
	L := Layout{DPI: dpi, Bar: px(spBar), BarColor: StateColor(c.State), FullScreen: c.FullScreen, Ring: px(spRing)}

	cardW := px(spDialogW)
	pad := px(spPad)
	if c.FullScreen {
		cardW = px(spCardW)
		L.Radius = px(spRadiusCard)
		pad = px(spPadFull)
	}
	if lim := sw - 2*px(spScreenEdge); cardW > lim && lim > 0 {
		cardW = lim
	}
	L.Pad = pad
	cw := cardW - 2*pad
	x0 := pad
	y := L.Bar

	tf := FontTitle
	if c.FullScreen {
		// The brand line: shield and "Study Guard".
		y += pad
		L.Shield = rect{x0, y, x0 + px(spBrand), y + px(spBrand)}
		L.Texts = append(L.Texts, TextRun{Font: FontBrand, Color: ColText2, Text: "Study Guard",
			R: rect{x0 + px(spBrand) + px(8), y + (px(spBrand)-line(FontBrand))/2, x0 + cw, y + (px(spBrand)-line(FontBrand))/2 + line(FontBrand)}})
		y += px(spBrand) + px(spBrandGap)
		tf = FontTitleFull
	} else {
		capH := px(spCaption)
		L.Caption = rect{0, y, cardW, y + capH}
		L.Close = rect{cardW - capH, y, cardW, y + capH}
		sz := px(spShield)
		sy := y + (capH-sz)/2
		L.Shield = rect{x0, sy, x0 + sz, sy + sz}
		ty := y + (capH-line(FontCaption))/2
		L.Texts = append(L.Texts, TextRun{Font: FontCaption, Color: ColText2, Text: "Study Guard",
			R: rect{x0 + sz + px(8), ty, L.Close.Left - px(8), ty + line(FontCaption)}})
		y += capH + px(spAfterCap)
	}

	// Title.
	for _, ln := range WrapText(m, tf, c.Title, cw) {
		L.Texts = append(L.Texts, TextRun{Font: tf, Color: ColText, Text: ln, R: rect{x0, y, x0 + cw, y + line(tf)}})
		y += line(tf)
	}

	body := func() {
		if strings.TrimSpace(c.Body) == "" {
			return
		}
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

	// The note: one small text-3 line under the numbers.
	note := func() {
		t := strings.Join(words(c.Note), " ")
		if t == "" {
			return
		}
		y += px(spNoteGap)
		if t = FitText(m, FontSmall, t, cw); t != "" {
			L.Texts = append(L.Texts, TextRun{Font: FontSmall, Color: ColText3, Text: t, R: rect{x0, y, x0 + cw, y + line(FontSmall)}})
		}
		y += line(FontSmall)
	}

	if c.FullScreen {
		body()
		// The numbers in boxes, side by side when they fit, else one under another.
		if n := int32(len(c.Stats)); n > 0 {
			y += px(spAboveBtns)
			bx, by := px(spBoxPadX), px(spBoxPadY)
			colW := cw / n
			side := true
			for _, s := range c.Stats {
				if m.Width(FontStatBox, s.Value) > colW-2*bx || m.Width(FontMeta, s.Label) > colW-2*bx {
					side = false
				}
			}
			cellH := by + line(FontMeta) + px(spStatLabel) + line(FontStatBox) + by
			boxH := cellH
			if !side {
				colW, boxH = cw, n*cellH
			}
			L.StatBox = rect{x0, y, x0 + cw, y + boxH}
			one := max(1, px(1))
			for i, s := range c.Stats {
				cx, cy := x0+int32(i)*colW, y
				if !side {
					cx, cy = x0, y+int32(i)*cellH
				}
				if i > 0 {
					if side {
						L.Dividers = append(L.Dividers, rect{cx, y + one, cx + one, y + boxH - one})
					} else {
						L.Dividers = append(L.Dividers, rect{x0 + one, cy, x0 + cw - one, cy + one})
					}
				}
				w := colW - 2*bx
				L.Texts = append(L.Texts,
					TextRun{Font: FontMeta, Color: ColText3, Text: s.Label, R: rect{cx + bx, cy + by, cx + bx + w, cy + by + line(FontMeta)}},
					TextRun{Font: FontStatBox, Color: ToneColor(s.Tone), Text: s.Value, Tabular: true,
						R: rect{cx + bx, cy + by + line(FontMeta) + px(spStatLabel), cx + bx + w, cy + cellH - by}})
			}
			y += boxH
		}
		note()
	} else {
		// The key numbers, large, side by side when they fit, else one under another.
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
		note()
		body()
	}

	// The sentence to type, then the text box.
	if c.Emph != "" {
		y += px(spGap)
		cx, cy := px(spChipPadX), px(spChipPadY)
		lines := WrapText(m, FontMono, c.Emph, cw-2*cx)
		var widest int32
		for _, ln := range lines {
			widest = max(widest, m.Width(FontMono, ln))
		}
		L.Chip = rect{x0, y, x0 + min(cw, widest+2*cx), y + 2*cy + int32(len(lines))*line(FontMono)}
		y += cy
		for _, ln := range lines {
			L.Texts = append(L.Texts, TextRun{Font: FontMono, Color: ColText, Text: ln, R: rect{x0 + cx, y, L.Chip.Right - cx, y + line(FontMono)}})
			y += line(FontMono)
		}
		y += cy
	}
	if c.Edit {
		y += px(spPara)
		L.Field = rect{x0, y, x0 + cw, y + px(spEditH)}
		eh := line(FontEdit)
		ey := y + (px(spEditH)-eh)/2
		L.Edit = rect{x0 + px(spEditPadX), ey, x0 + cw - px(spEditPadX), ey + eh}
		y += px(spEditH)
	}

	L.Order = ButtonOrder(c)
	L.Buttons = make([]rect, len(c.Buttons))
	// Pills and text buttons in the text: rows of pills wrapped to the card's width, a text button on a line
	// of its own, all left-aligned under the body.
	var footer []int
	ph, pg, ring := px(spChipH), px(spPillGap), px(spRing)
	fx, fy := x0, y+px(spGap)
	inRow, anyFlow := false, false
	for _, i := range L.Order {
		st := c.ButtonStyle(i)
		if !InFlow(st) {
			footer = append(footer, i)
			continue
		}
		anyFlow = true
		tw := m.Width(FontButton, c.Buttons[i])
		if st == StyleLink {
			// A text button on its own line; its text lines up with the body's left edge.
			if inRow {
				fx, fy = x0, fy+ph+pg
			}
			w := min(cw, tw+2*ring)
			L.Buttons[i] = rect{x0 - ring, fy, x0 - ring + w, fy + ph}.inset(-L.Ring)
			fx, fy, inRow = x0, fy+ph+pg, false
			continue
		}
		w := min(cw, tw+2*px(spPillPadX))
		if inRow && fx+w > x0+cw {
			fx, fy = x0, fy+ph+pg
		}
		L.Buttons[i] = rect{fx, fy, fx + w, fy + ph}.inset(-L.Ring)
		fx, inRow = fx+w+pg, true
	}
	if anyFlow {
		y = fy - pg
		if inRow {
			y = fy + ph
		}
	}

	// Buttons: a footer row, widths fitted to their labels.
	if n := len(footer); n > 0 {
		y += px(spAboveBtns)
		gap, bh := px(spBtnGap), px(spBtnH)
		ws := make([]int32, len(c.Buttons))
		var total int32
		for _, i := range footer {
			ws[i] = max(px(spBtnMinW), m.Width(FontButton, c.Buttons[i])+2*px(spBtnPadX))
			total += ws[i]
		}
		total += gap * int32(n-1)
		if total > cw {
			each := (cw - gap*int32(n-1)) / int32(n)
			for _, i := range footer {
				ws[i] = each
			}
		}
		// The left group from the left edge, the rest from the right edge.
		lx := x0
		k := 0
		for ; k < len(footer); k++ {
			i := footer[k]
			if s := c.ButtonStyle(i); s != StyleQuiet && s != StyleDanger {
				break
			}
			L.Buttons[i] = rect{lx, y, lx + ws[i], y + bh}
			lx += ws[i] + gap
		}
		rx := x0 + cw
		for j := len(footer) - 1; j >= k; j-- {
			i := footer[j]
			L.Buttons[i] = rect{rx - ws[i], y, rx, y + bh}
			rx -= ws[i] + gap
		}
		if rx+gap < lx { // the two groups would meet: one even row instead
			bx := x0
			for _, i := range footer {
				L.Buttons[i] = rect{bx, y, bx + ws[i], y + bh}
				bx += ws[i] + gap
			}
		}
		for _, i := range footer {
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
	for i := range L.Dividers {
		L.Dividers[i] = L.Dividers[i].offset(dx, dy)
	}
	L.Shield = L.Shield.offset(dx, dy)
	if !L.StatBox.empty() {
		L.StatBox = L.StatBox.offset(dx, dy)
	}
	if c.Edit {
		L.Field, L.Edit = L.Field.offset(dx, dy), L.Edit.offset(dx, dy)
	}
	if !L.Chip.empty() {
		L.Chip = L.Chip.offset(dx, dy)
	}
	return L
}

// PaintBackground paints everything that isn't text or a control: the screen, the card with its border and
// state bar, the caption's shield, the stat boxes and the text box's frame.
func PaintBackground(cv *Canvas, L Layout, editFocused bool) {
	one := max(1, Scale(1, L.DPI))
	if L.FullScreen {
		cv.Fill(ColBg)
		cv.PaintCard(L.Card, L.Radius, L.Bar, L.BarColor, true)
	} else {
		// The window is the card: Windows 11 rounds its corners and draws the border colour; the 1px
		// border painted here is the border where it doesn't (Windows 10).
		cv.Fill(ColSurface)
		cv.PaintCard(L.Card, 0, L.Bar, L.BarColor, true)
		cv.FillRect(rect{L.Card.Left, L.Card.Top, L.Card.Right, L.Card.Top + L.Bar}, L.BarColor)
	}
	if !L.Shield.empty() {
		cv.PaintShield(L.Shield)
	}
	if !L.StatBox.empty() {
		r := Scale(spRadiusBox, L.DPI)
		cv.Ring(L.StatBox, r, L.StatBox.inset(one), r-one, ColBorder)
		for _, d := range L.Dividers {
			cv.FillRect(d, ColBorder)
		}
	}
	if !L.Chip.empty() {
		cv.RoundRect(L.Chip, Scale(spRadiusChip, L.DPI), ColSurface2, L.Chip.Top, L.Chip.Bottom)
	}
	if !L.Field.empty() {
		cv.PaintField(L.Field, Scale(spRadiusBtn, L.DPI), one, editFocused)
	}
}

// PaintCloseGlyph draws the caption's × (2 lines, 10px across at 96 DPI) centred in a canvas the size of
// the close button, on bg (surface, or surface-2 when hovered).
func PaintCloseGlyph(cv *Canvas, dpi int, bg Color, col Color) {
	cv.Fill(bg)
	s := float64(Scale(10, dpi))
	cx, cy := float64(cv.W)/2, float64(cv.H)/2
	w := math.Max(1, float64(Scale(1, dpi))*1.2)
	cv.Line(cx-s/2, cy-s/2, cx+s/2, cy+s/2, w, col)
	cv.Line(cx+s/2, cy-s/2, cx-s/2, cy+s/2, w, col)
}
