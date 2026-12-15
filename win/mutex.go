//go:build windows

package win

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Mutex is a named Windows mutex. Lock and Unlock must be called from the same locked OS thread.
type Mutex struct {
	h windows.Handle
}

// NewMutex opens or creates a named mutex that every account on this laptop can use.
func NewMutex(name string) (*Mutex, error) {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;WD)") // everyone: full access
	var sa *windows.SecurityAttributes
	if err == nil {
		sa = &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
	}
	h, err := windows.CreateMutex(sa, false, windows.StringToUTF16Ptr(name))
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return nil, err
	}
	return &Mutex{h: h}, nil
}

// TryLock takes the mutex without waiting. An abandoned mutex (its owner crashed) counts as taken.
func (m *Mutex) TryLock() bool {
	ev, err := windows.WaitForSingleObject(m.h, 0)
	if err != nil {
		return false
	}
	return ev == windows.WAIT_OBJECT_0 || ev == 0x80 /*WAIT_ABANDONED*/
}

// Unlock releases it.
func (m *Mutex) Unlock() { windows.ReleaseMutex(m.h) }

// Exists tells whether a mutex of that name exists (someone holds it open).
func MutexExists(name string) bool {
	const synchronize = 0x00100000
	h, err := windows.OpenMutex(synchronize, false, windows.StringToUTF16Ptr(name))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// SingleInstance creates a named mutex and keeps it open for the life of the program.
// It returns false when one of that name already exists, which means the program is already running.
func SingleInstance(name string) bool {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;WD)")
	var sa *windows.SecurityAttributes
	if err == nil {
		sa = &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
	}
	_, err = windows.CreateMutex(sa, false, windows.StringToUTF16Ptr(name))
	return err == nil
}
