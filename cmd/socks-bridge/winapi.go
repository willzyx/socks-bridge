//go:build windows

package main

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")

	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procPowerRegister    = powrprof.NewProc("PowerRegisterSuspendResumeNotification")

	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procSetTimer         = user32.NewProc("SetTimer")
	procLoadImage        = user32.NewProc("LoadImageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
)

const (
	wmDestroy = 0x2
	wmClose   = 0x10
	wmTimer   = 0x113

	// Icon numbers in winres.json.
	iconResource    = 1
	iconOffResource = 2

	// Icon sizes for loadIcon: SM_CXICON and SM_CXSMICON.
	bigIcon   = 11
	smallIcon = 49
)

// wndClassEx — WNDCLASSEXW.
type wndClassEx struct {
	size, style          uint32
	proc                 uintptr
	classExtra, winExtra int32
	instance             windows.Handle
	icon, cursor, brush  uintptr
	menu, name           *uint16
	smallIcon            uintptr
}

func registerClass(class wndClassEx) error {
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return err
	}
	return nil
}

// message — MSG.
type message struct {
	window         uintptr
	id             uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

// messageLoop dispatches messages to the thread's windows until PostQuitMessage, except those handled by taken.
func messageLoop(taken func(*message) bool) error {
	var msg message
	for {
		r, _, err := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(r) {
		case 0:
			return nil
		case -1:
			return err
		}
		if taken != nil && taken(&msg) {
			continue
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func loadIcon(module windows.Handle, id, size uintptr) uintptr {
	const imageIcon = 1
	w, _, _ := procGetSystemMetrics.Call(size)
	h, _, _ := procGetSystemMetrics.Call(size + 1) // in the Windows list height follows width
	icon, _, _ := procLoadImage.Call(uintptr(module), id, imageIcon, w, h, 0)
	return icon
}

// watchPower calls suspend before sleep and resume after it. Windows waits until suspend returns,
// but no longer than a couple of seconds. The sleep events the service itself receives give no such delay:
// the svc library replies to Windows before we have time to do anything.
func watchPower(suspend, resume func()) error {
	const (
		deviceNotifyCallback = 2
		suspending           = 0x4  // PBT_APMSUSPEND
		resumed              = 0x12 // PBT_APMRESUMEAUTOMATIC
	)
	// DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS
	params := struct{ callback, context uintptr }{callback: windows.NewCallback(func(_, event, _ uintptr) uintptr {
		switch uint32(event) {
		case suspending:
			suspend()
		case resumed:
			resume()
		}
		return 0
	})}
	var handle uintptr
	code, _, _ := procPowerRegister.Call(deviceNotifyCallback, uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&handle)))
	if code != 0 {
		return windows.Errno(code)
	}
	return nil
}

func showError(err error) {
	text, textErr := windows.UTF16PtrFromString("Не получилось: " + err.Error() +
		".\n\nПришлите фотографию этого окна тому, кто дал вам программу.")
	title, titleErr := windows.UTF16PtrFromString(appTitle)
	if textErr == nil && titleErr == nil {
		windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
	}
}

// copyText puts text on the clipboard.
func copyText(text string) error {
	const (
		unicodeText = 13 // CF_UNICODETEXT
		moveable    = 2  // GMEM_MOVEABLE
	)
	data, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	// The clipboard is tied to the thread that opened it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for try := 0; ; try++ {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			break
		}
		if try == 10 {
			return err
		}
		time.Sleep(50 * time.Millisecond) // held by another program
	}
	defer procCloseClipboard.Call()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return err
	}
	size := uintptr(len(data)) * unsafe.Sizeof(data[0])
	mem, _, err := procGlobalAlloc.Call(moveable, size)
	if mem == 0 {
		return err
	}
	ptr, _, err := procGlobalLock.Call(mem)
	if ptr == 0 {
		procGlobalFree.Call(mem)
		return err
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), size)
	procGlobalUnlock.Call(mem)
	// On success the memory belongs to Windows.
	if r, _, err := procSetClipboardData.Call(unicodeText, mem); r == 0 {
		procGlobalFree.Call(mem)
		return err
	}
	return nil
}
