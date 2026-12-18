package win

import (
	"fmt"
	"testing"
)

// Dialogs have their own 40px caption: the 16px shield, "Study Guard" in 13px text-2, and a square ×
// at the right; the full-screen block has none.
func TestR3Caption(t *testing.T) {
	for name, c := range sampleWindows() {
		for _, dpi := range dpis {
			L := Lay(c, fakeMeasure{dpi}, dpi, screenFor(dpi))
			where := fmt.Sprintf("%s @%d", name, dpi)
			if c.FullScreen {
				if !L.Caption.empty() || !L.Close.empty() {
					t.Errorf("%s: a caption on the full-screen block", where)
				}
				continue
			}
			if h := L.Caption.Bottom - L.Caption.Top; h != Scale(spCaption, dpi) || L.Caption.Top != L.Bar {
				t.Errorf("%s: caption %v (bar %d)", where, L.Caption, L.Bar)
			}
			if L.Close.Right != L.ClientW || L.Close.Bottom-L.Close.Top != Scale(spCaption, dpi) || L.Close.Right-L.Close.Left != Scale(spCaption, dpi) || !inside(L.Close, L.Caption) {
				t.Errorf("%s: × %v", where, L.Close)
			}
			if L.Shield.Right-L.Shield.Left != Scale(spShield, dpi) || !inside(L.Shield, L.Caption) || L.Shield.Left != L.Pad {
				t.Errorf("%s: shield %v", where, L.Shield)
			}
			cap := L.Texts[0]
			if cap.Font != FontCaption || cap.Text != "Study Guard" || cap.Color != ColText2 || Fonts[FontCaption].Size != 13 {
				t.Errorf("%s: caption text %+v", where, cap)
			}
			for i, b := range L.Buttons {
				if overlaps(b, L.Caption) {
					t.Errorf("%s: button %d in the caption", where, i)
				}
			}
		}
	}
}

// The full-screen block is the extension's block page: 560px card, 32px padding, brand line, 28px title,
// the numbers boxed side by side with a divider, the buttons on the right.
func TestR3BlockMatchesExtension(t *testing.T) {
	for _, name := range []string{"block", "focus"} {
		c := sampleWindows()[name]
		for _, dpi := range dpis {
			L := Lay(c, fakeMeasure{dpi}, dpi, screenFor(dpi))
			where := fmt.Sprintf("%s @%d", name, dpi)
			if L.Card.Right-L.Card.Left != Scale(spCardW, dpi) || L.Pad != Scale(32, dpi) {
				t.Errorf("%s: card %v pad %d", where, L.Card, L.Pad)
			}
			if L.Texts[0].Font != FontBrand || L.Texts[0].Text != "Study Guard" || L.Shield.Right-L.Shield.Left != Scale(20, dpi) {
				t.Errorf("%s: brand line %+v shield %v", where, L.Texts[0], L.Shield)
			}
			if L.Texts[1].Font != FontTitleFull || Fonts[FontTitleFull].Size != 28 || Fonts[FontTitleFull].Weight != 600 {
				t.Errorf("%s: title %+v", where, L.Texts[1])
			}
			if L.StatBox.empty() || !inside(L.StatBox, L.Card.inset(L.Pad)) || len(L.Dividers) != 1 {
				t.Fatalf("%s: stat box %v dividers %v", where, L.StatBox, L.Dividers)
			}
			d := L.Dividers[0]
			if d.Right-d.Left != max(1, Scale(1, dpi)) || d.Top <= L.StatBox.Top || d.Bottom >= L.StatBox.Bottom {
				t.Errorf("%s: divider %v in %v", where, d, L.StatBox)
			}
			n := 0
			for _, tr := range L.Texts {
				if tr.Font == FontStatBox || (tr.Font == FontMeta && inside(tr.R, L.StatBox)) {
					n++
					if !inside(tr.R, L.StatBox.inset(Scale(spBoxPadY, dpi)-1)) || overlaps(tr.R, d) {
						t.Errorf("%s: %q at %v not inside its box", where, tr.Text, tr.R)
					}
				}
			}
			if n != 4 {
				t.Errorf("%s: %d stat texts in the box", where, n)
			}
			// The body comes before the numbers (as the extension's "ends" line), the buttons after them.
			var bodyBottom int32
			for _, tr := range L.Texts {
				if tr.Font == FontBody {
					bodyBottom = max(bodyBottom, tr.R.Bottom)
				}
			}
			if bodyBottom > L.StatBox.Top {
				t.Errorf("%s: body below the numbers", where)
			}
			right := L.Card.Right - L.Pad
			for i, b := range L.Buttons {
				if b.Top < L.StatBox.Bottom {
					t.Errorf("%s: button %d above the numbers", where, i)
				}
			}
			if L.Buttons[0].inset(L.Ring).Right != right || L.Buttons[1].inset(L.Ring).Right >= L.Buttons[0].inset(L.Ring).Left {
				t.Errorf("%s: footer not right-aligned with the primary last: %v", where, L.Buttons)
			}
		}
	}
	// Numbers too wide for half the box go one under another, with a horizontal divider.
	c := Content{FullScreen: true, Title: "x", Stats: []Stat{{"A really very long label for a number shown here", "12h 59m", ""}, {"Another rather long label", "12:59:59", ""}}}
	L := Lay(c, fakeMeasure{96}, 96, rect{0, 0, 700, 900})
	if len(L.Dividers) != 1 || L.Dividers[0].Bottom-L.Dividers[0].Top != 1 {
		t.Errorf("stacked boxes: dividers %v", L.Dividers)
	}
}

// Semibold is asked for by the Semibold family's name at normal weight (GDI lists the variable font's
// named instances as families), never as weight 600 of the plain family.
func TestR3FaceChoices(t *testing.T) {
	want := map[FontRole]string{
		FontTitle:     "Segoe UI Variable Display Semib",
		FontTitleFull: "Segoe UI Variable Display Semib",
		FontButton:    "Segoe UI Variable Text Semibold",
		FontBrand:     "Segoe UI Variable Text Semibold",
		FontStatBox:   "Segoe UI Variable Display Semib",
		FontBody:      "Segoe UI Variable Text",
		FontCaption:   "Segoe UI Variable Text",
	}
	for role, face := range want {
		ch := FaceChoices(role)
		if ch[0].Face != face || ch[0].Weight != 400 || len(ch[0].Face) > 31 {
			t.Errorf("role %d: first choice %+v, want %q at 400", role, ch[0], face)
		}
		last := ch[len(ch)-1]
		if last.Face != FaceFallback {
			t.Errorf("role %d: no Segoe UI fallback: %+v", role, ch)
		}
		if Fonts[role].Weight >= 600 && (ch[1].Face != "Segoe UI Semibold" || last.Weight != 600) {
			t.Errorf("role %d: semibold fallbacks %+v", role, ch)
		}
	}
	if Fonts[FontButton].Size != 14 || Fonts[FontButton].Display {
		t.Error("buttons are Segoe UI Variable Text 14")
	}
}

// The painted window: a 1px #272D33 border on a dialog, the state bar on top, the green shield, the boxed
// numbers' border on the block.
func TestR3PaintedFrame(t *testing.T) {
	w := sampleWindows()
	L := Lay(w["offline-check"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1040})
	cv := NewCanvas(int(L.ClientW), int(L.ClientH))
	PaintBackground(cv, L, false)
	if cv.At(0, 0) != ColWarnBar || cv.At(int(L.ClientW)/2, 2) != ColWarnBar {
		t.Errorf("offline check bar %v, want amber", cv.At(0, 0))
	}
	if cv.At(0, int(L.ClientH)/2) != ColBorder || cv.At(int(L.ClientW)-1, int(L.ClientH)/2) != ColBorder || cv.At(int(L.ClientW)/2, int(L.ClientH)-1) != ColBorder {
		t.Error("no 1px border")
	}
	if cv.At(int(L.ClientW)/2, int(L.ClientH)/2) != ColSurface {
		t.Error("surface")
	}
	mid := cv.At(int(L.Shield.Left+L.Shield.Right)/2-3, int(L.Shield.Top+L.Shield.Bottom)/2-4)
	if mid != ColStudyBar && mid != Hex(0xFFFFFF) {
		t.Errorf("shield centre %v", mid)
	}
	if cv.At(int(L.Shield.Left), int(L.Shield.Bottom)-1) != ColSurface {
		t.Error("the shield's bottom corner should be see-through (a shield, not a square)")
	}
	B := Lay(w["block"], fakeMeasure{96}, 96, rect{0, 0, 1920, 1080})
	bc := NewCanvas(int(B.ClientW), int(B.ClientH))
	PaintBackground(bc, B, false)
	if bc.At(int(B.StatBox.Left+B.StatBox.Right)/2, int(B.StatBox.Top)) != ColBorder || bc.At(int(B.Dividers[0].Left), int(B.Dividers[0].Top+B.Dividers[0].Bottom)/2) != ColBorder {
		t.Error("stat box border or divider missing")
	}
	if bc.At(int(B.StatBox.Left)+30, int(B.StatBox.Top)+30) != ColSurface {
		t.Error("stat box inside should be the card surface")
	}
	// The ×: light lines on the caption colour, crossing in the middle.
	x := NewCanvas(40, 40)
	PaintCloseGlyph(x, 96, ColSurface, ColText2)
	if x.At(20, 20) == ColSurface || x.At(2, 2) != ColSurface || x.At(20, 3) != ColSurface {
		t.Error("× glyph")
	}
}

// The uninstall sentence stands in a surface-2 chip, in a monospaced face, above the text box.
func TestR3SentenceChip(t *testing.T) {
	c := sampleWindows()["uninstall"]
	for _, dpi := range dpis {
		L := Lay(c, fakeMeasure{dpi}, dpi, screenFor(dpi))
		if L.Chip.empty() || !inside(L.Chip, L.Card.inset(L.Pad)) || L.Chip.Bottom > L.Field.Top {
			t.Fatalf("@%d: chip %v field %v", dpi, L.Chip, L.Field)
		}
		n := 0
		for _, tr := range L.Texts {
			if tr.Font == FontMono {
				n++
				if !inside(tr.R, L.Chip) {
					t.Errorf("@%d: %q outside its chip", dpi, tr.Text)
				}
			}
		}
		if n == 0 {
			t.Errorf("@%d: the sentence isn't in the mono face", dpi)
		}
	}
	if FaceChoices(FontMono)[0].Face != "Cascadia Mono" {
		t.Error("mono face")
	}
	L := Lay(c, fakeMeasure{96}, 96, rect{0, 0, 1920, 1040})
	cv := NewCanvas(int(L.ClientW), int(L.ClientH))
	PaintBackground(cv, L, true)
	if cv.At(int(L.Chip.Left)+8, int(L.Chip.Top+L.Chip.Bottom)/2) != ColSurface2 {
		t.Error("chip fill")
	}
	if cv.At(int(L.Field.Left)+20, int(L.Field.Top)) != ColAccent || cv.At(int(L.Field.Left)+20, int(L.Field.Top)+1) != ColAccent {
		t.Error("the focused text box has a 2px accent ring")
	}
}
