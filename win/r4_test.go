package win

import (
	"strings"
	"testing"
)

// Round 4, item 3: the block's page title sits on one 12px text-3 line under the numbers, cut with "…"
// to fit; the body is at most two lines; the buttons are never cut, at 96 to 192 DPI.
func TestR4BlockNoteAndTwoLineBody(t *testing.T) {
	for _, name := range []string{"block", "focus"} {
		c := sampleWindows()[name]
		for _, dpi := range dpis {
			m := fakeMeasure{dpi}
			L := Lay(c, m, dpi, screenFor(dpi))
			var note *TextRun
			body, statBottom := 0, int32(0)
			for i, tr := range L.Texts {
				switch tr.Font {
				case FontSmall:
					note = &L.Texts[i]
				case FontBody:
					body++
				case FontStatBox:
					statBottom = max(statBottom, tr.R.Bottom)
				}
			}
			if note == nil {
				t.Fatalf("%s @%d: no note line", name, dpi)
			}
			if note.Color != ColText3 || Fonts[FontSmall].Size != 12 {
				t.Errorf("%s @%d: note colour %v / size %d, want text-3 12px", name, dpi, note.Color, Fonts[FontSmall].Size)
			}
			if note.R.Top < L.StatBox.Bottom || note.R.Top < statBottom {
				t.Errorf("%s @%d: note at %v is not under the numbers (box ends %d)", name, dpi, note.R, L.StatBox.Bottom)
			}
			if w := m.Width(FontSmall, note.Text); w > note.R.Right-note.R.Left {
				t.Errorf("%s @%d: note %q is %d px in %d", name, dpi, note.Text, w, note.R.Right-note.R.Left)
			}
			if len(c.Note) > 60 && !strings.HasSuffix(note.Text, "…") {
				t.Errorf("%s @%d: long note %q not cut with …", name, dpi, note.Text)
			}
			if body > 2 {
				t.Errorf("%s @%d: body is %d lines, want at most 2", name, dpi, body)
			}
			for i, b := range L.Buttons {
				vis := b.inset(L.Ring)
				if w := m.Width(FontButton, c.Buttons[i]); w > vis.Right-vis.Left-2*Scale(spBtnPadX, dpi)+2 {
					t.Errorf("%s @%d: %q (%d px) cut in a %d px button", name, dpi, c.Buttons[i], w, vis.Right-vis.Left)
				}
			}
		}
	}
	// No note, no line.
	c := sampleWindows()["block"]
	c.Note = "   "
	for _, tr := range Lay(c, fakeMeasure{96}, 96, screenFor(96)).Texts {
		if tr.Font == FontSmall {
			t.Fatalf("an empty note drew %q", tr.Text)
		}
	}
}

func TestR4FitText(t *testing.T) {
	m := fakeMeasure{96}
	if got := FitText(m, FontSmall, "short", 500); got != "short" {
		t.Fatalf("fits: %q", got)
	}
	long := strings.Repeat("word ", 60)
	got := FitText(m, FontSmall, long, 200)
	if !strings.HasSuffix(got, "…") || m.Width(FontSmall, got) > 200 || strings.HasSuffix(strings.TrimSuffix(got, "…"), " ") {
		t.Fatalf("cut: %q (%d px)", got, m.Width(FontSmall, got))
	}
}

// Item 4: the uninstall window's Remove counts down as "Remove in 0:57" and then stays greyed until the
// box holds the sentence; the box has the hint.
func TestR4UninstallRemoveWaitsForTheSentence(t *testing.T) {
	const s = "I am removing Study Guard on purpose"
	for _, c := range []struct {
		waiting bool
		typed   string
		want    bool
	}{
		{true, s, false},   // still counting down
		{false, "", false}, // ready, but the box is empty
		{false, "I am removing", false},
		{false, "remove it", false},
		{false, s, true},
		{false, "  i am removing study guard   on purpose. ", true},
	} {
		if got := FirstButtonOn(c.waiting, s, c.typed); got != c.want {
			t.Errorf("FirstButtonOn(waiting %v, %q) = %v, want %v", c.waiting, c.typed, got, c.want)
		}
	}
	if !FirstButtonOn(false, "", "") || FirstButtonOn(true, "", "") {
		t.Error("a window with no sentence: on once the countdown ends")
	}
	if SentenceMatches("", "") {
		t.Error("an empty sentence matches nothing")
	}
	if CountdownLabel("Remove", 57) != "Remove in 0:57" {
		t.Errorf("countdown %q", CountdownLabel("Remove", 57))
	}
	// The focus ring on the box is 2px of #7C9BFF.
	cv := NewCanvas(60, 40)
	f := rect{0, 0, 60, 40}
	cv.PaintField(f, 0, 1, true)
	if c := cv.At(0, 20); c != Hex(0x7C9BFF) {
		t.Errorf("ring %v", c)
	}
	if c := cv.At(1, 20); c != Hex(0x7C9BFF) {
		t.Errorf("ring is not 2 px: %v", c)
	}
	if c := cv.At(2, 20); c != ColSurface2 {
		t.Errorf("inside the ring %v", c)
	}
}

// Tray icons for the round-4 states: the away question (amber "?"), over the limit in remind mode (red
// "!"), and corner dots on any state.
func TestR4TrayTiles(t *testing.T) {
	if r, g, b := TileFill(TileAsk); r != 0xE3 || g != 0x8B || b != 0x00 {
		t.Errorf("ask fill %02x%02x%02x, want amber", r, g, b)
	}
	if r, g, b := TileFill(TileOver); r != 0xE3 || g != 0x8B || b != 0x00 {
		t.Errorf("over in remind mode is not amber (nothing is blocked)")
	}
	if string(TilePixels(TileAsk, 16)) == string(TilePixels(TileAway, 16)) {
		t.Error("ask looks like away")
	}
	for _, st := range []string{TileStudy + DotNear, TileStudy + DotOver, TileIdle + DotNear, TileAway + DotOver, TileOffline + DotNear} {
		base := strings.Split(st, "+")[0]
		p := TilePixels(st, 16)
		dr, dg, db, ok := DotColor(st)
		if !ok {
			t.Fatalf("%s: no dot", st)
		}
		// The dot's centre (0.80, 0.20) is pixel (12, 3) at 16 px.
		if strings.HasSuffix(st, DotOver) {
			// The over dot has a white centre; its ring is the dot colour.
			if r, g, b, _ := px(p, 16, 12, 3); r != 255 || g != 255 || b != 255 {
				t.Errorf("%s: over dot centre %02x%02x%02x, want white", st, r, g, b)
			}
		} else if r, g, b, a := px(p, 16, 12, 3); r != dr || g != dg || b != db || a != 255 {
			t.Errorf("%s: dot pixel %02x%02x%02x/%d, want %02x%02x%02x", st, r, g, b, a, dr, dg, db)
		}
		// The rest of the tile is the state's own: same fill at the top middle, same mark at the centre.
		bp := TilePixels(base, 16)
		for _, xy := range [][2]int{{8, 1}, {8, 8}, {4, 12}} {
			if r, g, b, a := px(p, 16, xy[0], xy[1]); [4]uint8{r, g, b, a} != func() [4]uint8 { r, g, b, a := px(bp, 16, xy[0], xy[1]); return [4]uint8{r, g, b, a} }() {
				t.Errorf("%s: pixel %v differs from %s", st, xy, base)
			}
		}
		// A see-through gap sets the dot off the tile.
		gap := 0
		for y := 0; y < 8; y++ {
			for x := 8; x < 16; x++ {
				if _, _, _, a := px(p, 16, x, y); a < 128 {
					gap++
				}
			}
		}
		if gap < 4 {
			t.Errorf("%s: no gap around the dot", st)
		}
	}
	if r, g, b, _ := DotColor(TileStudy + DotNear); r != 0xF5 || g != 0xA5 || b != 0x24 {
		t.Errorf("near dot %02x%02x%02x, want #F5A524", r, g, b)
	}
	if _, _, _, ok := DotColor(TileStudy); ok {
		t.Error("a plain state has a dot")
	}
	seen := map[string]bool{}
	for _, st := range TileAll {
		if seen[st] {
			t.Errorf("%s twice", st)
		}
		seen[st] = true
	}
	if len(TileAll) != 3*len(TileNames) {
		t.Errorf("%d icons, want each state plain and with each dot", len(TileAll))
	}
}
