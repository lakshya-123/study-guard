//go:build windows

package win

import (
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"
)

var (
	bootOnce sync.Once
	bootID   string
)

// BootID names this Windows boot, or "" when it can't be read.
//
// It is the DWORD BootId under HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\
// PrefetchParameters, which Windows (8 and later) raises by one on every boot. A Fast Startup "boot"
// resumes the hibernated kernel, so GetTickCount64 keeps running there too: whether or not BootId moves
// on such a boot, the pair (BootID, SinceBoot) never claims the same boot with a tick count that started
// again from zero. The value can't change while Windows runs, so it is read once.
//
// Fallback: when the value is missing or can't be read, BootID is "" ("unknown"). The engine then takes
// the Windows clock as it is after a restart of Study Guard, exactly as version 1.0 did. No other fallback
// is used on purpose: anything derived from the clock (boot time = now - uptime) moves when the clock is
// changed, which is the very thing the boot anchor guards against.
func BootID() string {
	bootOnce.Do(func() {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters`, registry.QUERY_VALUE)
		if err != nil {
			return
		}
		defer k.Close()
		v, _, err := k.GetIntegerValue("BootId")
		if err != nil {
			return
		}
		bootID = "bootid:" + strconv.FormatUint(v, 10)
	})
	return bootID
}

// SinceBoot is the time since Windows started, including time asleep or hibernated (GetTickCount64).
func SinceBoot() time.Duration { return time.Duration(TickMs()) * time.Millisecond }
