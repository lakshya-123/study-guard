package win

import "testing"

func TestRoundRectCorners(t *testing.T) {
	cv := NewCanvas(40, 40)
	cv.Fill(ColBg)
	r := rect{4, 4, 36, 36}
	cv.RoundRect(r, 8, ColAccent, r.Top, r.Bottom)
	if cv.At(20, 20) != ColAccent || cv.At(4, 20) != ColAccent || cv.At(20, 4) != ColAccent {
		t.Error("inside not filled")
	}
	if cv.At(4, 4) != ColBg || cv.At(35, 35) != ColBg || cv.At(0, 0) != ColBg {
		t.Error("corner pixel filled: the corner isn't rounded")
	}
	// Along the curve some pixels are blended: neither the fill nor the background (anti-aliased).
	blended := 0
	for x := 4; x < 12; x++ {
		for y := 4; y < 12; y++ {
			if c := cv.At(x, y); c != ColBg && c != ColAccent {
				blended++
			}
		}
	}
	if blended < 4 {
		t.Errorf("%d blended pixels at a corner: no anti-aliasing", blended)
	}
	// Clip rows: only the top 4 rows painted.
	cv.Fill(ColBg)
	cv.RoundRect(r, 8, ColOffBar, r.Top, r.Top+4)
	if cv.At(20, 5) != ColOffBar || cv.At(20, 8) != ColBg {
		t.Error("row clip")
	}
}

func TestRingIsHollow(t *testing.T) {
	cv := NewCanvas(40, 40)
	cv.Fill(ColSurface)
	o := rect{0, 0, 40, 40}
	cv.Ring(o, 12, o.inset(2), 10, ColAccent)
	if cv.At(20, 0) != ColAccent || cv.At(20, 1) != ColAccent || cv.At(20, 2) != ColSurface || cv.At(20, 20) != ColSurface {
		t.Errorf("ring: %v %v %v", cv.At(20, 0), cv.At(20, 2), cv.At(20, 20))
	}
}

// Bug #10: the block screen was captured with nothing but the bar. Every paint now draws the whole
// window from one layout into a back buffer: background, card, bar, and every line of text.
func TestPaintIsWhole(t *testing.T) {
	for name, c := range sampleWindows() {
		for _, dpi := range []int{96, 144} {
			scr := screenFor(dpi)
			L := Lay(c, fakeMeasure{dpi}, dpi, scr)
			cv := NewCanvas(int(L.ClientW), int(L.ClientH))
			PaintBackground(cv, L, false)
			mid := (L.Card.Left + L.Card.Right) / 2
			if got := cv.At(int(mid), int(L.Card.Top+1)); got != StateColor(c.State) {
				t.Errorf("%s @%d: bar pixel %v, want %v", name, dpi, got, StateColor(c.State))
			}
			if got := cv.At(int(mid), int(L.Card.Top+L.Bar+2)); got != ColSurface {
				t.Errorf("%s @%d: card %v, want surface", name, dpi, got)
			}
			if c.FullScreen {
				if cv.At(0, 0) != ColBg || cv.At(int(L.ClientW-1), int(L.ClientH-1)) != ColBg {
					t.Errorf("%s: screen not bg", name)
				}
				// The card's corners are rounded: its very corner pixel is the screen behind.
				if cv.At(int(L.Card.Left), int(L.Card.Bottom-1)) != ColBg {
					t.Errorf("%s: square card corner", name)
				}
				if cv.At(int(L.Card.Left), int(mid%2)+int(L.Card.Top+L.Card.Bottom)/2) != ColBorder {
					t.Errorf("%s: no 1px card border", name)
				}
			}
			if c.Edit {
				f := L.Field
				if cv.At(int(f.Left+f.Right)/2, int(f.Top+f.Bottom)/2) != ColSurface2 || cv.At(int(f.Left+f.Right)/2, int(f.Top)) != ColCtlBorder {
					t.Errorf("%s: text box frame", name)
				}
				cv2 := NewCanvas(int(L.ClientW), int(L.ClientH))
				PaintBackground(cv2, L, true)
				if cv2.At(int(f.Left+f.Right)/2, int(f.Top+1)) != ColAccent {
					t.Errorf("%s: focused text box has no accent border", name)
				}
			}
			// Every text of the content is in the layout the paint draws.
			var all string
			for _, tr := range L.Texts {
				all += tr.Text + " "
			}
			for _, want := range append([]string{c.Title}, statTexts(c)...) {
				if want != "" && !containsWords(all, want) {
					t.Errorf("%s @%d: %q missing from the paint", name, dpi, want)
				}
			}
			if !containsWords(all, c.Body) {
				t.Errorf("%s @%d: body missing from the paint", name, dpi)
			}
		}
	}
}

func statTexts(c Content) []string {
	var out []string
	for _, s := range c.Stats {
		out = append(out, s.Label, s.Value)
	}
	return out
}

// containsWords: every word of want appears in have, in order.
func containsWords(have, want string) bool {
	hw := splitWords(have)
	i := 0
	for _, w := range splitWords(want) {
		for i < len(hw) && hw[i] != w {
			i++
		}
		if i == len(hw) {
			return false
		}
		i++
	}
	return true
}

func splitWords(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ' ' || r == '\n' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func TestPaintButton(t *testing.T) {
	for _, dpi := range []int{96, 192} {
		ring := Scale(spRing, dpi)
		w, h := int(Scale(120, dpi)+2*ring), int(Scale(spBtnH, dpi)+2*ring)
		cv := NewCanvas(w, h)
		look := ButtonLook(StylePrimary, BtnState{Focus: true}, ColSurface)
		cv.PaintButton(look, ColSurface, ring, Scale(spRadiusBtn, dpi), Scale(1, dpi))
		if cv.At(w/2, h/2) != ColAccent {
			t.Errorf("@%d: primary fill %v", dpi, cv.At(w/2, h/2))
		}
		if cv.At(w/2, 0) != ColAccent || cv.At(w/2, int(ring)-1) != ColSurface {
			t.Errorf("@%d: focus ring with a gap: %v %v", dpi, cv.At(w/2, 0), cv.At(w/2, int(ring)-1))
		}
		cv.PaintButton(ButtonLook(StyleSecondary, BtnState{}, ColSurface), ColSurface, ring, Scale(spRadiusBtn, dpi), Scale(1, dpi))
		if cv.At(w/2, int(ring)) != ColCtlBorder || cv.At(w/2, h/2) != ColSurface2 || cv.At(w/2, 0) != ColSurface {
			t.Errorf("@%d: secondary button", dpi)
		}
	}
}

func TestFillIsFast(t *testing.T) {
	cv := NewCanvas(3840, 2160)
	cv.Fill(ColBg)
	if cv.At(3839, 2159) != ColBg || cv.At(0, 0) != ColBg {
		t.Error("fill")
	}
	cv.FillRect(rect{-5, -5, 10, 10}, ColAccent)
	if cv.At(0, 0) != ColAccent || cv.At(10, 10) != ColBg {
		t.Error("fill rect clip")
	}
}
