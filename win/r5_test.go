package win

import (
	"strings"
	"testing"
)

// B8: essential time has its own neutral icon (a dark dot on a light grey badge since round 7), the practice day a plain grey
// shield, and the pause bars stay for paused only; over the limit in remind mode is amber ("!!"), never the
// near "!" or red.
func TestR5TrayShapes(t *testing.T) {
	ess, prac, idle := TilePixels(TileEssential, 16), TilePixels(TilePractice, 16), TilePixels(TileIdle, 16)
	if string(ess) == string(idle) || string(prac) == string(idle) || string(ess) == string(prac) {
		t.Fatal("essential, practice day and paused share an icon")
	}
	white := func(p []byte) int {
		n := 0
		for i := 0; i < len(p); i += 4 {
			if p[i] > 200 && p[i+1] > 200 && p[i+2] > 200 && p[i+3] > 200 {
				n++
			}
		}
		return n
	}
	if white(ess) != 0 {
		t.Errorf("essential has %d white pixels: it is a plain dot", white(ess))
	}
	// Round 7: essential time is a badge like the others (light grey, #BDC1C6) with a dark dot (#5F6368),
	// told from off-task's darker grey badge with a white dot by tone.
	if r, g, b, _ := px(ess, 16, 8, 1); [3]uint8{r, g, b} != [3]uint8{0xBD, 0xC1, 0xC6} {
		t.Errorf("essential badge %02x%02x%02x, want BDC1C6", r, g, b)
	}
	if r, g, b, _ := px(ess, 16, 8, 8); [3]uint8{r, g, b} != [3]uint8{0x5F, 0x63, 0x68} {
		t.Errorf("essential dot %02x%02x%02x, want 5F6368", r, g, b)
	}
	if string(ess) == string(TilePixels(TileOffTask, 16)) {
		t.Error("essential looks like off-task")
	}
	// The practice day (round 6): a white shield on a rounded-square badge like the other states.
	if white(prac) < 12 {
		t.Errorf("practice day: %d white pixels, want a white shield", white(prac))
	}
	if string(TilePixels(TileOver, 16)) == string(TilePixels(TileNear, 16)) {
		t.Error("over looks like near")
	}
	if r, g, b := TileFill(TileOver); r != 0xE3 || g != 0x8B || b != 0x00 {
		t.Errorf("over fill %02x%02x%02x, want amber", r, g, b)
	}
	if r, g, b, _ := DotColor(TileStudy + DotOver); r == 0xD9 && g == 0x30 && b == 0x25 {
		t.Error("over corner dot is red")
	}
	if string(TilePixels(TileStudy+DotOver, 32)) == string(TilePixels(TileStudy+DotNear, 32)) {
		t.Error("over and near corner dots look the same")
	}
}

// The native limit block's body never leaves an orphan line: at every DPI it is one line, or one sentence a
// line ("... until 4 AM." / "2 passes left in Study Guard."). No window's paragraph ends on a lone word.
func TestR5NoOrphanLines(t *testing.T) {
	for _, dpi := range dpis {
		m := fakeMeasure{dpi}
		for name, c := range sampleWindows() {
			L := Lay(c, m, dpi, screenFor(dpi))
			var body []string
			for _, r := range L.Texts {
				if r.Font == FontBody {
					body = append(body, r.Text)
				}
			}
			if name == "block" {
				switch len(body) {
				case 1:
				case 2:
					if body[0] != "VLC media player is blocked until 4\u00a0AM." || body[1] != "2 passes left in Study Guard." {
						t.Errorf("%d dpi: block body %q", dpi, body)
					}
				default:
					t.Errorf("%d dpi: block body on %d lines: %q", dpi, len(body), body)
				}
			}
			for _, para := range strings.Split(c.Body, "\n") {
				lines := WrapText(m, FontBody, para, L.Card.Right-L.Card.Left-2*L.Pad)
				if n := len(lines); n > 1 && len(strings.Fields(lines[n-1])) == 1 {
					t.Errorf("%d dpi %s: orphan %q in %q", dpi, name, lines[n-1], lines)
				}
			}
		}
	}
	// The rules themselves, with a measurer of one pixel per character.
	one := fakeMeasure{96}
	w := one.Width(FontBody, strings.Repeat("x", 30))
	if got := WrapText(one, FontBody, "aaaa bbbb cccc dddd eeee ffff gggg", w); len(strings.Fields(got[len(got)-1])) < 2 {
		t.Errorf("orphan left: %q", got)
	}
	if got := WrapText(one, FontBody, "Short one. And a second sentence here.", w); len(got) != 2 || got[0] != "Short one." {
		t.Errorf("sentences: %q", got)
	}
}

// The offline check's frozen time so far is #9AA4AE (as on the web), not amber; the placeholder is #6B7580.
func TestR5FrozenAndHintColours(t *testing.T) {
	if c := ToneColor(ToneFrozen); c != Hex(0x9AA4AE) {
		t.Errorf("frozen %v", c)
	}
	if ColHint != Hex(0x6B7580) {
		t.Errorf("hint %v", ColHint)
	}
}
