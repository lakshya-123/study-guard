package win

// This file has no build tag: the tray icons are drawn in plain Go so they can be checked on any OS.

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Tray icon states. The fill colour says how the day stands; a small white mark says what is going on.
const (
	TileIdle    = "app"     // grey: starting, paused, another account counting
	TileStudy   = "study"   // green with a check mark
	TileOffline = "offline" // green with a ring: the offline study timer
	TileOffTask = "offtask" // grey with an amber dot: off-task, plenty of time left
	TileNear    = "near"    // amber with "!": within 10 minutes of the off-task limit
	TileBlock   = "block"   // red with a bar: off-task things are blocked
	TileAway    = "away"    // grey with a white ring: away from the laptop
)

// TileNames lists every tray icon state.
var TileNames = []string{TileIdle, TileStudy, TileOffline, TileOffTask, TileNear, TileBlock, TileAway}

type rgbColor struct{ R, G, B uint8 }

var (
	tileGrey  = rgbColor{0x6B, 0x72, 0x78}
	tileGreen = rgbColor{0x1E, 0x8E, 0x3E}
	tileAmber = rgbColor{0xE3, 0x8B, 0x00}
	tileRed   = rgbColor{0xD9, 0x30, 0x25}
	tileWhite = rgbColor{0xFF, 0xFF, 0xFF}
)

// TileFill is the fill colour of a state (exported for tests and docs).
func TileFill(state string) (r, g, b uint8) {
	c := tileFill(state)
	return c.R, c.G, c.B
}

func tileFill(state string) rgbColor {
	switch state {
	case TileStudy, TileOffline:
		return tileGreen
	case TileNear:
		return tileAmber
	case TileBlock:
		return tileRed
	}
	return tileGrey
}

// distance from p to the segment a-b, all in units of the tile size
func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	x, y := ax+t*dx-px, ay+t*dy-py
	return math.Hypot(x, y)
}

// mark returns the colour of the state's white or amber mark at (x, y) in 0..1, or ok=false.
func mark(state string, x, y float64) (rgbColor, bool) {
	const w = 0.075 // half the stroke width
	switch state {
	case TileStudy:
		if segDist(x, y, 0.27, 0.53, 0.43, 0.69) < w || segDist(x, y, 0.43, 0.69, 0.75, 0.33) < w {
			return tileWhite, true
		}
	case TileOffline, TileAway:
		if d := math.Hypot(x-0.5, y-0.5); d > 0.20 && d < 0.20+2*w {
			return tileWhite, true
		}
	case TileOffTask:
		if math.Hypot(x-0.5, y-0.5) < 0.24 {
			return tileAmber, true
		}
	case TileNear:
		if segDist(x, y, 0.5, 0.24, 0.5, 0.56) < w || math.Hypot(x-0.5, y-0.76) < w*1.15 {
			return tileWhite, true
		}
	case TileBlock:
		if segDist(x, y, 0.27, 0.5, 0.73, 0.5) < w*1.2 {
			return tileWhite, true
		}
	}
	return rgbColor{}, false
}

// inTile: inside a square with rounded corners filling the whole icon (radius 18% of the size).
func inTile(x, y float64) bool {
	const r = 0.18
	cx := math.Max(r, math.Min(1-r, x))
	cy := math.Max(r, math.Min(1-r, y))
	return math.Hypot(x-cx, y-cy) <= r
}

// TilePixels draws one state at size×size, top row first, as non-premultiplied RGBA.
func TilePixels(state string, size int) []byte {
	const ss = 4 // 4×4 samples per pixel
	fill := tileFill(state)
	out := make([]byte, size*size*4)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, n float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					if !inTile(x, y) {
						continue
					}
					c := fill
					if m, ok := mark(state, x, y); ok {
						c = m
					}
					r, g, b, n = r+float64(c.R), g+float64(c.G), b+float64(c.B), n+1
				}
			}
			i := (py*size + px) * 4
			if n > 0 {
				out[i], out[i+1], out[i+2] = uint8(r/n+0.5), uint8(g/n+0.5), uint8(b/n+0.5)
				out[i+3] = uint8(n/(ss*ss)*255 + 0.5)
			}
		}
	}
	return out
}

// TileICO makes an .ico file holding the state at each of the given sizes (32-bit images with alpha).
func TileICO(state string, sizes ...int) []byte {
	var imgs [][]byte
	for _, s := range sizes {
		imgs = append(imgs, dib(TilePixels(state, s), s))
	}
	var buf bytes.Buffer
	le := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	le(uint16(0))
	le(uint16(1)) // icon
	le(uint16(len(sizes)))
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		b := byte(s)
		if s >= 256 {
			b = 0
		}
		buf.WriteByte(b)
		buf.WriteByte(b)
		buf.WriteByte(0) // no palette
		buf.WriteByte(0)
		le(uint16(1))  // planes
		le(uint16(32)) // bits per pixel
		le(uint32(len(imgs[i])))
		le(uint32(off))
		off += len(imgs[i])
	}
	for _, im := range imgs {
		buf.Write(im)
	}
	return buf.Bytes()
}

// dib is one icon image: BITMAPINFOHEADER, BGRA rows bottom-up, then a 1-bit AND mask (all zero: the
// alpha channel decides). This is the form CreateIconFromResourceEx takes.
func dib(rgba []byte, size int) []byte {
	maskRow := ((size + 31) / 32) * 4
	var buf bytes.Buffer
	le := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	le(uint32(40))      // biSize
	le(int32(size))     // biWidth
	le(int32(size * 2)) // biHeight: colour plus mask
	le(uint16(1))       // biPlanes
	le(uint16(32))      // biBitCount
	le(uint32(0))       // BI_RGB
	le(uint32(size*size*4 + maskRow*size))
	le(int32(0))
	le(int32(0))
	le(uint32(0))
	le(uint32(0))
	for y := size - 1; y >= 0; y-- {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			buf.Write([]byte{rgba[i+2], rgba[i+1], rgba[i], rgba[i+3]})
		}
	}
	buf.Write(make([]byte, maskRow*size))
	return buf.Bytes()
}
