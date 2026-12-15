//go:build windows

package win

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// QuitEventName is the event the installer (or anything run by an administrator) can set to ask the
// Study Guard of one session to save, give back muted sound and exit.
func QuitEventName(sid uint32) string { return fmt.Sprintf(`Global\StudyGuardQuit-%d`, sid) }

// WatchQuit creates the named quit event and calls f once, on its own goroutine, when it is set.
// Only SYSTEM, administrators and this account may set it, so another account can't stop this one.
func WatchQuit(name string, f func()) error {
	sddl := "D:(A;;GA;;;SY)(A;;GA;;;BA)"
	if tu, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		sddl += "(A;;GA;;;" + tu.User.Sid.String() + ")"
	}
	var sa *windows.SecurityAttributes
	if sd, err := windows.SecurityDescriptorFromString(sddl); err == nil {
		sa = &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
	}
	h, err := windows.CreateEvent(sa, 1 /*manual reset*/, 0, windows.StringToUTF16Ptr(name))
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	if h == 0 {
		return fmt.Errorf("CreateEvent %s failed", name)
	}
	windows.ResetEvent(h) // a set left over from before this run doesn't count
	go func() {
		ev, err := windows.WaitForSingleObject(h, windows.INFINITE)
		if err == nil && ev == windows.WAIT_OBJECT_0 {
			f()
		}
	}()
	return nil
}
