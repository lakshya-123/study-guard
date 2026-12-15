package main

import (
	"encoding/binary"
	"testing"
)

func infoEx(level, sid, state uint32, flags int32) []byte {
	b := make([]byte, 64)
	binary.LittleEndian.PutUint32(b[0:], level)
	binary.LittleEndian.PutUint32(b[8:], sid)
	binary.LittleEndian.PutUint32(b[12:], state)
	binary.LittleEndian.PutUint32(b[16:], uint32(flags))
	return b
}

func TestLockedFromInfoEx(t *testing.T) {
	cases := []struct {
		name string
		b    []byte
		sid  uint32
		want bool
	}{
		{"active and unlocked", infoEx(1, 2, 0, 1), 2, false},
		{"locked", infoEx(1, 2, 0, 0), 2, true},
		{"unknown flags", infoEx(1, 2, 0, -1), 2, false},
		{"wrong session id", infoEx(1, 3, 0, 0), 2, false},
		{"wrong level", infoEx(2, 2, 0, 0), 2, false},
		{"too short", make([]byte, 12), 2, false},
	}
	for _, c := range cases {
		if got := lockedFromInfoEx(c.b, c.sid); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
