package win

// This file has no build tag so the layout sums are tested on any OS.

// ButtonWidth fits n buttons side by side in a client area cw wide, keeping `margin` free in all (half
// on each side) and `gap` between them: min(max, (cw-margin-gap*(n-1))/n).
func ButtonWidth(cw, gap, max, margin int32, n int) int32 {
	if n <= 0 {
		return max
	}
	bw := (cw - margin - gap*int32(n-1)) / int32(n)
	if bw > max {
		bw = max
	}
	return bw
}
