package win

import "testing"

// D1: the offline window's three buttons used to run off both edges (3 x 230 + gaps in a 614 px window).
func TestButtonsFitTheWindow(t *testing.T) {
	for _, c := range []struct {
		cw   int32
		n    int
		want int32
	}{
		{614, 3, 179}, // offline study: 3 buttons
		{614, 2, 230}, // two buttons keep the full width
		{604, 3, 176},
		{1366, 2, 230},
	} {
		gap := int32(14)
		bw := ButtonWidth(c.cw, gap, 230, 48, c.n)
		if bw != c.want {
			t.Errorf("cw %d, %d buttons: width %d, want %d", c.cw, c.n, bw, c.want)
		}
		total := int32(c.n)*bw + int32(c.n-1)*gap
		if bx := (c.cw - total) / 2; bx < 24 || bx+total > c.cw-24 {
			t.Errorf("cw %d, %d buttons: row from %d to %d doesn't fit", c.cw, c.n, bx, bx+total)
		}
	}
	// At 150 % everything scales together and still fits.
	if bw := ButtonWidth(921, 21, 345, 72, 3); 3*bw+2*21 > 921-72 {
		t.Errorf("150%%: %d px buttons don't fit", bw)
	}
}
