package win

// This file has no build tag: the tray icons are drawn in plain Go so they can be checked on any OS.

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
)

// Tray icon states. The fill colour follows the one colour rule (round 5): red only when something is
// blocked, indigo for a focus block, amber for a pass, being away, a question waiting, the last 10 minutes
// and the limit passed in remind mode (nothing is blocked then); green for study and offline study; grey
// otherwise. No two states look alike: a small white mark (a white shield on a lighter grey badge for the
// practice day, a dark dot on the lightest grey badge for essential time), tells states of one colour apart. A
// state may carry a corner dot ("study+near"): amber when 10 minutes or less of off-task time are left, a
// solid darker amber with a white keyline when the limit is passed in remind mode, whatever is in front.
const (
	TileIdle    = "app"     // grey with two pause bars: paused (starting, another account is using Study Guard)
	TileStudy   = "study"   // green with a check mark
	TileOffline = "offline" // green with a ring: the offline study timer
	TileCheck   = "check"   // amber with a ring and a dot: the offline check waits for an answer
	TileOffTask = "offtask" // grey with a white dot: off-task, plenty of time left
	TileNear    = "near"    // amber with "!": within 10 minutes of the off-task limit
	TilePass    = "pass"    // amber with an hourglass: a pass is running
	TileAway    = "away"    // amber with three dots: away from the laptop
	TileFocus   = "focus"   // indigo with a ring and a dot: a focus block
	TileBlock   = "block"   // red with a bar: off-task things are blocked
	TileAsk     = "ask"     // amber with "?": "Were you studying?" waits for an answer
	TileOver    = "over"    // amber with "!!": off-task past the limit in remind mode (nothing is blocked)
	// TileEssential is a light grey badge with a dark dot: essential or not-yet-known time, which counts for nothing.
	TileEssential = "essential"
	// TilePractice is a white shield on a #80868B rounded-square badge, like every other state's badge: the
	// practice (watch-only) day, with nothing study or off-task in front.
	TilePractice = "practice"
)

// Corner dots, added to a state's name.
const (
	DotNear = "+near" // amber corner dot: 10 minutes or less of off-task time left
	DotOver = "+over" // solid darker amber corner dot (#E37400) with a white keyline: past the limit in remind mode
)

// TileNames lists every tray icon state (without dots).
var TileNames = []string{TileIdle, TileStudy, TileOffline, TileCheck, TileOffTask, TileNear, TilePass, TileAway, TileFocus, TileBlock, TileAsk, TileOver, TileEssential, TilePractice}

// TileAll lists every icon the tray may show: each state, and each with either corner dot.
var TileAll = func() []string {
	out := append([]string(nil), TileNames...)
	for _, st := range TileNames {
		out = append(out, st+DotNear, st+DotOver)
	}
	return out
}()

// splitDot cuts a corner dot off a state's name: "study+near" -> "study", "+near".
func splitDot(state string) (base, dot string) {
	for _, d := range []string{DotNear, DotOver} {
		if b, ok := strings.CutSuffix(state, d); ok {
			return b, d
		}
	}
	return state, ""
}

type rgbColor struct{ R, G, B uint8 }

var (
	tileGrey   = rgbColor{0x6B, 0x72, 0x78}
	tileGreen  = rgbColor{0x1E, 0x8E, 0x3E}
	tileAmber  = rgbColor{0xE3, 0x8B, 0x00}
	tileIndigo = rgbColor{0x2F, 0x5B, 0xEA} // accent (light), as the web's focus colour
	tileRed    = rgbColor{0xD9, 0x30, 0x25}
	tilePrac   = rgbColor{0x80, 0x86, 0x8B} // the practice day's badge: a lighter grey than off-task's
	tileLight  = rgbColor{0xBD, 0xC1, 0xC6} // essential time's badge: the lightest grey, told from off-task by tone
	tileDark   = rgbColor{0x5F, 0x63, 0x68} // essential time's mark: a dark dot (no white mark, so it reads as quiet)
	tileWhite  = rgbColor{0xFF, 0xFF, 0xFF}
	dotAmber   = rgbColor{0xF5, 0xA5, 0x24} // warn bar #F5A524
	dotOver    = rgbColor{0xE3, 0x74, 0x00} // warn bar (light) #E37400, solid, with a white keyline
)

// The corner dot: its centre and radius, and the see-through gap around it, in units of the tile size
// (6 px across at 16 px). The over dot's white keyline is as wide as the gap (1 px at 16 px) and takes its
// place.
const dotX, dotY, dotR, dotGap = 0.80, 0.20, 0.19, 0.0625

// TileFill is the fill colour of a state (exported for tests and docs).
func TileFill(state string) (r, g, b uint8) {
	c := tileFill(state)
	return c.R, c.G, c.B
}

func tileFill(state string) rgbColor {
	state, _ = splitDot(state)
	switch state {
	case TileStudy, TileOffline:
		return tileGreen
	case TileNear, TilePass, TileAway, TileCheck, TileAsk, TileOver:
		return tileAmber
	case TileFocus:
		return tileIndigo
	case TileBlock:
		return tileRed
	case TilePractice:
		return tilePrac
	case TileEssential:
		return tileLight
	}
	return tileGrey
}

// DotColor is the corner dot's colour of a state, and whether it has one (exported for tests).
func DotColor(state string) (r, g, b uint8, ok bool) {
	switch _, d := splitDot(state); d {
	case DotNear:
		return dotAmber.R, dotAmber.G, dotAmber.B, true
	case DotOver:
		return dotOver.R, dotOver.G, dotOver.B, true
	}
	return 0, 0, 0, false
}

// questionMark: the "?" of TileAsk, as a polyline (an arc and its stem) plus a dot below.
var questionMark = func() [][2]float64 {
	var pts [][2]float64
	const cx, cy, r = 0.5, 0.38, 0.15
	for i := 0; i <= 16; i++ {
		a := (165 - float64(i)*215/16) * math.Pi / 180 // from the left, over the top, to the lower right
		pts = append(pts, [2]float64{cx + r*math.Cos(a), cy - r*math.Sin(a)})
	}
	return append(pts, [2]float64{0.5, 0.6})
}()

// distance from p to the segment a-b, all in units of the tile size
func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	x, y := ax+t*dx-px, ay+t*dy-py
	return math.Hypot(x, y)
}

// mark returns the colour of the state's white mark at (x, y) in 0..1, or ok=false.
func mark(state string, x, y float64) (rgbColor, bool) {
	state, _ = splitDot(state)
	const w = 0.075 // half the stroke width
	ring := func(r float64) bool { d := math.Hypot(x-0.5, y-0.5); return d > r && d < r+2*w }
	switch state {
	case TileStudy:
		if segDist(x, y, 0.27, 0.53, 0.43, 0.69) < w || segDist(x, y, 0.43, 0.69, 0.75, 0.33) < w {
			return tileWhite, true
		}
	case TileOffline:
		if ring(0.20) {
			return tileWhite, true
		}
	case TileFocus, TileCheck:
		if ring(0.22) || math.Hypot(x-0.5, y-0.5) < 0.09 {
			return tileWhite, true
		}
	case TileAway:
		for _, cx := range []float64{0.27, 0.5, 0.73} {
			if math.Hypot(x-cx, y-0.5) < 0.085 {
				return tileWhite, true
			}
		}
	case TileOffTask:
		if math.Hypot(x-0.5, y-0.5) < 0.17 {
			return tileWhite, true
		}
	case TileEssential: // a dark dot on the light badge
		if math.Hypot(x-0.5, y-0.5) < 0.17 {
			return tileDark, true
		}
	case TileNear:
		if segDist(x, y, 0.5, 0.24, 0.5, 0.56) < w || math.Hypot(x-0.5, y-0.76) < w*1.15 {
			return tileWhite, true
		}
	case TileOver: // "!!": past the limit, two marks where near has one
		for _, cx := range []float64{0.36, 0.64} {
			if segDist(x, y, cx, 0.24, cx, 0.56) < w || math.Hypot(x-cx, y-0.76) < w*1.15 {
				return tileWhite, true
			}
		}
	case TileAsk:
		for i := 1; i < len(questionMark); i++ {
			a, b := questionMark[i-1], questionMark[i]
			if segDist(x, y, a[0], a[1], b[0], b[1]) < w*0.9 {
				return tileWhite, true
			}
		}
		if math.Hypot(x-0.5, y-0.79) < w*1.15 {
			return tileWhite, true
		}
	case TilePass: // an hourglass: top and bottom bars joined by an X
		if segDist(x, y, 0.3, 0.25, 0.7, 0.25) < w || segDist(x, y, 0.3, 0.75, 0.7, 0.75) < w ||
			segDist(x, y, 0.33, 0.25, 0.67, 0.75) < w*0.85 || segDist(x, y, 0.67, 0.25, 0.33, 0.75) < w*0.85 {
			return tileWhite, true
		}
	case TileBlock:
		if segDist(x, y, 0.27, 0.5, 0.73, 0.5) < w*1.2 {
			return tileWhite, true
		}
	case TilePractice: // a shield, 60% of the badge
		if inShield(0.5+(x-0.5)/0.6, 0.51+(y-0.5)/0.6) {
			return tileWhite, true
		}
	case TileIdle: // two pause bars
		if segDist(x, y, 0.38, 0.3, 0.38, 0.7) < w || segDist(x, y, 0.62, 0.3, 0.62, 0.7) < w {
			return tileWhite, true
		}
	}
	return rgbColor{}, false
}

// inShape: inside the state's shape. Every state is the same rounded-square badge (round 7: essential time
// too, as a light badge with a dark dot, so the family reads as one).
func inShape(state string, x, y float64) bool {
	return inTile(x, y)
}

// inShield (in the shield's own unit square): a shield with a flat top and slightly rounded top corners, straight sides down to the middle,
// and sides curving in to a point at the bottom.
func inShield(x, y float64) bool {
	const top, mid, bottom, hw, r = 0.06, 0.48, 0.96, 0.40, 0.10
	if y < top || y > bottom {
		return false
	}
	w := hw
	if y > mid {
		t := (y - mid) / (bottom - mid)
		w = hw * (1 - t*t)
	}
	if math.Abs(x-0.5) > w {
		return false
	}
	// The top corners.
	if y < top+r && math.Abs(x-0.5) > hw-r {
		cx := 0.5 + math.Copysign(hw-r, x-0.5)
		return math.Hypot(x-cx, y-(top+r)) <= r
	}
	return true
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
	dr, dg, db, hasDot := DotColor(state)
	dot := rgbColor{dr, dg, db}
	out := make([]byte, size*size*4)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, n float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					if hasDot {
						// The dot sits over the corner, with a see-through gap that sets it off the tile.
						if d := math.Hypot(x-dotX, y-dotY); d < dotR {
							r, g, b, n = r+float64(dot.R), g+float64(dot.G), b+float64(dot.B), n+1
							continue
						} else if d < dotR+dotGap {
							if strings.HasSuffix(state, DotOver) {
								// The over dot's white keyline: it reads as its own solid dot on any taskbar.
								r, g, b, n = r+float64(tileWhite.R), g+float64(tileWhite.G), b+float64(tileWhite.B), n+1
							}
							continue // the near dot: a see-through gap
						}
					}
					if !inShape(state, x, y) {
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
