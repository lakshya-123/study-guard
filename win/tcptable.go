package win

// This file has no build tag: the table decoder is plain Go so its byte layout is tested on any OS.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
)

// TCPRow is one IPv4 TCP connection from GetExtendedTcpTable(TCP_TABLE_OWNER_PID_ALL, AF_INET).
// Addresses and ports are in normal (host) order here.
type TCPRow struct {
	State      uint32
	LocalAddr  net.IP
	LocalPort  uint16
	RemoteAddr net.IP
	RemotePort uint16
	Pid        uint32
}

// tcpRowSize is sizeof(MIB_TCPROW_OWNER_PID): six DWORDs.
//
//	typedef struct _MIB_TCPROW_OWNER_PID {
//	  DWORD dwState;      // offset  0
//	  DWORD dwLocalAddr;  // offset  4, network byte order
//	  DWORD dwLocalPort;  // offset  8, network byte order in the low 16 bits
//	  DWORD dwRemoteAddr; // offset 12, network byte order
//	  DWORD dwRemotePort; // offset 16, network byte order in the low 16 bits
//	  DWORD dwOwningPid;  // offset 20
//	} MIB_TCPROW_OWNER_PID;
//
// MIB_TCPTABLE_OWNER_PID is { DWORD dwNumEntries; MIB_TCPROW_OWNER_PID table[ANY_SIZE]; }, rows from offset 4.
const tcpRowSize = 24

// ErrNoConn: no connection with those ports is in the table.
var ErrNoConn = errors.New("no such TCP connection")

// portOf reads a port stored as a DWORD whose low 16 bits hold the port in network byte order.
// In memory (little-endian DWORD) the port's high byte comes first: port 47615 (0xB9FF) is B9 FF 00 00.
func portOf(b []byte) uint16 { return uint16(b[0])<<8 | uint16(b[1]) }

// DecodeTCPTable decodes a MIB_TCPTABLE_OWNER_PID buffer as Windows fills it (on x86/amd64, little-endian).
func DecodeTCPTable(b []byte) ([]TCPRow, error) {
	if len(b) < 4 {
		return nil, fmt.Errorf("tcp table: %d bytes, too short", len(b))
	}
	n := int(binary.LittleEndian.Uint32(b[0:4]))
	if n < 0 || n > (len(b)-4)/tcpRowSize {
		return nil, fmt.Errorf("tcp table: %d rows don't fit in %d bytes", n, len(b))
	}
	out := make([]TCPRow, 0, n)
	for i := 0; i < n; i++ {
		r := b[4+i*tcpRowSize : 4+(i+1)*tcpRowSize]
		out = append(out, TCPRow{
			State:      binary.LittleEndian.Uint32(r[0:4]),
			LocalAddr:  net.IPv4(r[4], r[5], r[6], r[7]).To4(),
			LocalPort:  portOf(r[8:12]),
			RemoteAddr: net.IPv4(r[12], r[13], r[14], r[15]).To4(),
			RemotePort: portOf(r[16:20]),
			Pid:        binary.LittleEndian.Uint32(r[20:24]),
		})
	}
	return out, nil
}

// FindPortOwner returns the process that owns the loopback connection whose own (local) end is localPort
// and whose other end is remotePort. For a page talking to Study Guard's server, that is the browser's end:
// localPort = the browser's ephemeral port, remotePort = the server's port.
func FindPortOwner(rows []TCPRow, localPort, remotePort uint16) (uint32, error) {
	for _, r := range rows {
		if r.LocalPort == localPort && r.RemotePort == remotePort && r.LocalAddr.IsLoopback() && r.RemoteAddr.IsLoopback() {
			return r.Pid, nil
		}
	}
	return 0, ErrNoConn
}

// SplitLoopback parses a remote address such as "127.0.0.1:52344" into its port. Anything that isn't
// an IPv4 loopback address is an error.
func SplitLoopback(addr string) (uint16, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || !ip.IsLoopback() {
		return 0, fmt.Errorf("%q is not an IPv4 loopback address", host)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return 0, fmt.Errorf("bad port %q", port)
	}
	return uint16(p), nil
}
