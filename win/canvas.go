package win

import "math"

// This file has no build tag so the drawing is tested on any OS.
//
// GDI's RoundRect has no anti-aliasing, so rounded cards and buttons are drawn here, into the pixels of
// a 32-bit DIB section (0x00RRGGBB per pixel, top-down). Text is then drawn over them with GDI.

// Canvas is a block of pixels, row by row.
type Canvas struct {
	W, H int
	Pix  []uint32
}

// NewCanvas makes a canvas with its own pixels (tests; Windows wraps a DIB section's pixels instead).
func NewCanvas(w, h int) *Canvas { return &Canvas{W: w, H: h, Pix: make([]uint32, w*h)} }

// pack makes an opaque pixel. The alpha byte is set so the window's 1px edge, where its frame is extended
// into the client area for the drop shadow, shows the painted colour instead of the glass behind it.
func pack(c Color) uint32 { return 0xFF000000 | uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B) }

// At reads a pixel as a Color.
func (cv *Canvas) At(x, y int) Color {
	v := cv.Pix[y*cv.W+x]
	return Color{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

// Fill paints every pixel. It copies in doubling runs, so a 4K screen fills in a few milliseconds.
func (cv *Canvas) Fill(c Color) {
	if len(cv.Pix) == 0 {
		return
	}
	cv.Pix[0] = pack(c)
	for n := 1; n < len(cv.Pix); n *= 2 {
		copy(cv.Pix[n:], cv.Pix[:n])
	}
}

// FillRect paints a rectangle (clipped to the canvas).
func (cv *Canvas) FillRect(r rect, c Color) {
	r = r.clip(cv.W, cv.H)
	if r.empty() {
		return
	}
	v := pack(c)
	w := int(r.Right - r.Left)
	row := cv.Pix[int(r.Top)*cv.W+int(r.Left) : int(r.Top)*cv.W+int(r.Left)+w]
	for i := range row {
		row[i] = v
	}
	for y := r.Top + 1; y < r.Bottom; y++ {
		o := int(y)*cv.W + int(r.Left)
		copy(cv.Pix[o:o+w], row)
	}
}

// RoundRect paints a rounded rectangle with smooth (anti-aliased) corners, blended over what is there.
// Only rows from clipTop to clipBottom are painted (a card's state bar is its top 4 rows).
func (cv *Canvas) RoundRect(r rect, radius int32, c Color, clipTop, clipBottom int32) {
	cv.ring(r, radius, rect{}, 0, c, clipTop, clipBottom)
}

// Ring paints the area inside outer and outside inner (both rounded): a border or a focus ring.
func (cv *Canvas) Ring(outer rect, ro int32, inner rect, ri int32, c Color) {
	cv.ring(outer, ro, inner, ri, c, outer.Top, outer.Bottom)
}

func (cv *Canvas) ring(outer rect, ro int32, inner rect, ri int32, c Color, clipTop, clipBottom int32) {
	box := outer.clip(cv.W, cv.H)
	if clipTop > box.Top {
		box.Top = clipTop
	}
	if clipBottom < box.Bottom {
		box.Bottom = clipBottom
	}
	if box.empty() {
		return
	}
	hole := !inner.empty()
	for y := box.Top; y < box.Bottom; y++ {
		base := int(y) * cv.W
		for x := box.Left; x < box.Right; x++ {
			a := coverage(outer, ro, x, y)
			if a <= 0 {
				continue
			}
			if hole {
				a -= coverage(inner, ri, x, y)
				if a <= 0 {
					continue
				}
			}
			p := &cv.Pix[base+int(x)]
			if a >= 1 {
				*p = pack(c)
			} else {
				*p = blend(*p, c, a)
			}
		}
	}
}

// coverage is how much of pixel (x, y) lies inside a rounded rectangle: 0, 1, or in between at a
// rounded corner (from the distance of the pixel's centre to the corner's circle).
func coverage(r rect, rad int32, x, y int32) float64 {
	if x < r.Left || x >= r.Right || y < r.Top || y >= r.Bottom {
		return 0
	}
	if rad <= 0 {
		return 1
	}
	if m := min(r.Right-r.Left, r.Bottom-r.Top) / 2; rad > m {
		rad = m
	}
	fx, fy := float64(x)+0.5, float64(y)+0.5
	R := float64(rad)
	var cx, cy float64
	switch {
	case fx < float64(r.Left)+R:
		cx = float64(r.Left) + R
	case fx > float64(r.Right)-R:
		cx = float64(r.Right) - R
	default:
		return 1
	}
	switch {
	case fy < float64(r.Top)+R:
		cy = float64(r.Top) + R
	case fy > float64(r.Bottom)-R:
		cy = float64(r.Bottom) - R
	default:
		return 1
	}
	dx, dy := fx-cx, fy-cy
	d := math.Sqrt(dx*dx + dy*dy)
	a := R - d + 0.5
	if a <= 0 {
		return 0
	}
	if a >= 1 {
		return 1
	}
	return a
}

func blend(p uint32, c Color, a float64) uint32 {
	mix := func(from uint32, to uint8) uint32 {
		return uint32(float64(from)*(1-a) + float64(to)*a + 0.5)
	}
	return 0xFF000000 | mix(p>>16&0xFF, c.R)<<16 | mix(p>>8&0xFF, c.G)<<8 | mix(p&0xFF, c.B)
}

func (r rect) empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

func (r rect) clip(w, h int) rect {
	if r.Left < 0 {
		r.Left = 0
	}
	if r.Top < 0 {
		r.Top = 0
	}
	if r.Right > int32(w) {
		r.Right = int32(w)
	}
	if r.Bottom > int32(h) {
		r.Bottom = int32(h)
	}
	return r
}

func (r rect) inset(d int32) rect { return rect{r.Left + d, r.Top + d, r.Right - d, r.Bottom - d} }

func (r rect) offset(dx, dy int32) rect {
	return rect{r.Left + dx, r.Top + dy, r.Right + dx, r.Bottom + dy}
}

// PaintCard draws a card: its 1px border, its surface and its state bar (the card's top rows, following
// its rounded corners). radius 0 draws a square card (a dialog, whose window corners Windows rounds).
func (cv *Canvas) PaintCard(card rect, radius, bar int32, barColor Color, border bool) {
	if border {
		cv.RoundRect(card, radius, ColBorder, card.Top, card.Bottom)
		cv.RoundRect(card.inset(1), max(radius-1, 0), ColSurface, card.Top, card.Bottom)
	} else {
		cv.RoundRect(card, radius, ColSurface, card.Top, card.Bottom)
	}
	cv.RoundRect(card, radius, barColor, card.Top, card.Top+bar)
}

// PaintButton draws a button's shape into a canvas the size of the button's window: the visible button is
// the window inset by ring (room for the focus ring). bg is what is behind it.
func (cv *Canvas) PaintButton(look BtnLook, bg Color, ring, radius, line int32) {
	cv.Fill(bg)
	full := rect{0, 0, int32(cv.W), int32(cv.H)}
	b := full.inset(ring)
	if look.Ring {
		// 2px ring with a gap of the background between it and the button.
		o := b.inset(-ring)
		cv.Ring(o, radius+ring, o.inset(line*2), radius+ring-line*2, look.RingCol)
	}
	if look.HasBord {
		cv.RoundRect(b, radius, look.Border, b.Top, b.Bottom)
		in := b.inset(line)
		cv.RoundRect(in, max(radius-line, 0), look.Fill, in.Top, in.Bottom)
	} else if look.HasFill {
		cv.RoundRect(b, radius, look.Fill, b.Top, b.Bottom)
	}
}

// PaintField draws the text box's frame: surface-2 with a 1px border, accent and 2px wide while it has
// the keyboard.
func (cv *Canvas) PaintField(f rect, radius, line int32, focused bool) {
	bc, w := ColCtlBorder, line
	if focused {
		bc, w = ColAccent, 2*line
	}
	cv.RoundRect(f, radius, bc, f.Top, f.Bottom)
	in := f.inset(w)
	cv.RoundRect(in, max(radius-w, 0), ColSurface2, in.Top, in.Bottom)
}

// shieldPoly is Study Guard's shield (the web's brand mark) in a 20×20 box: a polygon from its outline.
var shieldPoly = func() [][2]float64 {
	cubic := func(p0, p1, p2, p3 [2]float64, n int) [][2]float64 {
		var out [][2]float64
		for i := 1; i <= n; i++ {
			t := float64(i) / float64(n)
			u := 1 - t
			out = append(out, [2]float64{
				u*u*u*p0[0] + 3*u*u*t*p1[0] + 3*u*t*t*p2[0] + t*t*t*p3[0],
				u*u*u*p0[1] + 3*u*u*t*p1[1] + 3*u*t*t*p2[1] + t*t*t*p3[1]})
		}
		return out
	}
	pts := [][2]float64{{10, 1.5}, {3, 4.2}, {3, 9.3}}
	pts = append(pts, cubic([2]float64{3, 9.3}, [2]float64{3, 13.6}, [2]float64{5.9, 17.2}, [2]float64{10, 18.5}, 12)...)
	pts = append(pts, cubic([2]float64{10, 18.5}, [2]float64{14.1, 17.2}, [2]float64{17, 13.6}, [2]float64{17, 9.3}, 12)...)
	return append(pts, [2]float64{17, 4.2})
}()

func inPoly(poly [][2]float64, x, y float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
			in = !in
		}
	}
	return in
}

// PaintShield draws the shield (study green with a white check) filling r, anti-aliased, over what is there.
func (cv *Canvas) PaintShield(r rect) {
	box := r.clip(cv.W, cv.H)
	sx := 20 / float64(r.Right-r.Left)
	sy := 20 / float64(r.Bottom-r.Top)
	const ss = 4
	for y := box.Top; y < box.Bottom; y++ {
		for x := box.Left; x < box.Right; x++ {
			var shield, check float64
			for j := 0; j < ss; j++ {
				for i := 0; i < ss; i++ {
					u := (float64(x-r.Left) + (float64(i)+0.5)/ss) * sx
					v := (float64(y-r.Top) + (float64(j)+0.5)/ss) * sy
					if !inPoly(shieldPoly, u, v) {
						continue
					}
					shield++
					if segDist(u, v, 6.8, 10, 9, 12.2) < 0.95 || segDist(u, v, 9, 12.2, 13.2, 7.8) < 0.95 {
						check++
					}
				}
			}
			if shield == 0 {
				continue
			}
			p := &cv.Pix[int(y)*cv.W+int(x)]
			*p = blend(*p, ColStudyBar, shield/(ss*ss))
			if check > 0 {
				*p = blend(*p, Hex(0xFFFFFF), check/(ss*ss))
			}
		}
	}
}

// Line draws an anti-aliased line of width w (pixels) from (x0, y0) to (x1, y1).
func (cv *Canvas) Line(x0, y0, x1, y1, w float64, c Color) {
	r := rect{int32(math.Floor(math.Min(x0, x1) - w)), int32(math.Floor(math.Min(y0, y1) - w)),
		int32(math.Ceil(math.Max(x0, x1) + w)), int32(math.Ceil(math.Max(y0, y1) + w))}.clip(cv.W, cv.H)
	const ss = 4
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			n := 0.0
			for j := 0; j < ss; j++ {
				for i := 0; i < ss; i++ {
					if segDist(float64(x)+(float64(i)+0.5)/ss, float64(y)+(float64(j)+0.5)/ss, x0, y0, x1, y1) <= w/2 {
						n++
					}
				}
			}
			if n > 0 {
				p := &cv.Pix[int(y)*cv.W+int(x)]
				*p = blend(*p, c, n/(ss*ss))
			}
		}
	}
}
