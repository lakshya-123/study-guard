package win

import (
	"strings"
	"testing"
)

// Round 6: the practice day's shield sits on a rounded-square #80868B badge like every other state, white
// on grey, and still differs from off-task (a white dot on #6B7278) and paused (pause bars).
func TestR6PracticeBadge(t *testing.T) {
	p := TilePixels(TilePractice, 16)
	if r, g, b := TileFill(TilePractice); r != 0x80 || g != 0x86 || b != 0x8B {
		t.Fatalf("practice badge %02x%02x%02x, want #80868B", r, g, b)
	}
	// A rounded square: corners see-through, the middle of each edge solid badge colour.
	if _, _, _, a := px(p, 16, 0, 0); a > 100 {
		t.Errorf("corner alpha %d", a)
	}
	for _, xy := range [][2]int{{8, 1}, {1, 8}, {14, 8}, {8, 14}, {3, 12}, {12, 12}} {
		if r, g, b, a := px(p, 16, xy[0], xy[1]); a != 255 || r != 0x80 || g != 0x86 || b != 0x8B {
			t.Errorf("badge pixel %v %02x%02x%02x/%d", xy, r, g, b, a)
		}
	}
	// The white shield: wide at the top, a point at the bottom.
	for _, xy := range [][2]int{{5, 5}, {10, 5}, {8, 8}, {8, 10}} {
		if r, g, b, _ := px(p, 16, xy[0], xy[1]); r != 255 || g != 255 || b != 255 {
			t.Errorf("shield pixel %v %02x%02x%02x, want white", xy, r, g, b)
		}
	}
	if r, _, _, _ := px(p, 16, 5, 11); r == 255 {
		t.Error("the shield has no point: its lower corners are white")
	}
	for _, other := range []string{TileOffTask, TileIdle, TileEssential} {
		if string(TilePixels(other, 16)) == string(p) {
			t.Errorf("practice looks like %s", other)
		}
	}
}

// Round 6: past the limit in remind mode the corner dot is solid #E37400 with a white keyline, never a
// ring with a white centre; the near dot keeps its see-through gap, so the two differ by tone and edge.
func TestR6OverDotSolid(t *testing.T) {
	for _, base := range []string{TileStudy, TileAway, TileOffline} {
		p := TilePixels(base+DotOver, 32)
		// Every pixel well inside the dot is the dot colour: no white centre.
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				fx, fy := (float64(x)+0.5)/32, (float64(y)+0.5)/32
				d := (fx-dotX)*(fx-dotX) + (fy-dotY)*(fy-dotY)
				if d < (dotR*0.8)*(dotR*0.8) {
					if r, g, b, a := px(p, 32, x, y); r != 0xE3 || g != 0x74 || b != 0x00 || a != 255 {
						t.Fatalf("%s+over: dot pixel (%d,%d) %02x%02x%02x/%d, want solid #E37400", base, x, y, r, g, b, a)
					}
				}
			}
		}
		// The keyline: white, solid, just outside the dot (towards the tile's centre).
		kx, ky := (dotX-dotR-dotGap/2)*32, dotY*32
		x, y := int(kx), int(ky)
		if r, g, b, a := px(p, 32, x, y); r < 230 || g < 230 || b < 230 || a < 230 {
			t.Errorf("%s+over: keyline pixel (%d,%d) %02x%02x%02x/%d, want white", base, x, y, r, g, b, a)
		}
		n := TilePixels(base+DotNear, 32)
		if _, _, _, a := px(n, 32, x, y); a > 60 {
			t.Errorf("%s+near: gap pixel alpha %d, want see-through", base, a)
		}
	}
}

// Off-task when nothing can be blocked (the practice day, remind mode) is never red in a tray icon: the
// tiles for off-task, over the limit and the practice day are grey or amber; red is the block tile only.
func TestR6NoRedWhenNothingBlocks(t *testing.T) {
	for _, st := range []string{TileOffTask, TileOver, TileNear, TilePractice, TileEssential, TileStudy + DotOver, TileAway + DotOver} {
		if r, g, b := TileFill(st); r == 0xD9 && g == 0x30 && b == 0x25 {
			t.Errorf("%s is red", st)
		}
		if r, g, b, ok := DotColor(st); ok && r == 0xD9 && g == 0x30 && b == 0x25 {
			t.Errorf("%s has a red dot", st)
		}
	}
	if r, g, b := TileFill(TileBlock); r != 0xD9 || g != 0x30 || b != 0x25 {
		t.Error("the block tile isn't red")
	}
}

// Round 6: a clock time is joined to its AM/PM by a no-break space; the native windows' wrapping keeps
// the two on one line (and keeps the no-break space for DrawText to show as a space).
func TestR6ClockNeverBreaks(t *testing.T) {
	m := fakeMeasure{96}
	body := "Your focus block is running. Off-task sites and programs are blocked until it ends at 9:29\u00a0PM."
	for w := int32(60); w <= 900; w += 7 {
		lines := WrapText(m, FontBody, body, w)
		for i, ln := range lines {
			if ln == "PM." || strings.HasPrefix(ln, "PM") || strings.HasSuffix(ln, "9:29") {
				t.Fatalf("width %d: line %d %q breaks the time from its PM (%q)", w, i, ln, lines)
			}
		}
		if j := strings.Join(lines, " "); w >= 120 && !strings.Contains(j, "9:29\u00a0PM.") {
			t.Fatalf("width %d: the no-break space is gone: %q", w, lines)
		}
	}
	if got := words("until 4\u00a0AM. Then"); len(got) != 3 || got[1] != "4\u00a0AM." {
		t.Fatalf("words = %q", got)
	}
}
