package win

import "testing"

// B8: essential time has its own neutral icon (a plain grey round dot), the practice day a plain grey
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
	if white(ess) != 0 || white(prac) != 0 {
		t.Errorf("essential (%d) or practice day (%d) has a white mark: they are plain", white(ess), white(prac))
	}
	// The dot is round: the tile corners and the middle of each edge's ends are see-through.
	for _, xy := range [][2]int{{1, 1}, {14, 1}, {1, 14}, {14, 14}} {
		if _, _, _, a := px(ess, 16, xy[0], xy[1]); a > 60 {
			t.Errorf("essential dot pixel %v alpha %d: not round", xy, a)
		}
	}
	// The shield: wide at the top, a point at the bottom.
	if _, _, _, a := px(prac, 16, 3, 3); a < 200 {
		t.Errorf("shield top-left %d: want solid", a)
	}
	if _, _, _, a := px(prac, 16, 3, 14); a > 60 {
		t.Errorf("shield bottom-left %d: want see-through", a)
	}
	if _, _, _, a := px(prac, 16, 8, 14); a < 120 {
		t.Errorf("shield bottom point %d: want solid", a)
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
