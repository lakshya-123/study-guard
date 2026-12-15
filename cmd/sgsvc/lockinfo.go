package main

import "encoding/binary"

// lockedFromInfoEx decodes a WTSINFOEXW buffer. It only trusts the flags when
// Level is 1 and the SessionId inside matches the session that was asked about.
func lockedFromInfoEx(b []byte, sid uint32) bool {
	if len(b) < 20 {
		return false
	}
	if binary.LittleEndian.Uint32(b[0:4]) != 1 {
		return false
	}
	if binary.LittleEndian.Uint32(b[8:12]) != sid {
		return false
	}
	return int32(binary.LittleEndian.Uint32(b[16:20])) == 0
}
