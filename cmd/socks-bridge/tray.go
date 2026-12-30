//go:build windows

package main

import (
	"errors"
	"os/exec"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	trayPeriod = 2 * time.Second
	trayName   = serviceName + "Tray"
)

var (
	procRegisterWindowMessage    = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenu               = user32.NewProc("AppendMenuW")
	procSetMenuDefaultItem       = user32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procShellNotifyIcon          = shell32.NewProc("Shell_NotifyIconW")
)

// notifyIconData — NOTIFYICONDATAW.
type notifyIconData struct {
	size             uint32
	window           uintptr
	id               uint32
	flags            uint32
	message          uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloonIcon      uintptr
}

// tray is the icon next to the clock. The service cannot show it itself, so Windows starts
// a separate process for it when each user signs in.
type tray struct {
	monitor        monitor
	exe            string
	window         uintptr
	on, off        uintptr // icons: connected and not
	taskbarCreated uint32

	data   notifyIconData
	shown  bool
	opened time.Time
}

func runTray() error {
	name, err := windows.UTF16PtrFromString(trayName)
	if err != nil {
		return err
	}
	// The mutex is separate in each Windows session, and each session needs only one icon.
	mutex, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return windows.CloseHandle(mutex)
	}
	if err != nil {
		return err
	}
	p, err := findPaths()
	if err != nil {
		return err
	}
	t := &tray{monitor: monitor{path: p.status}, exe: p.exe}
	defer windows.CloseHandle(mutex)
	return t.run(name)
}

func (t *tray) run(name *uint16) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var self windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &self); err != nil {
		return err
	}
	t.on, t.off = loadIcon(self, iconResource, smallIcon), loadIcon(self, iconOffResource, smallIcon)
	created, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		return err
	}
	r, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(created)))
	t.taskbarCreated = uint32(r)

	if err := registerClass(wndClassEx{proc: windows.NewCallback(t.handle), instance: self, name: name}); err != nil {
		return err
	}
	// The window is invisible but ordinary: Windows does not tell message-only windows that Explorer has restarted.
	t.window, _, err = procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		0, 0, 0, 0, 0, 0, 0, uintptr(self), 0)
	if t.window == 0 {
		return err
	}
	const (
		withMessage = 0x1 // NIF_MESSAGE
		withIcon    = 0x2
		withTip     = 0x4
	)
	t.data = notifyIconData{window: t.window, id: 1, flags: withMessage | withIcon | withTip, message: wmTray}
	t.data.size = uint32(unsafe.Sizeof(t.data))
	t.refresh()
	procSetTimer.Call(t.window, 1, uintptr(trayPeriod.Milliseconds()), 0)
	return messageLoop(nil)
}

const (
	wmLeftButton  = 0x202 // button released
	wmRightButton = 0x205
	wmTray        = 0x8000 + 1 // how Windows tells us about actions on the icon

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
)

// handle receives Windows messages for the invisible window.
func (t *tray) handle(hwnd, message, wParam, lParam uintptr) uintptr {
	switch uint32(message) {
	case wmTimer:
		t.refresh()
	case t.taskbarCreated: // Explorer restarted, and all icons are gone
		t.shown = false
		t.refresh()
	case wmTray:
		switch uint32(lParam) {
		case wmLeftButton:
			t.open()
		case wmRightButton:
			t.menu()
		}
	case wmDestroy:
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&t.data)))
		procPostQuitMessage.Call(0)
	default:
		r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	return 0
}

func (t *tray) refresh() {
	if installed, _, err := serviceState(); err == nil && !installed {
		procDestroyWindow.Call(t.window)
		return
	}
	v := t.monitor.view()
	tip, icon := appTitle+"\n"+v.Title, t.off
	if v.Ready() {
		tip, icon = tip+"\nОткрыто соединений: "+v.Open+"\nПередано: "+v.Traffic, t.on
	}
	data := t.data
	data.icon, data.tip = icon, [128]uint16{}
	if text, err := windows.UTF16FromString(tip); err == nil {
		copy(data.tip[:len(data.tip)-1], text)
	}
	if t.shown && data == t.data {
		return
	}
	t.data = data
	action := uintptr(nimAdd)
	if t.shown {
		action = nimModify
	}
	// Right after sign-in the taskbar may not exist yet, then try again next time.
	r, _, _ := procShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&t.data)))
	t.shown = r != 0
}

func (t *tray) open() {
	if time.Since(t.opened) < time.Second { // double click
		return
	}
	t.opened = time.Now()
	// The click gave us the right to come to the foreground, but the window will be shown by another process.
	const anyProcess = 0xFFFFFFFF
	procAllowSetForegroundWindow.Call(anyProcess)
	launch(t.exe)
}

func (t *tray) menu() {
	const (
		itemOpen = iota + 1
		itemCopy
		itemHide

		separator   = 0x800
		returnItem  = 0x100 // TPM_RETURNCMD
		rightButton = 0x2
		aboveCursor = 0x20
	)
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	add := func(id uintptr, text string) {
		if p, err := windows.UTF16PtrFromString(text); err == nil {
			procAppendMenu.Call(menu, 0, id, uintptr(unsafe.Pointer(p)))
		}
	}
	add(itemOpen, "Открыть")
	add(itemCopy, "Скопировать адрес")
	procAppendMenu.Call(menu, separator, 0, 0)
	add(itemHide, "Убрать значок")
	procSetMenuDefaultItem.Call(menu, itemOpen, 0)

	var cursor struct{ x, y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	// Otherwise the menu will not close when clicking outside it.
	procSetForegroundWindow.Call(t.window)
	item, _, _ := procTrackPopupMenu.Call(menu, returnItem|rightButton|aboveCursor,
		uintptr(cursor.x), uintptr(cursor.y), 0, t.window, 0)
	switch item {
	case itemOpen:
		t.open()
	case itemCopy:
		copyText(t.monitor.last.Address)
	case itemHide:
		procDestroyWindow.Call(t.window)
	}
}

// launch starts a program and does not wait for it.
func launch(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
