package win

import (
	"encoding/binary"
	"testing"
)

// row builds one MIB_TCPROW_OWNER_PID exactly as Windows lays it out in memory.
func row(state uint32, la [4]byte, lp uint16, ra [4]byte, rp uint16, pid uint32) []byte {
	b := make([]byte, tcpRowSize)
	binary.LittleEndian.PutUint32(b[0:], state)
	copy(b[4:8], la[:]) // network order: first octet first
	b[8], b[9] = byte(lp>>8), byte(lp)
	copy(b[12:16], ra[:])
	b[16], b[17] = byte(rp>>8), byte(rp)
	binary.LittleEndian.PutUint32(b[20:], pid)
	return b
}

func table(rows ...[]byte) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, uint32(len(rows)))
	for _, r := range rows {
		b = append(b, r...)
	}
	return b
}

var lo = [4]byte{127, 0, 0, 1}

func TestDecodeTCPTableLayout(t *testing.T) {
	// Bytes written out by hand from the documented MIB_TCPTABLE_OWNER_PID layout (not with row() below):
	// a loopback connection from port 52344 to 47615 owned by PID 9132, its server end owned by PID 4410.
	raw := []byte{
		0x02, 0x00, 0x00, 0x00, // 2 rows
		// client end: ESTABLISHED (5), 127.0.0.1:52344 -> 127.0.0.1:47615, pid 9132
		0x05, 0x00, 0x00, 0x00, 0x7f, 0x00, 0x00, 0x01, 0xcc, 0x78, 0x00, 0x00, 0x7f, 0x00, 0x00, 0x01, 0xb9, 0xff, 0x00, 0x00, 0xac, 0x23, 0x00, 0x00,
		// server end: ESTABLISHED, 127.0.0.1:47615 -> 127.0.0.1:52344, pid 4410
		0x05, 0x00, 0x00, 0x00, 0x7f, 0x00, 0x00, 0x01, 0xb9, 0xff, 0x00, 0x00, 0x7f, 0x00, 0x00, 0x01, 0xcc, 0x78, 0x00, 0x00, 0x3a, 0x11, 0x00, 0x00,
	}
	rows, err := DecodeTCPTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	r := rows[0]
	if r.State != 5 || r.LocalAddr.String() != "127.0.0.1" || r.LocalPort != 52344 || r.RemoteAddr.String() != "127.0.0.1" || r.RemotePort != 47615 || r.Pid != 9132 {
		t.Fatalf("row 0 = %+v", r)
	}
	if rows[1].LocalPort != 47615 || rows[1].RemotePort != 52344 || rows[1].Pid != 4410 {
		t.Fatalf("row 1 = %+v", rows[1])
	}
	pid, err := FindPortOwner(rows, 52344, 47615)
	if err != nil || pid != 9132 {
		t.Fatalf("client end owner = %d, %v; want 9132", pid, err)
	}
	pid, err = FindPortOwner(rows, 47615, 52344)
	if err != nil || pid != 4410 {
		t.Fatalf("server end owner = %d, %v; want 4410", pid, err)
	}
	if _, err := FindPortOwner(rows, 52345, 47615); err != ErrNoConn {
		t.Fatalf("missing connection: err = %v", err)
	}
}

func TestDecodeTCPTableIgnoresOtherHosts(t *testing.T) {
	b := table(
		row(5, [4]byte{192, 168, 1, 4}, 52344, [4]byte{142, 250, 1, 1}, 47615, 11), // not loopback: never matches
		row(5, lo, 52344, lo, 47616, 12),                                           // another server port
		row(5, lo, 52344, lo, 47615, 13),
	)
	rows, err := DecodeTCPTable(b)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := FindPortOwner(rows, 52344, 47615)
	if err != nil || pid != 13 {
		t.Fatalf("owner = %d, %v; want 13", pid, err)
	}
	// Low and high ports keep their byte order.
	for _, p := range []uint16{1, 255, 256, 443, 65535} {
		rs, _ := DecodeTCPTable(table(row(2, lo, p, lo, p, 7)))
		if rs[0].LocalPort != p || rs[0].RemotePort != p {
			t.Fatalf("port %d decoded as %d/%d", p, rs[0].LocalPort, rs[0].RemotePort)
		}
	}
}

func TestDecodeTCPTableBadBuffers(t *testing.T) {
	if _, err := DecodeTCPTable(nil); err == nil {
		t.Fatal("empty buffer accepted")
	}
	b := table(row(5, lo, 1, lo, 2, 3))
	if _, err := DecodeTCPTable(b[:len(b)-1]); err == nil {
		t.Fatal("cut-off row accepted")
	}
	binary.LittleEndian.PutUint32(b, 0xFFFFFFFF)
	if _, err := DecodeTCPTable(b); err == nil {
		t.Fatal("huge row count accepted")
	}
	rows, err := DecodeTCPTable(table())
	if err != nil || len(rows) != 0 {
		t.Fatalf("empty table: %v %v", rows, err)
	}
}

func TestSplitLoopback(t *testing.T) {
	if p, err := SplitLoopback("127.0.0.1:52344"); err != nil || p != 52344 {
		t.Fatalf("got %d, %v", p, err)
	}
	for _, bad := range []string{"[::1]:5000", "10.0.0.2:5000", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:99999", "x:1"} {
		if _, err := SplitLoopback(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}
