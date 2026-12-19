package win

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// fakeMeasure approximates Segoe UI: an average advance of about half the font size (a little more for
// semibold), scaled by DPI. Real widths come from GDI on Windows; the layout rules must hold for any.
type fakeMeasure struct{ dpi int }

func (f fakeMeasure) Width(r FontRole, s string) int32 {
	spec := Fonts[r]
	adv := float64(spec.Size) * 0.52
	if spec.Weight >= 600 {
		adv = float64(spec.Size) * 0.56
	}
	return int32(float64(utf8.RuneCountInString(s))*adv*float64(f.dpi)/96 + 0.5)
}

var dpis = []int{96, 120, 144, 192}

// The windows as the agent shows them (texts from agent/agent.go and cmd/studyguard).
func sampleWindows() map[string]Content {
	return map[string]Content{
		"block": {FullScreen: true, State: StateBlock, Title: "Off-task time is used up for today",
			Stats:   []Stat{{"Studied today", "4h 59m", ToneStudy}, {"Back at", "4\u00a0AM", ""}},
			Body:    "VLC media player is blocked until 4\u00a0AM. 2 passes left in Study Guard.",
			Note:    "Profit and loss: 40 practice questions with answers and worked solutions, part 2 of the arithmetic set",
			Buttons: []string{"Back to claude.ai", "Open Study Guard"}, Styles: []string{StylePrimary, StyleSecondary}},
		"focus": {FullScreen: true, State: StateFocus, Title: "A focus block is on",
			Stats:   []Stat{{"Left in this block", "28:14", ToneAccent}, {"Studied today", "4h 59m", ToneStudy}},
			Body:    "VLC media player is blocked until the focus block ends at 9:40\u00a0PM. Passes don't work during it.",
			Note:    "Profit and loss: 40 practice questions",
			Buttons: []string{"Back to a-very-long-study-site…", "Open Study Guard"}, Styles: []string{StylePrimary, StyleSecondary}},
		"offline": {State: StateOffline, Title: "Offline study: Quant",
			Stats:   []Stat{{"So far", "35:12", ToneStudy}},
			Body:    "Next check at about 9:27\u00a0PM. If you use the laptop, the timer pauses.",
			Buttons: []string{"Pause", "Stop"}, Styles: []string{StyleSecondary, StyleSecondary}},
		"offline-check": {State: StateCheck, Title: "Still studying Quant?",
			Stats:   []Stat{{"So far", "1:05:12", ToneFrozen}},
			Body:    "The timer waits for your answer. Answer by 9:13\u00a0PM, or it stops.\nIf you stopped, the 1h 05m counted so far stays.",
			Buttons: []string{"Yes, still studying", "No, I stopped"}, Styles: []string{StylePrimary, StyleSecondary}},
		"away": {State: StateAway, Title: "Were you studying while away?",
			Stats:   []Stat{{"Away for", "13 min", ""}},
			Body:    "If you were reading or solving on paper, it can count as study, marked as your own report. Breaks don't use your off-task time.\nAnswer by 9:13\u00a0PM.",
			Buttons: []string{"Yes, I was studying", "No, I was on a break"}, Styles: []string{StylePrimary, StyleSecondary}},
		"away-named": {State: StateAway, Title: "Were you studying while away?",
			Stats:   []Stat{{"Away for", "13 min", ""}},
			Body:    "A yes counts it as Offline study in Reasoning, the subject you studied last. Breaks don't use your off-task time.\nAnswer by 9:13\u00a0PM.",
			Buttons: []string{"Yes, I was studying", "No, I was on a break", "Another subject…"}, Styles: []string{StylePrimary, StyleSecondary, StyleLink}},
		"away-subject": {State: StateAway, Title: "What did you study?",
			Stats:   []Stat{{"Away for", "13 min", ""}},
			Body:    "It counts as Offline study, marked as your own report.\nAnswer by 9:13\u00a0PM.",
			Buttons: []string{"Back", "Quant", "English", "GA", "IT", "Maths", "Newspaper", "Reasoning", "Computer awareness", "General"},
			Styles:  []string{StyleSecondary, StyleChip, StyleChip, StyleChip, StyleChip, StyleChip, StyleChip, StyleChip, StyleChip, StyleChip}},
		"uninstall": {State: StateWarn, Title: "Remove Study Guard?",
			Body: "This stops all tracking and blocking. If this is a weak moment, keep it.\nTo remove it, type this sentence, then press Remove:",
			Emph: "I am removing Study Guard on purpose", Edit: true,
			Buttons: []string{CountdownLabel("Remove", 88), "Keep it"}, Styles: []string{StyleDanger, StylePrimary}},
	}
}

func screenFor(dpi int) rect {
	// A 1920x1080 panel at 100%, a 2560x1440 one at 125/150%, a 3840x2160 one at 200%.
	switch dpi {
	case 96:
		return rect{0, 0, 1920, 1080}
	case 192:
		return rect{0, 0, 3840, 2160}
	}
	return rect{0, 0, 2560, 1440}
}

func inside(in, out rect) bool {
	return in.Left >= out.Left && in.Top >= out.Top && in.Right <= out.Right && in.Bottom <= out.Bottom
}

func overlaps(a, b rect) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

// Every window, at every DPI: text fits its line, nothing leaves the card, nothing overlaps, buttons are
// 40px high (scaled) and wide enough for their labels.
func TestLayoutFitsAtEveryDPI(t *testing.T) {
	for name, c := range sampleWindows() {
		for _, dpi := range dpis {
			m := fakeMeasure{dpi}
			L := Lay(c, m, dpi, screenFor(dpi))
			where := fmt.Sprintf("%s @%d", name, dpi)
			content := L.Card.inset(L.Pad - 1)
			if !c.FullScreen {
				content.Top = L.Caption.Bottom
			}
			if len(L.Texts) < 2 || L.Texts[1].Text == "" {
				t.Fatalf("%s: no title", where)
			}
			for _, tr := range L.Texts {
				if w := m.Width(tr.Font, tr.Text); w > tr.R.Right-tr.R.Left {
					t.Errorf("%s: %q is %d px in a %d px line", where, tr.Text, w, tr.R.Right-tr.R.Left)
				}
				if tr.Font == FontCaption {
					if !inside(tr.R, L.Caption) || overlaps(tr.R, L.Close) || overlaps(tr.R, L.Shield) {
						t.Errorf("%s: caption text %v vs caption %v, close %v, shield %v", where, tr.R, L.Caption, L.Close, L.Shield)
					}
					continue
				}
				if overlaps(tr.R, L.Shield) {
					t.Errorf("%s: %q overlaps the shield", where, tr.Text)
				}
				if !inside(tr.R, content) {
					t.Errorf("%s: %q at %v outside the card's content %v", where, tr.Text, tr.R, content)
				}
				for i, b := range L.Buttons {
					if overlaps(tr.R, b) {
						t.Errorf("%s: %q overlaps button %d", where, tr.Text, i)
					}
				}
			}
			for i, b := range L.Buttons {
				vis := b.inset(L.Ring)
				st := c.ButtonStyle(i)
				wantH, margin, box := Scale(spBtnH, dpi), Scale(8, dpi), content
				if InFlow(st) {
					wantH = Scale(spChipH, dpi) // a pill or text button in the text
				}
				if st == StyleLink {
					// A text button's text lines up with the body, so its hover area starts a ring to the left.
					margin, box = Scale(spRing, dpi), rect{content.Left - Scale(spRing, dpi), content.Top, content.Right, content.Bottom}
				}
				if h := vis.Bottom - vis.Top; h != wantH {
					t.Errorf("%s: button %d is %d px high", where, i, h)
				}
				if !inside(vis, box) {
					t.Errorf("%s: button %d %v outside %v", where, i, vis, content)
				}
				if !inside(b, L.Card) {
					t.Errorf("%s: button %d's focus ring %v leaves the card %v", where, i, b, L.Card)
				}
				if w := m.Width(FontButton, c.Buttons[i]); w > vis.Right-vis.Left-2*margin {
					t.Errorf("%s: label %q (%d px) doesn't fit its %d px button", where, c.Buttons[i], w, vis.Right-vis.Left)
				}
				for j, b2 := range L.Buttons {
					if j != i && overlaps(vis, b2.inset(L.Ring)) {
						t.Errorf("%s: buttons %d and %d overlap", where, i, j)
					}
				}
			}
			if c.Edit {
				if !inside(L.Edit, L.Field) || L.Field.Bottom-L.Field.Top != Scale(spEditH, dpi) {
					t.Errorf("%s: text box %v / field %v", where, L.Edit, L.Field)
				}
				for _, tr := range L.Texts {
					if overlaps(tr.R, L.Field) {
						t.Errorf("%s: %q overlaps the text box", where, tr.Text)
					}
				}
			}
			if !inside(L.Card, rect{0, 0, L.ClientW, L.ClientH}) {
				t.Errorf("%s: card %v outside the client %dx%d", where, L.Card, L.ClientW, L.ClientH)
			}
		}
	}
}

// Sizes scale with DPI: twice the DPI, twice the size (within rounding).
func TestLayoutScalesWithDPI(t *testing.T) {
	for name, c := range sampleWindows() {
		base := Lay(c, fakeMeasure{96}, 96, rect{0, 0, 3840, 2160})
		for _, dpi := range dpis[1:] {
			L := Lay(c, fakeMeasure{dpi}, dpi, rect{0, 0, 3840, 2160})
			f := float64(dpi) / 96
			cw, ch := float64(L.Card.Right-L.Card.Left), float64(L.Card.Bottom-L.Card.Top)
			bw, bh := float64(base.Card.Right-base.Card.Left), float64(base.Card.Bottom-base.Card.Top)
			if d := cw - bw*f; d < -2 || d > 2 {
				t.Errorf("%s @%d: card width %v, want %v", name, dpi, cw, bw*f)
			}
			// Height may differ by a line where wrapping changes; allow 8% plus rounding.
			if d := ch - bh*f; d < -bh*f*0.08-12 || d > bh*f*0.08+12 {
				t.Errorf("%s @%d: card height %v, want about %v", name, dpi, ch, bh*f)
			}
		}
	}
	// The design sizes at 100%: dialogs 520 wide, the full-screen card 560 wide.
	w := sampleWindows()
	if L := Lay(w["offline"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1040}); L.ClientW != 520 || L.Card.Right-L.Card.Left != 520 {
		t.Errorf("dialog width %d", L.ClientW)
	}
	if L := Lay(w["block"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1080}); L.Card.Right-L.Card.Left != 560 || L.ClientW != 1920 || L.ClientH != 1080 {
		t.Errorf("block card %v in %dx%d", L.Card, L.ClientW, L.ClientH)
	}
	if Scale(40, 120) != 50 || Scale(40, 144) != 60 || Scale(40, 192) != 80 || Scale(13, 120) != 16 || Scale(1, 144) != 2 {
		t.Error("Scale rounding")
	}
}

// A small screen at a high scale still gets a card that fits, with nothing cut.
func TestLayoutOnASmallScreen(t *testing.T) {
	for name, c := range sampleWindows() {
		scr := rect{0, 0, 1280, 720} // 1280x720 panel at 150%: 853x480 at 100%
		L := Lay(c, fakeMeasure{144}, 144, scr)
		if L.Card.Right-L.Card.Left > 1280-2*Scale(spScreenEdge, 144) {
			t.Errorf("%s: card %v wider than the screen allows", name, L.Card)
		}
		if c.FullScreen && !inside(L.Card, scr) {
			t.Errorf("%s: card %v off a 1280x720 screen", name, L.Card)
		}
	}
	// 3 buttons whose labels don't fit side by side at their natural widths share the row evenly.
	c := Content{Title: "x", Buttons: []string{"A very long first label", "Another long label here", "Third"}}
	L := Lay(c, fakeMeasure{96}, 96, rect{0, 0, 560, 800})
	for i := 1; i < 3; i++ {
		if L.Buttons[i].Right-L.Buttons[i].Left != L.Buttons[0].Right-L.Buttons[0].Left {
			t.Errorf("uneven squeezed buttons %v", L.Buttons)
		}
	}
	if !inside(L.Buttons[0].inset(L.Ring), L.Card) || !inside(L.Buttons[2].inset(L.Ring), L.Card) {
		t.Errorf("squeezed buttons leave the card: %v in %v", L.Buttons, L.Card)
	}
}

// One clear primary on the right; text and destructive buttons on the left; Tab goes left to right.
func TestButtonOrder(t *testing.T) {
	w := sampleWindows()
	for name, want := range map[string][]int{
		"block":     {1, 0}, // Open Study Guard, Back to study (primary, right)
		"offline":   {0, 1}, // [Pause] [Stop], both secondary, right-aligned
		"away":      {1, 0}, // No, I was on a break; Yes, I was studying (primary)
		"uninstall": {0, 1}, // Remove (danger, left); Keep it (primary, right)
	} {
		c := w[name]
		got := ButtonOrder(c)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: order %v, want %v", name, got, want)
		}
		L := Lay(c, fakeMeasure{96}, 96, rect{0, 0, 1920, 1040})
		for k := 1; k < len(L.Order); k++ {
			if L.Buttons[L.Order[k-1]].Right > L.Buttons[L.Order[k]].Left {
				t.Errorf("%s: buttons not left to right in Tab order", name)
			}
		}
		primaries := 0
		pad := L.Pad
		for i := range c.Buttons {
			if c.ButtonStyle(i) == StylePrimary {
				primaries++
				if L.Order[len(L.Order)-1] != i {
					t.Errorf("%s: primary isn't the last (rightmost)", name)
				}
				if right := L.Card.Right - pad; L.Buttons[i].inset(L.Ring).Right != right {
					t.Errorf("%s: primary ends at %d, want the card's content edge %d", name, L.Buttons[i].Right, right)
				}
			}
		}
		if want := map[string]int{"offline": 0}[name]; want == 0 && name != "offline" && primaries != 1 || name == "offline" && primaries != 0 {
			t.Errorf("%s: %d primary buttons", name, primaries)
		}
	}
	// The uninstall check: Remove sits at the left edge, apart from Keep it.
	L := Lay(w["uninstall"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1040})
	if L.Buttons[0].inset(L.Ring).Left != Scale(spPad, 96) {
		t.Errorf("Remove at %d, want the left edge", L.Buttons[0].Left)
	}
	if ButtonLook(StyleDanger, BtnState{}, ColSurface) == ButtonLook(StylePrimary, BtnState{}, ColSurface) {
		t.Error("Remove and Keep it look the same")
	}
}

func TestWrapText(t *testing.T) {
	m := fakeMeasure{96}
	lines := WrapText(m, FontBody, "one two three four five six seven eight nine ten\nnew paragraph", 120)
	if len(lines) < 3 || lines[len(lines)-1] != "new paragraph" {
		t.Fatalf("lines %q", lines)
	}
	for _, l := range lines {
		if m.Width(FontBody, l) > 120 {
			t.Errorf("%q too wide", l)
		}
	}
	if got := strings.Join(lines, " "); got != "one two three four five six seven eight nine ten new paragraph" {
		t.Errorf("words lost: %q", got)
	}
	// A word wider than the line is broken, not lost.
	long := strings.Repeat("x", 40)
	lines = WrapText(m, FontBody, long, 100)
	if strings.Join(lines, "") != long {
		t.Errorf("long word: %q", lines)
	}
	for _, l := range lines {
		if m.Width(FontBody, l) > 100 {
			t.Errorf("%q too wide", l)
		}
	}
	if WrapText(m, FontBody, "  ", 100) != nil {
		t.Error("blank text made lines")
	}
}

// Red is for blocked only: every other state has its own colour.
func TestStateColours(t *testing.T) {
	want := map[string]Color{StateBlock: Hex(0xF2564B), StateFocus: Hex(0x7C9BFF), StateOffline: Hex(0x2FB36E), StateAway: Hex(0xF5A524), StateWarn: Hex(0xF5A524)}
	for st, c := range want {
		if StateColor(st) != c {
			t.Errorf("%s: %v, want %v", st, StateColor(st), c)
		}
	}
	for _, st := range []string{StateFocus, StateOffline, StateAway, StateWarn, "", "other"} {
		if StateColor(st) == ColOffBar {
			t.Errorf("%q is red", st)
		}
	}
	w := sampleWindows()
	if Lay(w["focus"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1080}).BarColor != ColAccent {
		t.Error("focus block bar isn't the accent")
	}
	if Lay(w["offline"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1040}).BarColor != ColStudyBar {
		t.Error("offline bar isn't green")
	}
	if ToneColor(ToneStudy) != Hex(0x4ADE80) || ToneColor(ToneAccent) != ColAccent || ToneColor("") != ColText {
		t.Error("tones")
	}
}

// Token values are the dark set from the design table.
func TestTokens(t *testing.T) {
	for _, c := range []struct {
		got  Color
		want uint32
	}{{ColBg, 0x0F1215}, {ColSurface, 0x171B1F}, {ColSurface2, 0x1E2327}, {ColBorder, 0x272D33}, {ColText, 0xE8EAED},
		{ColText2, 0xA6AEB6}, {ColText3, 0x78818A}, {ColAccent, 0x7C9BFF}, {ColStudyBar, 0x2FB36E}, {ColOffBar, 0xF2564B}, {ColWarnBar, 0xF5A524}} {
		if c.got != Hex(c.want) {
			t.Errorf("%v, want %06X", c.got, c.want)
		}
	}
	if Fonts[FontStat].Size != 40 || Fonts[FontBody].Size != 15 || Fonts[FontBody].Line != 22 || Fonts[FontTitle].Size != 24 || Fonts[FontTitleFull].Size != 28 || Fonts[FontButton].Size != 14 {
		t.Error("type tokens")
	}
}

func TestButtonLooks(t *testing.T) {
	bg := ColSurface
	p := ButtonLook(StylePrimary, BtnState{}, bg)
	if p.Fill != ColAccent || p.Text != ColOnAccent || !p.HasFill {
		t.Errorf("primary %+v", p)
	}
	s := ButtonLook(StyleSecondary, BtnState{}, bg)
	if s.Fill != ColSurface2 || !s.HasBord || s.Border != ColCtlBorder {
		t.Errorf("secondary %+v", s)
	}
	d := ButtonLook(StyleDanger, BtnState{}, bg)
	if d.Border != ColOffBar || d.HasFill {
		t.Errorf("danger %+v", d)
	}
	hv := ButtonLook(StylePrimary, BtnState{Hover: true}, bg)
	_, _, l0 := toHSL(p.Fill)
	_, _, l1 := toHSL(hv.Fill)
	if d := l1 - l0; d < 0.07 || d > 0.09 {
		t.Errorf("hover lightness +%.3f, want +0.08", d)
	}
	pr := ButtonLook(StylePrimary, BtnState{Pressed: true, Hover: true}, bg)
	if _, _, l2 := toHSL(pr.Fill); l2 >= l0 {
		t.Error("pressed isn't darker")
	}
	if f := ButtonLook(StyleSecondary, BtnState{Focus: true}, bg); !f.Ring || f.RingCol != ColAccent {
		t.Error("no focus ring")
	}
	if f := ButtonLook(StyleSecondary, BtnState{Focus: true, Disabled: true}, bg); f.Ring || f.Text != ColText3 {
		t.Error("a greyed button shows a ring or bright text")
	}
	if Lighten(Hex(0x808080), 0) != Hex(0x808080) || Lighten(ColAccent, 0) != ColAccent {
		t.Error("HSL round trip")
	}
	if CountdownLabel("Remove", 57) != "Remove in 0:57" || CountdownLabel("Remove", 0) != "Remove in 0:01" || CountdownLabel("Remove", 88) != "Remove in 1:28" {
		t.Error("countdown label")
	}
}
