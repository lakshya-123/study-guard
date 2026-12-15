//go:build windows

package win

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Sound sessions on the default speakers, read through Windows' audio session API (WASAPI).

type guid = windows.GUID

var (
	clsidMMDeviceEnumerator   = guid{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator    = guid{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioSessionManager2  = guid{Data1: 0x77AA99A0, Data2: 0x1BD6, Data3: 0x484F, Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidIAudioSessionControl2  = guid{Data1: 0xBFB7FF88, Data2: 0x7239, Data3: 0x4FC9, Data4: [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D}}
	iidISimpleAudioVolume     = guid{Data1: 0x87CE5498, Data2: 0x68D6, Data3: 0x44E5, Data4: [8]byte{0x92, 0x15, 0x6D, 0xA4, 0x7E, 0xF8, 0x83, 0xD8}}
	iidIAudioMeterInformation = guid{Data1: 0xC02216F6, Data2: 0x8C67, Data3: 0x4B5B, Data4: [8]byte{0x9D, 0x00, 0xD0, 0x08, 0xE7, 0x3E, 0x00, 0x64}}
)

const clsctxAll = 0x17

type comObj struct{ vtbl *[64]uintptr }

func (o *comObj) call(i int, a ...uintptr) uintptr {
	args := append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)
	r, _, _ := syscall.SyscallN(o.vtbl[i], args...)
	return r
}
func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}
func (o *comObj) qi(iid *guid) *comObj {
	var p *comObj
	if o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p))) != 0 {
		return nil
	}
	return p
}

// AudioSession is a program making sound now.
type AudioSession struct {
	Key  string
	Pid  uint32
	Exe  string
	Path string // full program path, "" when Windows won't say
}

// Audio polls sound sessions on its own thread.
type Audio struct {
	mu        sync.Mutex
	current   []AudioSession
	loud      map[string]time.Time // last time each session's meter showed sound
	reqs      chan muteReq
	syncs     chan chan struct{}
	unmuteExe map[string]time.Time // program file names (lower case) to unmute, until the time given
	exeDone   map[string]bool      // sessions already unmuted by program name
	ok        bool
}

type muteReq struct {
	key  string
	mute bool
}

// StartAudio starts the polling thread. If anything in Windows' audio API fails, it reports no sessions.
func StartAudio() *Audio {
	a := &Audio{loud: map[string]time.Time{}, reqs: make(chan muteReq, 64), syncs: make(chan chan struct{}, 4),
		unmuteExe: map[string]time.Time{}, exeDone: map[string]bool{}}
	go func() {
		// If Windows' sound system fails (a driver change, a crash), start over after a pause.
		for {
			a.loop()
			time.Sleep(10 * time.Second)
		}
	}()
	return a
}

// Sessions returns programs that made sound in the last 3 seconds.
func (a *Audio) Sessions() []AudioSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AudioSession(nil), a.current...)
}

// SetMute mutes or unmutes one session by its key.
func (a *Audio) SetMute(key string, mute bool) {
	select {
	case a.reqs <- muteReq{key, mute}:
	default:
	}
}

// UnmuteProgram unmutes, once, each muted sound session of a program (by its lower-case file name) seen in
// the next two minutes. It is for sessions a previous run of Study Guard muted and never gave back.
func (a *Audio) UnmuteProgram(exe string) {
	if exe == "" {
		return
	}
	a.mu.Lock()
	a.unmuteExe[exe] = time.Now().Add(2 * time.Minute)
	a.mu.Unlock()
}

// Sync waits until the mute changes asked for so far have been applied, or until timeout.
func (a *Audio) Sync(timeout time.Duration) bool {
	done := make(chan struct{})
	select {
	case a.syncs <- done:
	default:
		return false
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (a *Audio) loop() {
	runtime.LockOSThread()
	defer func() {
		if r := recover(); r != nil {
			a.mu.Lock()
			a.current = nil
			a.mu.Unlock()
		}
	}()
	call(pCoInitializeEx, 0, 0) // multithreaded
	var en *comObj
	if call(pCoCreateInstance, uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll, uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&en))) != 0 || en == nil {
		return
	}
	tick := time.NewTicker(1 * time.Second)
	defer tick.Stop()
	pending := map[string]bool{}
	for {
		var done chan struct{}
		select {
		case r := <-a.reqs:
			pending[r.key] = r.mute
			continue
		case done = <-a.syncs:
		case <-tick.C:
		}
		// drain queued mute requests
		for {
			select {
			case r := <-a.reqs:
				pending[r.key] = r.mute
				continue
			default:
			}
			break
		}
		list := a.poll(en, pending)
		a.mu.Lock()
		a.current = list
		a.mu.Unlock()
		if done != nil {
			close(done)
		}
	}
}

func (a *Audio) poll(en *comObj, pending map[string]bool) (out []AudioSession) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
		}
	}()
	var dev *comObj
	if en.call(4, 0 /*eRender*/, 1 /*eMultimedia*/, uintptr(unsafe.Pointer(&dev))) != 0 || dev == nil {
		return nil
	}
	defer dev.release()
	var mgr *comObj
	if dev.call(3, uintptr(unsafe.Pointer(&iidIAudioSessionManager2)), clsctxAll, 0, uintptr(unsafe.Pointer(&mgr))) != 0 || mgr == nil {
		return nil
	}
	defer mgr.release()
	var list *comObj
	if mgr.call(5, uintptr(unsafe.Pointer(&list))) != 0 || list == nil {
		return nil
	}
	defer list.release()
	var n int32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	now := time.Now()
	self := windows.GetCurrentProcessId()
	a.mu.Lock()
	byExe := map[string]bool{}
	for k, until := range a.unmuteExe {
		if now.After(until) {
			delete(a.unmuteExe, k)
		} else {
			byExe[k] = true
		}
	}
	a.mu.Unlock()
	for i := int32(0); i < n && i < 200; i++ {
		var ctl *comObj
		if list.call(4, uintptr(i), uintptr(unsafe.Pointer(&ctl))) != 0 || ctl == nil {
			continue
		}
		func() {
			defer ctl.release()
			c2 := ctl.qi(&iidIAudioSessionControl2)
			if c2 == nil {
				return
			}
			defer c2.release()
			if c2.call(15) == 0 { // S_OK means system sounds
				return
			}
			var pid uint32
			c2.call(14, uintptr(unsafe.Pointer(&pid)))
			if pid == 0 || pid == self {
				return
			}
			var idp *uint16
			if c2.call(13, uintptr(unsafe.Pointer(&idp))) != 0 || idp == nil {
				return
			}
			key := windows.UTF16PtrToString(idp)
			call(pCoTaskMemFree, uintptr(unsafe.Pointer(idp)))
			if m, ok := pending[key]; ok {
				if vol := ctl.qi(&iidISimpleAudioVolume); vol != nil {
					b := uintptr(0)
					if m {
						b = 1
					}
					vol.call(5, b, 0)
					vol.release()
				}
				delete(pending, key)
			}
			if len(byExe) > 0 && !a.exeDone[key] && byExe[ExeOf(pid)] {
				if vol := ctl.qi(&iidISimpleAudioVolume); vol != nil {
					m := int32(0)
					vol.call(6, uintptr(unsafe.Pointer(&m)))
					if m != 0 {
						vol.call(5, 0, 0)
					}
					vol.release()
				}
				a.exeDone[key] = true
			}
			var state int32
			ctl.call(3, uintptr(unsafe.Pointer(&state)))
			if state != 1 { // AudioSessionStateActive
				return
			}
			peak := float32(0)
			if met := ctl.qi(&iidIAudioMeterInformation); met != nil {
				met.call(3, uintptr(unsafe.Pointer(&peak)))
				met.release()
			}
			muted := int32(0)
			if vol := ctl.qi(&iidISimpleAudioVolume); vol != nil {
				vol.call(6, uintptr(unsafe.Pointer(&muted)))
				vol.release()
			}
			if peak > 0.001 && muted == 0 {
				a.loud[key] = now
			}
			if t, ok := a.loud[key]; ok && now.Sub(t) < 3*time.Second {
				p := ImagePath(pid)
				out = append(out, AudioSession{Key: key, Pid: pid, Exe: ExeName(p), Path: p})
			}
		}()
	}
	for k, t := range a.loud {
		if now.Sub(t) > time.Minute {
			delete(a.loud, k)
		}
	}
	// keys we were asked to change that weren't seen stay pending for a minute at most
	if len(byExe) == 0 && len(a.exeDone) > 0 {
		a.exeDone = map[string]bool{}
	}
	if len(pending) > 100 {
		for k := range pending {
			delete(pending, k)
		}
	}
	return out
}
