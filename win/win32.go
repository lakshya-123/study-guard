//go:build windows

// Package win holds the Windows-only parts: the window in front, input, sound, tray, overlays.
package win

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")

	pGetForegroundWindow         = user32.NewProc("GetForegroundWindow")
	pGetWindowTextW              = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW        = user32.NewProc("GetWindowTextLengthW")
	pGetWindowThreadProcessId    = user32.NewProc("GetWindowThreadProcessId")
	pEnumChildWindows            = user32.NewProc("EnumChildWindows")
	pGetLastInputInfo            = user32.NewProc("GetLastInputInfo")
	pOpenInputDesktop            = user32.NewProc("OpenInputDesktop")
	pCloseDesktop                = user32.NewProc("CloseDesktop")
	pGetUserObjectInformationW   = user32.NewProc("GetUserObjectInformationW")
	pShowWindow                  = user32.NewProc("ShowWindow")
	pIsWindow                    = user32.NewProc("IsWindow")
	pIsIconic                    = user32.NewProc("IsIconic")
	pGetClassNameW               = user32.NewProc("GetClassNameW")
	pRegisterClassExW            = user32.NewProc("RegisterClassExW")
	pCreateWindowExW             = user32.NewProc("CreateWindowExW")
	pDefWindowProcW              = user32.NewProc("DefWindowProcW")
	pDestroyWindow               = user32.NewProc("DestroyWindow")
	pGetMessageW                 = user32.NewProc("GetMessageW")
	pTranslateMessage            = user32.NewProc("TranslateMessage")
	pDispatchMessageW            = user32.NewProc("DispatchMessageW")
	pPostMessageW                = user32.NewProc("PostMessageW")
	pPostQuitMessage             = user32.NewProc("PostQuitMessage")
	pLoadCursorW                 = user32.NewProc("LoadCursorW")
	pCreatePopupMenu             = user32.NewProc("CreatePopupMenu")
	pAppendMenuW                 = user32.NewProc("AppendMenuW")
	pTrackPopupMenu              = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                 = user32.NewProc("DestroyMenu")
	pSetMenuDefaultItem          = user32.NewProc("SetMenuDefaultItem")
	pGetCursorPos                = user32.NewProc("GetCursorPos")
	pSetForegroundWindow         = user32.NewProc("SetForegroundWindow")
	pSetWindowPos                = user32.NewProc("SetWindowPos")
	pGetSystemMetrics            = user32.NewProc("GetSystemMetrics")
	pBeginPaint                  = user32.NewProc("BeginPaint")
	pEndPaint                    = user32.NewProc("EndPaint")
	pGetClientRect               = user32.NewProc("GetClientRect")
	pFillRect                    = user32.NewProc("FillRect")
	pDrawTextW                   = user32.NewProc("DrawTextW")
	pInvalidateRect              = user32.NewProc("InvalidateRect")
	pSetTimer                    = user32.NewProc("SetTimer")
	pKillTimer                   = user32.NewProc("KillTimer")
	pSendMessageW                = user32.NewProc("SendMessageW")
	pSetWindowTextW              = user32.NewProc("SetWindowTextW")
	pEnableWindow                = user32.NewProc("EnableWindow")
	pMonitorFromWindow           = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW             = user32.NewProc("GetMonitorInfoW")
	pRegisterWindowMessageW      = user32.NewProc("RegisterWindowMessageW")
	pLookupIconIdFromDirectoryEx = user32.NewProc("LookupIconIdFromDirectoryEx")
	pCreateIconFromResourceEx    = user32.NewProc("CreateIconFromResourceEx")
	pMessageBoxW                 = user32.NewProc("MessageBoxW")
	pSetFocus                    = user32.NewProc("SetFocus")
	pGetDlgCtrlID                = user32.NewProc("GetDlgCtrlID")
	pSetProcessDPIAware          = user32.NewProc("SetProcessDPIAware")
	pGetWindowLongPtrW           = user32.NewProc("GetWindowLongPtrW")
	pFlashWindow                 = user32.NewProc("FlashWindow")
	pIsWindowVisible             = user32.NewProc("IsWindowVisible")
	pGetAncestor                 = user32.NewProc("GetAncestor")
	pIsDialogMessageW            = user32.NewProc("IsDialogMessageW")
	pGetFocus                    = user32.NewProc("GetFocus")
	pGetDC                       = user32.NewProc("GetDC")
	pReleaseDC                   = user32.NewProc("ReleaseDC")
	pGetDpiForSystem             = user32.NewProc("GetDpiForSystem")
	pGetDpiForWindow             = user32.NewProc("GetDpiForWindow")
	pSetProcessDpiAwarenessCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	pAdjustWindowRectEx          = user32.NewProc("AdjustWindowRectEx")
	pAdjustWindowRectExForDpi    = user32.NewProc("AdjustWindowRectExForDpi")
	pGetWindowRect               = user32.NewProc("GetWindowRect")
	pUpdateWindow                = user32.NewProc("UpdateWindow")
	pTrackMouseEvent             = user32.NewProc("TrackMouseEvent")
	pCallWindowProcW             = user32.NewProc("CallWindowProcW")
	pSetWindowLongPtrW           = user32.NewProc("SetWindowLongPtrW")
	pHideCaret                   = user32.NewProc("HideCaret")
	pShowCaret                   = user32.NewProc("ShowCaret")

	pGetTickCount64               = kernel32.NewProc("GetTickCount64")
	pGetTickCount                 = kernel32.NewProc("GetTickCount")
	pQueryFullProcessImageNameW   = kernel32.NewProc("QueryFullProcessImageNameW")
	pWTSGetActiveConsoleSessionId = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	pProcessIdToSessionId         = kernel32.NewProc("ProcessIdToSessionId")
	pGetModuleHandleW             = kernel32.NewProc("GetModuleHandleW")

	pShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW    = shell32.NewProc("ShellExecuteW")

	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject     = gdi32.NewProc("DeleteObject")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetBkMode        = gdi32.NewProc("SetBkMode")
	pCreateFontW      = gdi32.NewProc("CreateFontW")
	pSelectObject     = gdi32.NewProc("SelectObject")
	pGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	pCreateCompatDC   = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	pDeleteDC         = gdi32.NewProc("DeleteDC")
	pBitBlt           = gdi32.NewProc("BitBlt")
	pGdiFlush         = gdi32.NewProc("GdiFlush")
	pSetBkColor       = gdi32.NewProc("SetBkColor")
	pGetTextExtent    = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextFaceW     = gdi32.NewProc("GetTextFaceW")

	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	pGetDpiForMonitor      = shcore.NewProc("GetDpiForMonitor")

	pWTSRegisterSessionNotification = wtsapi32.NewProc("WTSRegisterSessionNotification")

	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
)

func u16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("?")
	}
	return p
}

func call(p *windows.LazyProc, a ...uintptr) uintptr {
	if p.Find() != nil {
		return 0
	}
	r, _, _ := p.Call(a...)
	return r
}

// TickMs is milliseconds since Windows started, including time asleep. It never jumps when the clock is changed.
func TickMs() uint64 { return uint64(call(pGetTickCount64)) }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
}

const (
	wmDestroy          = 0x0002
	wmQueryEndSession  = 0x0011
	wmEndSession       = 0x0016
	wmNull             = 0x0000
	wmClose            = 0x0010
	wmPaint            = 0x000F
	wmCommand          = 0x0111
	wmTimer            = 0x0113
	wmUser             = 0x0400
	wmApp              = 0x8000
	wmLButtonUp        = 0x0202
	wmRButtonUp        = 0x0205
	wmContextMenu      = 0x007B
	wmPowerBroadcast   = 0x0218
	wmWtsSessionChange = 0x02B1
	wmSetFont          = 0x0030
	wmGetText          = 0x000D
	wmGetTextLength    = 0x000E
	wmKeyDown          = 0x0100
	wmCtlColorStatic   = 0x0138
	wmCtlColorEdit     = 0x0133
	wmDrawItem         = 0x002B
	wmEraseBkgnd       = 0x0014
	wmDpiChanged       = 0x02E0
	wmMouseMove        = 0x0200
	wmMouseLeave       = 0x02A3
	wmLButtonDown      = 0x0201
	wmNcCalcSize       = 0x0083
	wmNcHitTest        = 0x0084

	swHide     = 0
	swShow     = 5
	swMinimize = 6
	swShowNA   = 8
	swRestore  = 9
	swForceMin = 11

	wsOverlapped   = 0x00000000
	wsPopup        = 0x80000000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsBorder       = 0x00800000
	wsTabStop      = 0x00010000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsExAppWindow  = 0x00040000
	wsClipChildren = 0x02000000

	bsPushButton    = 0x0
	bsDefPushButton = 0x1
	bsOwnerDraw     = 0xB
	esAutoHScroll   = 0x80
	ssCenter        = 0x1

	hwndTopmost     = ^uintptr(0) // -1
	swpNoSize       = 0x1
	swpNoMove       = 0x2
	swpShowWindow   = 0x40
	swpNoActivate   = 0x10
	swpNoZOrder     = 0x4
	swpFrameChanged = 0x20

	dtCenter     = 0x1
	dtVCenter    = 0x4
	dtWordBreak  = 0x10
	dtSingleLine = 0x20
	dtNoPrefix   = 0x800
	dtCalcRect   = 0x400
	dtEndEllips  = 0x8000

	vkReturn = 0x0D
	vkEscape = 0x1B
	vkTab    = 0x09

	pbtResumeAutomatic = 0x12
	pbtResumeSuspend   = 0x7
	pbtSuspend         = 0x4
)

// MessageBox shows a plain Windows message.
func MessageBox(title, text string, flags uint32) int {
	return int(call(pMessageBoxW, 0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), uintptr(flags)))
}

// MB flags.
const (
	MBOK          = 0x0
	MBYesNo       = 0x4
	MBIconWarning = 0x30
	MBIconInfo    = 0x40
	MBTopmost     = 0x40000
	IDYes         = 6
)

// Open opens a file or address with its usual program.
func Open(target string) {
	call(pShellExecuteW, 0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), 0, 0, swShow)
}

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

var _ = syscall.Errno(0)
