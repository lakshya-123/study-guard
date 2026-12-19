package win

import (
	"encoding/binary"
	"testing"
)

func px(p []byte, size, x, y int) (r, g, b, a uint8) {
	i := (y*size + x) * 4
	return p[i], p[i+1], p[i+2], p[i+3]
}

func TestTileColoursAtSixteenPixels(t *testing.T) {
	want := map[string][3]uint8{
		TileIdle: {0x6B, 0x72, 0x78}, TileOffTask: {0x6B, 0x72, 0x78},
		TileStudy: {0x1E, 0x8E, 0x3E}, TileOffline: {0x1E, 0x8E, 0x3E},
		TileNear: {0xE3, 0x8B, 0x00}, TilePass: {0xE3, 0x8B, 0x00}, TileAway: {0xE3, 0x8B, 0x00}, TileCheck: {0xE3, 0x8B, 0x00},
		TileFocus: {0x2F, 0x5B, 0xEA}, TileBlock: {0xD9, 0x30, 0x25}, TileAsk: {0xE3, 0x8B, 0x00}, TileOver: {0xE3, 0x8B, 0x00},
		TileEssential: {0x6B, 0x72, 0x78}, TilePractice: {0x6B, 0x72, 0x78},
	}
	for _, st := range TileNames {
		p := TilePixels(st, 16)
		if st == TileEssential || st == TilePractice {
			// Their own shapes (a round dot, a shield): plain grey, checked in TestR5TrayShapes.
			if r, g, b, a := px(p, 16, 8, 8); a != 255 || [3]uint8{r, g, b} != want[st] {
				t.Errorf("%s: centre %02x%02x%02x/%d", st, r, g, b, a)
			}
			continue
		}
		// Corners are see-through; the top edge in the middle is solid fill colour.
		if _, _, _, a := px(p, 16, 0, 0); a > 100 {
			t.Errorf("%s: corner alpha %d", st, a)
		}
		r, g, b, a := px(p, 16, 8, 1)
		w := want[st]
		if a != 255 || r != w[0] || g != w[1] || b != w[2] {
			t.Errorf("%s: fill = %02x%02x%02x/%d, want %02x%02x%02x", st, r, g, b, a, w[0], w[1], w[2])
		}
		// The tile covers most of the icon: a filled tile, not a 1-pixel ring.
		solid := 0
		for i := 3; i < len(p); i += 4 {
			if p[i] == 255 {
				solid++
			}
		}
		if solid < 16*16*80/100 {
			t.Errorf("%s: only %d of 256 pixels solid", st, solid)
		}
	}
	// Every tile state has a white mark big enough to see at 16 px.
	for _, st := range TileNames {
		if st == TileEssential || st == TilePractice {
			continue
		}
		p := TilePixels(st, 16)
		white := 0
		for i := 0; i < len(p); i += 4 {
			if p[i] > 200 && p[i+1] > 200 && p[i+2] > 200 {
				white++
			}
		}
		if white < 8 {
			t.Errorf("%s: only %d white pixels at 16 px", st, white)
		}
	}
	if r, g, b, _ := px(TilePixels(TileOffTask, 16), 16, 8, 8); r != 255 || g != 255 || b != 255 {
		t.Errorf("off-task: centre %02x%02x%02x, want the white dot (amber means near the limit)", r, g, b)
	}
	if r, g, b, _ := px(TilePixels(TileBlock, 16), 16, 8, 8); r != 255 || g != 255 || b != 255 {
		t.Errorf("block: centre %02x%02x%02x, want the white bar", r, g, b)
	}
}

func TestTileICOLayout(t *testing.T) {
	sizes := []int{16, 20, 24, 32, 48}
	ico := TileICO(TileBlock, sizes...)
	if binary.LittleEndian.Uint16(ico[2:]) != 1 || int(binary.LittleEndian.Uint16(ico[4:])) != len(sizes) {
		t.Fatal("bad ICONDIR")
	}
	for i, s := range sizes {
		e := ico[6+16*i:]
		if int(e[0]) != s || int(e[1]) != s || binary.LittleEndian.Uint16(e[6:]) != 32 {
			t.Fatalf("entry %d: %v", i, e[:8])
		}
		n := int(binary.LittleEndian.Uint32(e[8:]))
		off := int(binary.LittleEndian.Uint32(e[12:]))
		img := ico[off : off+n]
		if binary.LittleEndian.Uint32(img) != 40 || int(int32(binary.LittleEndian.Uint32(img[4:]))) != s || int(int32(binary.LittleEndian.Uint32(img[8:]))) != 2*s {
			t.Fatalf("size %d: bad BITMAPINFOHEADER", s)
		}
		mask := ((s + 31) / 32) * 4 * s
		if n != 40+s*s*4+mask {
			t.Fatalf("size %d: image is %d bytes", s, n)
		}
		// Rows are bottom-up BGRA: the first stored row is the bottom row, whose middle pixel is red fill.
		mid := 40 + (s/2)*4
		if img[mid] != 0x25 || img[mid+1] != 0x30 || img[mid+2] != 0xD9 || img[mid+3] != 255 {
			t.Fatalf("size %d: bottom middle pixel %v", s, img[mid:mid+4])
		}
	}
}

// Colour rule: red only for blocked (over the limit in remind mode is amber: nothing is blocked); focus is
// indigo, not red; no two states share colour and mark.
func TestTileStateRule(t *testing.T) {
	red := map[string]bool{}
	for _, st := range TileNames {
		if r, g, b := TileFill(st); r == 0xD9 && g == 0x30 && b == 0x25 {
			red[st] = true
		}
	}
	if len(red) != 1 || !red[TileBlock] {
		t.Fatalf("red tiles: %v, want only block", red)
	}
	seen := map[string]string{}
	for _, st := range TileAll {
		k := string(TilePixels(st, 32))
		if o, ok := seen[k]; ok {
			t.Errorf("%s and %s look the same", st, o)
		}
		seen[k] = st
	}
	if a, b := TilePixels(TileOffTask, 16), TilePixels(TileNear, 16); string(a) == string(b) {
		t.Fatal("off-task and near-limit look the same")
	}
	if r, _, _ := TileFill(TileOffTask); r == 0xE3 {
		t.Fatal("off-task must not be amber (amber is near the limit)")
	}
}
