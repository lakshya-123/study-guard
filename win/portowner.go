//go:build windows

package win

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi              = windows.NewLazySystemDLL("iphlpapi.dll")
	pGetExtendedTcpTable  = iphlpapi.NewProc("GetExtendedTcpTable")
	errInsufficientBuffer = uintptr(windows.ERROR_INSUFFICIENT_BUFFER)
)

const (
	afInet               = 2
	tcpTableOwnerPidAll  = 5
	maxTCPTableAttempts  = 4
	maxTCPTableSizeBytes = 16 << 20
)

// tcpTable reads the IPv4 TCP table with owning process IDs.
func tcpTable() ([]TCPRow, error) {
	if err := pGetExtendedTcpTable.Find(); err != nil {
		return nil, err
	}
	size := uint32(64 << 10)
	for i := 0; i < maxTCPTableAttempts; i++ {
		buf := make([]byte, size)
		r, _, _ := pGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidAll, 0)
		switch r {
		case 0:
			if int(size) < len(buf) {
				buf = buf[:size]
			}
			return DecodeTCPTable(buf)
		case errInsufficientBuffer:
			size += 4 << 10 // connections can appear between the two calls
			if size > maxTCPTableSizeBytes {
				return nil, fmt.Errorf("GetExtendedTcpTable wants %d bytes", size)
			}
		default:
			return nil, fmt.Errorf("GetExtendedTcpTable failed: %d", r)
		}
	}
	return nil, fmt.Errorf("GetExtendedTcpTable: table kept growing")
}

// PortOwnerExe returns the full program path of the process that owns the IPv4 loopback connection whose
// own end is localPort and whose other end is remotePort (for a browser calling Study Guard's server:
// the browser's port, then the server's port).
func PortOwnerExe(localPort, remotePort uint16) (string, error) {
	rows, err := tcpTable()
	if err != nil {
		return "", err
	}
	pid, err := FindPortOwner(rows, localPort, remotePort)
	if err != nil {
		return "", err
	}
	p := ImagePath(pid)
	if p == "" {
		return "", fmt.Errorf("can't read the program of process %d", pid)
	}
	return p, nil
}
