package win

// This file has no build tag so the tokens and colour rules are tested on any OS.
//
// The dark token set from the design system (ui-round1-visual.md, "Design direction"). Study Guard's own
// windows always use the dark set, whatever the Windows theme. Values are copied exactly from the token
// table so the native windows match the web pages and the extension.

// Color is an sRGB colour.
type Color struct{ R, G, B uint8 }

// Hex makes a Color from 0xRRGGBB.
func Hex(v uint32) Color { return Color{uint8(v >> 16), uint8(v >> 8), uint8(v)} }

// Dark colour tokens.
var (
	ColBg        = Hex(0x0F1215) // bg
	ColSurface   = Hex(0x171B1F) // surface (cards)
	ColSurface2  = Hex(0x1E2327) // surface-2 (track, input, secondary button)
	ColBorder    = Hex(0x272D33) // border (cards)
	ColCtlBorder = Hex(0x2F363D) // 1px border of secondary buttons and the text box (native section)
	ColText      = Hex(0xE8EAED) // text
	ColText2     = Hex(0xA6AEB6) // text-2
	ColText3     = Hex(0x78818A) // text-3
	ColAccent    = Hex(0x7C9BFF) // accent: focus blocks, primary buttons, focus ring
	ColOnAccent  = Hex(0x0F1215) // text on a primary button
	ColStudyBar  = Hex(0x2FB36E) // study bar: offline study
	ColStudyText = Hex(0x4ADE80) // study text
	ColOffBar    = Hex(0xF2564B) // off-task bar: blocked (red only when blocked or over)
	ColOffText   = Hex(0xFF8A80) // off-task text
	ColWarnBar   = Hex(0xF5A524) // warn bar: away, near the limit, a pass running, uninstall
	ColWarnText  = Hex(0xFBBF5A) // warn text
	ColFrozen    = Hex(0x9AA4AE) // a number that stands still (the offline check's time so far), as the web
	ColHint      = Hex(0x6B7580) // a text box's placeholder ("Type the sentence above")
)

// Window states: what a window is about. The 4px bar at the top of the card says it by colour.
const (
	StateBlock   = "block"         // off-task things are blocked: red
	StateFocus   = "focus"         // a focus block: indigo accent
	StateOffline = "offline"       // offline study: green
	StateAway    = "away"          // "were you studying while away?": amber
	StateWarn    = "warn"          // near the limit, a pass, the uninstall check: amber
	StateCheck   = "offline-check" // the offline check waits for an answer (with a deadline): amber
)

// StateColor is the bar colour of a window state. Red is used for blocked and nothing else; an unknown
// state gets a calm grey, never red.
func StateColor(state string) Color {
	switch state {
	case StateBlock:
		return ColOffBar
	case StateFocus:
		return ColAccent
	case StateOffline:
		return ColStudyBar
	case StateAway, StateWarn, StateCheck:
		return ColWarnBar
	}
	return ColCtlBorder
}

// Tones of a number in a window (Stat.Tone).
const (
	ToneText   = ""
	ToneStudy  = "study"
	ToneAccent = "accent"
	ToneWarn   = "warn"
	ToneBlock  = "block"
	ToneMuted  = "muted"
	ToneFrozen = "frozen" // a number that stands still while a question waits: #9AA4AE, never amber
)

// ToneColor is the text colour of a number by its tone.
func ToneColor(tone string) Color {
	switch tone {
	case ToneStudy:
		return ColStudyText
	case ToneAccent:
		return ColAccent
	case ToneWarn:
		return ColWarnText
	case ToneBlock:
		return ColOffText
	case ToneMuted:
		return ColText2
	case ToneFrozen:
		return ColFrozen
	}
	return ColText
}

// Button styles (Window.Styles). A window has at most one primary button.
const (
	StylePrimary   = "primary"   // accent fill: the one thing to do
	StyleSecondary = "secondary" // surface-2 fill, 1px border
	StyleQuiet     = "quiet"     // accent text, no fill (a text button)
	StyleDanger    = "danger"    // off-task outline: a destructive choice
	// Buttons that sit in the window's text, not on the footer row: StyleChip is a pill to pick one of a few
	// answers (a subject), wrapped in rows; StyleLink is a text button on its own line ("Another subject…").
	StyleChip = "chip"
	StyleLink = "link"
)

// InFlow: a button of this style sits with the text above the footer row.
func InFlow(style string) bool { return style == StyleChip || style == StyleLink }

// Font roles, each a size/weight/line height from the type tokens (in 96-DPI pixels).
type FontRole int

const (
	FontTitle     FontRole = iota // window title: Segoe UI Variable Display Semibold 24
	FontTitleFull                 // full-screen title: Display Semibold 28 (the extension block page's h1)
	FontStat                      // a key number: Display Semibold 40 (stat token), tabular digits
	FontMeta                      // a number's label: 13 (meta token)
	FontBody                      // body: 15 (body token)
	FontEmph                      // the sentence to type: 15 semibold
	FontButton                    // button: Segoe UI Variable Text Semibold 14 (label token)
	FontEdit                      // the text box: 15
	FontCaption                   // the caption's "Study Guard": 13, text-2
	FontBrand                     // the full-screen card's "Study Guard": Text Semibold 14, text-2
	FontStatBox                   // a number in a boxed stat (the block): Display Semibold 28, tabular digits
	FontMono                      // the sentence to type, in its chip: Cascadia Mono 14
	FontSmall                     // a small text-3 line (the page a block's button goes back to): 12
	fontRoles
)

// FontSpec is one font role.
type FontSpec struct {
	Size, Weight, Line int32 // pixels at 96 DPI; Line is the line height
	Display            bool  // Segoe UI Variable Display (titles, numbers) instead of ...Text
	Tabular            bool  // digits drawn in equal-width cells so a running clock doesn't jiggle
	Mono               bool  // a monospaced face (Cascadia Mono, else Consolas)
}

// Fonts are the font roles' specs.
var Fonts = [fontRoles]FontSpec{
	FontTitle:     {Size: 24, Weight: 600, Line: 30, Display: true},
	FontTitleFull: {Size: 28, Weight: 600, Line: 34, Display: true},
	FontStat:      {Size: 40, Weight: 600, Line: 44, Display: true, Tabular: true},
	FontMeta:      {Size: 13, Weight: 400, Line: 18},
	FontBody:      {Size: 15, Weight: 400, Line: 22},
	FontEmph:      {Size: 15, Weight: 600, Line: 22},
	FontButton:    {Size: 14, Weight: 600, Line: 20},
	FontEdit:      {Size: 15, Weight: 400, Line: 22},
	FontCaption:   {Size: 13, Weight: 400, Line: 18},
	FontBrand:     {Size: 14, Weight: 600, Line: 20},
	FontStatBox:   {Size: 28, Weight: 600, Line: 34, Display: true, Tabular: true},
	FontMono:      {Size: 14, Weight: 400, Line: 20, Mono: true},
	FontSmall:     {Size: 12, Weight: 400, Line: 16},
}

// FaceChoice is a face name and the weight to ask GDI for.
type FaceChoice struct {
	Face   string
	Weight int32
}

// FaceChoices are the faces to try for a font role, best first. GDI lists each named instance of the
// variable Segoe UI Variable as its own family (family names cut at 31 characters), and asking the plain
// family for weight 600 gives Regular or a smeared synthetic bold (round 2: the title rendered Regular, the
// buttons looked letter-spaced). So semibold asks for the Semibold family at normal weight; then Segoe UI
// Semibold (Windows 7+); then Segoe UI at 600. The Windows side takes the first face GDI really gives.
func FaceChoices(role FontRole) []FaceChoice {
	spec := Fonts[role]
	if spec.Mono {
		return []FaceChoice{{"Cascadia Mono", 400}, {"Consolas", 400}, {FaceFallback, 400}}
	}
	face := FaceText
	if spec.Display {
		face = FaceDisplay
	}
	if spec.Weight < 600 {
		return []FaceChoice{{face, 400}, {FaceFallback, 400}}
	}
	semi := face + " Semibold"
	if len(semi) > 31 {
		semi = semi[:31] // "Segoe UI Variable Display Semib"
	}
	return []FaceChoice{{semi, 400}, {FaceFallback + " Semibold", 400}, {FaceFallback, spec.Weight}}
}

// Face names, best first. CreateFont falls back silently to another face, so the Windows side checks the
// face it got and uses the fallback when Segoe UI Variable isn't there (Windows 10).
const (
	FaceDisplay  = "Segoe UI Variable Display"
	FaceText     = "Segoe UI Variable Text"
	FaceFallback = "Segoe UI"
)

// Spacing and sizes, in 96-DPI pixels.
const (
	spBar        = 4   // the state bar at the top of the card
	spPad        = 24  // card padding
	spGap        = 16  // between blocks
	spPara       = 12  // between paragraphs of the body
	spAboveBtns  = 24  // above the buttons
	spBtnH       = 40  // button height
	spBtnPadX    = 20  // text to button edge
	spBtnMinW    = 96  // narrowest button
	spBtnGap     = 12  // between buttons
	spRing       = 4   // room around a button for its focus ring (2px gap + 2px ring)
	spRadiusBtn  = 8   // button corners
	spRadiusCard = 12  // card corners
	spEditH      = 40  // the text box
	spEditPadX   = 12  // text box padding
	spStatLabel  = 4   // between a number's label and the number
	spDialogW    = 520 // a dialog's client width
	spCardW      = 560 // the full-screen card's width
	spScreenEdge = 24  // least room between a card and the screen edge
	spCaption    = 40  // a dialog's own caption (shield, "Study Guard", ×)
	spShield     = 16  // the caption's shield
	spAfterCap   = 4   // between the caption and the title
	spPadFull    = 32  // the full-screen card's padding (as the extension's block page)
	spBrand      = 20  // the full-screen card's shield; the brand line's height
	spBrandGap   = 20  // under the brand line
	spBoxPadX    = 20  // a boxed stat's padding
	spBoxPadY    = 16
	spRadiusBox  = 12 // the stat boxes' corners
	spChipPadX   = 10 // the sentence chip's padding
	spChipPadY   = 6
	spRadiusChip = 6
	spNoteGap    = 8  // above the note line under the numbers
	spChipH      = 36 // a pill in the text (StyleChip, StyleLink)
	spPillPadX   = 16 // text to pill edge
	spPillGap    = 8  // between pills, across and down
)

// Lighten moves a colour's HSL lightness by d (0.08 = 8 percentage points; negative darkens). Hover is
// +8%, pressed is -6%.
func Lighten(c Color, d float64) Color {
	h, s, l := toHSL(c)
	l += d
	if l > 1 {
		l = 1
	}
	if l < 0 {
		l = 0
	}
	return fromHSL(h, s, l)
}

func toHSL(c Color) (h, s, l float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := max(r, g, b), min(r, g, b)
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func fromHSL(h, s, l float64) Color {
	if s == 0 {
		v := uint8(l*255 + 0.5)
		return Color{v, v, v}
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	f := func(t float64) uint8 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		var v float64
		switch {
		case t < 1.0/6:
			v = p + (q-p)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = p + (q-p)*(2.0/3-t)*6
		default:
			v = p
		}
		return uint8(v*255 + 0.5)
	}
	return Color{f(h + 1.0/3), f(h), f(h - 1.0/3)}
}

// Button states for drawing.
type BtnState struct {
	Hover, Pressed, Focus, Disabled bool
}

// BtnLook is how a button is painted.
type BtnLook struct {
	Fill     Color
	HasFill  bool
	Border   Color
	HasBord  bool
	Text     Color
	Ring     bool // the 2px focus ring (accent), outside the button
	RingGap  Color
	RingCol  Color
	Disabled bool
}

// ButtonLook is the paint of a button by style and state, on a background colour bg.
func ButtonLook(style string, st BtnState, bg Color) BtnLook {
	var k BtnLook
	switch style {
	case StylePrimary:
		k = BtnLook{Fill: ColAccent, HasFill: true, Text: ColOnAccent}
	case StyleQuiet, StyleLink:
		k = BtnLook{Fill: bg, Text: ColAccent}
	case StyleDanger:
		k = BtnLook{Fill: bg, Border: ColOffBar, HasBord: true, Text: ColOffText}
	default:
		k = BtnLook{Fill: ColSurface2, HasFill: true, Border: ColCtlBorder, HasBord: true, Text: ColText}
	}
	switch {
	case st.Disabled:
		// A greyed button says why in its label ("Remove in 0:57"); it keeps its shape so it reads as the
		// same button that will wake up.
		k.Text = ColText3
		if style == StylePrimary {
			k.Fill = ColSurface2
		}
		if k.HasBord {
			k.Border = ColCtlBorder
		}
		k.Disabled = true
	case st.Pressed:
		k.Fill = Lighten(k.Fill, -0.06)
		k.HasFill = true
	case st.Hover:
		k.Fill = Lighten(k.Fill, 0.08)
		k.HasFill = true
	}
	if st.Focus && !st.Disabled {
		k.Ring, k.RingCol, k.RingGap = true, ColAccent, bg
	}
	return k
}
