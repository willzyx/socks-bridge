//go:build windows

package main

import (
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"socks-bridge/internal/status"
)

const (
	windowClass   = serviceName + "Window"
	refreshPeriod = time.Second
	copiedPeriod  = 2 * time.Second // how long the button says the address is copied
)

var (
	procSendMessage         = user32.NewProc("SendMessageW")
	procPostMessage         = user32.NewProc("PostMessageW")
	procFindWindowEx        = user32.NewProc("FindWindowExW")
	procIsIconic            = user32.NewProc("IsIconic")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procSetWindowText       = user32.NewProc("SetWindowTextW")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	procWindowFromPoint     = user32.NewProc("WindowFromPoint")
	procIsDialogMessage     = user32.NewProc("IsDialogMessageW")
	procGetFocus            = user32.NewProc("GetFocus")
	procSetFocus            = user32.NewProc("SetFocus")
	procKillTimer           = user32.NewProc("KillTimer")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procRedrawWindow        = user32.NewProc("RedrawWindow")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procLoadCursor          = user32.NewProc("LoadCursorW")

	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
)

// content is what the window shows.
type content struct {
	status.View
	Address string
	Copied  bool // the address is already on the clipboard
}

// Window items. These are ordinary Windows labels and buttons, so the keyboard and screen readers work.
const (
	titleItem = iota
	textItem
	openLabel
	openValue
	trafficLabel
	trafficValue
	addressLabel
	addressStart // the whole address does not fit on one line
	addressEnd
	hintItem
	footerItem
	copyButton
	detailsButton
	detailsItem
	itemCount

	firstID = 100 // Windows uses numbers 1 and 2 for Enter and Esc
)

const (
	fontTitle = iota
	fontText
	fontCode
	fontButton
	fontSmall
	fontCount
)

// Sizes here and in layout are given for 100% scale.
var fontSizes = [fontCount]struct {
	size   int32
	weight uintptr
	face   string
}{
	fontTitle:  {20, 600, "Segoe UI Semibold"},
	fontText:   {13, 400, "Segoe UI"},
	fontCode:   {16, 400, "Consolas"},
	fontButton: {14, 600, "Segoe UI Semibold"},
	fontSmall:  {12, 400, "Segoe UI"},
}

var itemStyles = [itemCount]struct {
	font   int
	dim    bool // muted color
	onBack bool // lies on the window background, not on a card
	button bool
}{
	titleItem:     {font: fontTitle},
	textItem:      {font: fontText, dim: true},
	openLabel:     {font: fontText, dim: true},
	openValue:     {font: fontTitle},
	trafficLabel:  {font: fontText, dim: true},
	trafficValue:  {font: fontTitle},
	addressLabel:  {font: fontText, dim: true},
	addressStart:  {font: fontCode},
	addressEnd:    {font: fontCode},
	hintItem:      {font: fontText, dim: true},
	footerItem:    {font: fontSmall, dim: true, onBack: true},
	copyButton:    {font: fontButton, button: true},
	detailsButton: {font: fontSmall, onBack: true, button: true},
	detailsItem:   {font: fontSmall, dim: true, onBack: true},
}

// scene is where everything is placed. An empty rectangle means the item is not there now.
type scene struct {
	items    [itemCount]windows.Rect
	cards    [4]windows.Rect
	dot, bar windows.Rect
	height   int32
}

type window struct {
	source func() content
	copy   func() bool // copies the address

	shown    content
	expanded bool // details are expanded
	flash    bool // the address has just been copied

	hwnd   uintptr
	items  [itemCount]uintptr
	texts  [itemCount]string
	scene  scene
	dpi    int32
	fonts  [fontCount]uintptr
	focus  uintptr // where to return keyboard focus when the window becomes active again
	hover  uintptr // the button under the mouse
	moving bool    // the bar is running
	sizing bool    // we are resizing the window ourselves

	keyboard bool // the window is controlled from the keyboard, so the selected button needs an outline

	theme               theme
	backBrush, cardFill uintptr
}

// Window timers.
const (
	refreshTimer = iota + 1
	barTimer
	hoverTimer
	copiedTimer
)

// showWindow shows the window and updates it while it is open.
func showWindow(source func() content, copy func() bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := startDrawing(); err != nil {
		return err
	}
	w := &window{source: source, copy: copy, shown: source(), theme: currentTheme()}
	if err := w.create(); err != nil {
		return err
	}
	const show = 5
	procShowWindow.Call(w.hwnd, show)
	procSetForegroundWindow.Call(w.hwnd)
	procSetTimer.Call(w.hwnd, refreshTimer, uintptr(refreshPeriod.Milliseconds()), 0)
	return messageLoop(w.dialogKeys)
}

// dialogKeys hands Tab, Enter, Esc and the arrow keys to Windows: they work as in any dialog.
func (w *window) dialogKeys(msg *message) bool {
	const keyDown, tab, left, down = 0x100, 0x9, 0x25, 0x28
	if msg.id == keyDown && (msg.wParam == tab || msg.wParam >= left && msg.wParam <= down) {
		w.keyboard = true
	}
	r, _, _ := procIsDialogMessage.Call(w.hwnd, uintptr(unsafe.Pointer(msg)))
	return r != 0
}

func (w *window) create() error {
	const (
		caption      = 0xC00000 // WS_CAPTION
		systemMenu   = 0x80000
		minimizeBox  = 0x20000
		clipChildren = 0x2000000 // do not paint the window background over labels and buttons
		child        = 0x40000000
		tabStop      = 0x10000
		noPrefix     = 0x80   // SS_NOPREFIX
		likeEditBox  = 0x2000 // SS_EDITCONTROL, wraps lines the same way as measureText
		ownerDraw    = 0xB    // BS_OWNERDRAW
		anywhere     = 0x80000000
		arrow        = 32512
	)
	var self windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &self); err != nil {
		return err
	}
	class, err := windows.UTF16PtrFromString(windowClass)
	if err != nil {
		return err
	}
	title, err := windows.UTF16PtrFromString(appTitle)
	if err != nil {
		return err
	}
	cursor, _, _ := procLoadCursor.Call(0, arrow)
	err = registerClass(wndClassEx{
		proc: windows.NewCallback(w.handle), instance: self, name: class, cursor: cursor,
		icon: loadIcon(self, iconResource, bigIcon), smallIcon: loadIcon(self, iconResource, smallIcon),
	})
	if err != nil {
		return err
	}
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		caption|systemMenu|minimizeBox|clipChildren, anywhere, anywhere, windowWidth, windowWidth, 0, 0, uintptr(self), 0)
	if hwnd == 0 {
		return err
	}
	for item, style := range itemStyles {
		name, flags := "STATIC", uintptr(child|noPrefix|likeEditBox)
		if style.button {
			name, flags = "BUTTON", child|tabStop|ownerDraw
		}
		class, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		w.items[item], _, err = procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0,
			flags, 0, 0, 0, 0, hwnd, uintptr(firstID+item), uintptr(self), 0)
		if w.items[item] == 0 {
			return err
		}
	}
	// From here on handle works with a complete window.
	w.hwnd, w.focus = hwnd, w.items[copyButton]
	w.applyTheme()
	w.applyDPI(w.windowDPI())
	w.update()
	w.fit(true)
	return nil
}

const (
	wmSize          = 0x5
	wmActivate      = 0x6
	wmSetFocus      = 0x7
	wmPaint         = 0xF
	wmEraseBack     = 0x14
	wmColorChange   = 0x15
	wmSettingChange = 0x1A
	wmSetCursor     = 0x20
	wmDrawItem      = 0x2B
	wmSetFont       = 0x30
	wmCommand       = 0x111
	wmColorButton   = 0x135
	wmColorStatic   = 0x138
	wmDPIChanged    = 0x2E0
	dmGetDefaultID  = 0x400
)

// handle receives Windows messages.
func (w *window) handle(hwnd, message, wParam, lParam uintptr) uintptr {
	if w.hwnd != 0 { // while the window is being created, Windows responds
		if result, done := w.respond(uint32(message), wParam, lParam); done {
			return result
		}
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

func (w *window) respond(message uint32, wParam, lParam uintptr) (result uintptr, done bool) {
	switch message {
	case wmTimer:
		w.tick(wParam)
	case wmPaint:
		w.paint()
	case wmEraseBack:
		return 1, true // paint draws the background
	case wmDrawItem:
		w.drawButton(lParam)
		return 1, true
	case wmColorStatic, wmColorButton:
		return w.itemColors(wParam, lParam), true
	case wmCommand:
		const byEsc, second = 2, 5 // IDCANCEL and BN_DOUBLECLICKED
		switch id, event := wParam&0xFFFF, wParam>>16&0xFFFF; {
		case id == byEsc:
			procDestroyWindow.Call(w.hwnd)
		case event == 0 || event == second:
			w.click(int(id) - firstID)
		}
	case dmGetDefaultID: // Enter presses the selected button
		const hasID = 0x534B
		focus, _, _ := procGetFocus.Call()
		for item, hwnd := range w.items {
			if hwnd == focus && itemStyles[item].button {
				return hasID<<16 | uintptr(firstID+item), true
			}
		}
		return 0, true
	case wmActivate:
		if wParam&0xFFFF == 0 {
			if focus, _, _ := procGetFocus.Call(); focus != 0 && focus != w.hwnd {
				w.focus = focus
			}
		}
		return 0, false
	case wmSetFocus:
		w.restoreFocus()
	case wmSetCursor:
		w.setHover(wParam)
		return 0, false
	case wmSize:
		const restored = 0
		if wParam == restored { // a minimized window was not resized
			w.fit(false)
		}
	case wmSettingChange, wmColorChange:
		if t := currentTheme(); t != w.theme {
			w.theme = t
			w.applyTheme()
		}
		return 0, false
	case wmDPIChanged:
		var suggested windows.Rect
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&suggested)), lParam, unsafe.Sizeof(suggested))
		w.sizing = true
		w.move(w.hwnd, suggested, noZOrder|noActivate)
		w.sizing = false
		w.applyDPI(int32(wParam & 0xFFFF))
		w.update()
	case wmDestroy:
		procPostQuitMessage.Call(0)
	default:
		return 0, false
	}
	return 0, true
}

func (w *window) tick(timer uintptr) {
	switch timer {
	case refreshTimer:
		w.refresh()
	case barTimer:
		procInvalidateRect.Call(w.hwnd, uintptr(unsafe.Pointer(&w.scene.bar)), 0)
	case copiedTimer:
		procKillTimer.Call(w.hwnd, copiedTimer)
		w.flash = false
		w.update()
	case hoverTimer: // Windows itself will not tell that the mouse has left the window
		var cursor struct{ x, y int32 }
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
		under, _, _ := procWindowFromPoint.Call(uintptr(uint32(cursor.x)) | uintptr(uint32(cursor.y))<<32)
		w.setHover(under)
	}
}

func (w *window) click(item int) {
	switch item {
	case copyButton:
		if w.flash = w.copy(); w.flash {
			procSetTimer.Call(w.hwnd, copiedTimer, uintptr(copiedPeriod.Milliseconds()), 0)
		}
		w.shown = w.source()
	case detailsButton:
		w.expanded = !w.expanded
	default:
		return
	}
	w.update()
	procInvalidateRect.Call(w.items[item], 0, 0)
}

func (w *window) refresh() {
	if c := w.source(); c != w.shown {
		w.shown = c
		w.update()
	}
}

// update brings the window in line with w.shown.
func (w *window) update() {
	for item, text := range w.currentTexts() {
		if text == w.texts[item] {
			continue
		}
		if p, err := windows.UTF16PtrFromString(text); err == nil {
			w.texts[item] = text // before the call: the button is redrawn right inside it
			procSetWindowText.Call(w.items[item], uintptr(unsafe.Pointer(p)))
		}
	}
	w.arrange(w.layout())
	w.fit(false)
	procInvalidateRect.Call(w.hwnd, 0, 0)

	if busy := w.shown.Bar.Busy; busy != w.moving {
		w.moving = busy
		if busy {
			procSetTimer.Call(w.hwnd, barTimer, 30, 0)
		} else {
			procKillTimer.Call(w.hwnd, barTimer)
		}
	}
}

func (w *window) currentTexts() [itemCount]string {
	c := w.shown
	t := [itemCount]string{titleItem: c.Title, textItem: c.Text, detailsButton: "Подробности"}
	if w.expanded {
		t[detailsItem] = c.Details
	}
	// On failure the address does not work, and there is no need to send it to anyone.
	if c.Bar.Failed {
		return t
	}
	if c.Ready() {
		t[openLabel], t[openValue] = "Открыто соединений", c.Open
		t[trafficLabel], t[trafficValue] = "Передано", c.Traffic
	}
	t[addressLabel] = "Адрес этого компьютера"
	if c.Copied {
		t[addressLabel] += " скопирован"
	}
	half := (len(c.Address) + 1) / 2
	t[addressStart], t[addressEnd] = c.Address[:half], c.Address[half:]
	t[hintItem] = "Отправьте его тому, кто прислал вам программу."
	t[copyButton] = "Скопировать адрес"
	if w.flash {
		t[copyButton] = "Скопировано"
	}
	t[footerItem] = "Окно можно закрыть, на работу программы это не влияет."
	return t
}

const (
	windowWidth = 440 // without the window frame
	radius      = 8
)

// px converts a size from 100% scale to pixels of this screen.
func (w *window) px(n int32) int32 { return (n*w.dpi + 48) / 96 }

// layout places the items from top to bottom, skipping those without text.
func (w *window) layout() scene {
	dc, _, _ := procGetDC.Call(w.hwnd)
	defer procReleaseDC.Call(w.hwnd, dc)

	var s scene
	px := w.px
	font := func(item int) uintptr { return w.fonts[itemStyles[item].font] }
	height := func(item int, width int32) int32 {
		_, h := measureText(dc, font(item), w.texts[item], width)
		return h
	}
	put := func(item int, x, y, width int32) (bottom int32) {
		s.items[item] = box(x, y, width, height(item, width))
		return s.items[item].Bottom
	}
	margin, gap, pad := px(16), px(8), px(17)
	full := px(windowWidth) - 2*margin // card width
	left, inner := margin+pad, full-2*pad
	y := px(8)

	// Status: the circle, the title with the explanation next to it, the bar below them.
	dot, textLeft := px(40), left+px(54)
	textWidth := left + inner - textLeft
	texts := height(titleItem, textWidth) + height(textItem, textWidth)
	block := max(dot, texts)
	top := y + pad
	s.dot = box(left, top+(block-dot)/2, dot, dot)
	put(textItem, textLeft, put(titleItem, textLeft, top+(block-texts)/2, textWidth), textWidth)
	bottom := top + block
	if !w.shown.Ready() && !w.shown.Bar.Failed {
		s.bar = box(left, bottom+px(16), inner, px(4))
		bottom = s.bar.Bottom
	}
	s.cards[0] = box(margin, y, full, bottom+pad-y)
	y = s.cards[0].Bottom + gap

	if w.texts[openValue] != "" {
		half := (full - gap) / 2
		for i, x := range [2]int32{margin, margin + full - half} {
			label, value := openLabel+2*i, openValue+2*i
			bottom := put(value, x+pad, put(label, x+pad, y+px(12), half-2*pad), half-2*pad)
			s.cards[1+i] = box(x, y, half, bottom+px(12)-y)
		}
		y = s.cards[1].Bottom + gap
	}

	if w.texts[addressStart] != "" {
		bottom := put(addressLabel, left, y+pad, inner)
		bottom = put(addressStart, left, bottom+px(6), inner)
		bottom = put(addressEnd, left, bottom+px(3), inner)
		bottom = put(hintItem, left, bottom+px(8), inner)
		s.items[copyButton] = box(left, bottom+px(12), inner, px(34))
		s.cards[3] = box(margin, y, full, s.items[copyButton].Bottom+pad-y)
		y = s.cards[3].Bottom + gap
	}

	if w.texts[footerItem] != "" {
		y = put(footerItem, margin+px(2), y+px(4), full-px(4))
	}
	// The details button is wider than its text: it is easier to hit.
	textSize, _ := measureText(dc, font(detailsButton), w.texts[detailsButton], 0)
	s.items[detailsButton] = box(margin+px(2-detailsPad), y+px(2), textSize+px(2*detailsPad+chevronSpace), px(24))
	y = s.items[detailsButton].Bottom
	if w.texts[detailsItem] != "" {
		y = put(detailsItem, margin+px(2), y+px(2), full-px(4))
	}
	s.height = y + px(12)
	return s
}

const (
	detailsPad   = 6  // from the button edge to the text
	chevronSpace = 16 // room for the arrow to the right of it
)

const (
	noZOrder   = 0x4
	noActivate = 0x10
	showItem   = 0x40
	hideItem   = 0x80
	noCopyBits = 0x100
)

func (w *window) move(hwnd uintptr, r windows.Rect, flags uintptr) {
	procSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), flags)
}

// arrange moves the items to their new places.
func (w *window) arrange(s scene) {
	focus, _, _ := procGetFocus.Call()
	for item, place := range s.items {
		if place == w.scene.items[item] {
			continue
		}
		flags := uintptr(noZOrder | noActivate | noCopyBits | showItem)
		if place == (windows.Rect{}) {
			flags = noZOrder | noActivate | hideItem
		}
		w.move(w.items[item], place, flags)
	}
	w.scene = s
	if focus != 0 && focus == w.items[copyButton] {
		w.restoreFocus() // a hidden button does not give up keyboard focus by itself
	}
}

func (w *window) restoreFocus() {
	target := w.focus
	if target == w.items[copyButton] && w.scene.items[copyButton] == (windows.Rect{}) {
		target = w.items[detailsButton]
	}
	procSetFocus.Call(target)
}

// fit adjusts the window size to its content and keeps it within the screen.
func (w *window) fit(center bool) {
	if iconic, _, _ := procIsIconic.Call(w.hwnd); iconic != 0 || w.sizing {
		return
	}
	var outer, client windows.Rect
	procGetWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outer)))
	procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	width, height := w.px(windowWidth), w.scene.height
	if client.Right == width && client.Bottom == height && !center {
		return
	}
	width += outer.Right - outer.Left - client.Right
	height += outer.Bottom - outer.Top - client.Bottom

	const nearest = 2
	info := struct { // MONITORINFO
		size       uint32
		full, work windows.Rect
		flags      uint32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	monitor, _, _ := procMonitorFromWindow.Call(w.hwnd, nearest)
	x, y := outer.Left, outer.Top
	if r, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); r != 0 {
		if center {
			x = (info.work.Left + info.work.Right - width) / 2
			y = (info.work.Top + info.work.Bottom - height) / 2
		}
		y = max(min(y, info.work.Bottom-height), info.work.Top)
	}
	w.sizing = true
	w.move(w.hwnd, box(x, y, width, height), noZOrder|noActivate)
	w.sizing = false
}

func (w *window) windowDPI() int32 {
	if procGetDpiForWindow.Find() == nil { // available since Windows 10 1607
		if dpi, _, _ := procGetDpiForWindow.Call(w.hwnd); dpi != 0 {
			return int32(dpi)
		}
	}
	return 96
}

func (w *window) applyDPI(dpi int32) {
	w.dpi = dpi
	old := w.fonts
	for i, f := range fontSizes {
		w.fonts[i] = createFont(w.px(f.size), f.weight, f.face)
	}
	for item, style := range itemStyles {
		procSendMessage.Call(w.items[item], wmSetFont, w.fonts[style.font], 0)
	}
	for _, font := range old {
		procDeleteObject.Call(font)
	}
}

func (w *window) applyTheme() {
	procDeleteObject.Call(w.backBrush)
	procDeleteObject.Call(w.cardFill)
	w.backBrush, _, _ = procCreateSolidBrush.Call(w.theme.back.ref())
	w.cardFill, _, _ = procCreateSolidBrush.Call(w.theme.card.ref())
	w.theme.paintCaption(w.hwnd)
	const invalidate, erase, children = 0x1, 0x4, 0x80
	procRedrawWindow.Call(w.hwnd, 0, 0, invalidate|erase|children)
}

// itemColors tells Windows the colors of a label and returns the brush for its background.
func (w *window) itemColors(dc, hwnd uintptr) uintptr {
	ink, back, brush := w.theme.text, w.theme.card, w.cardFill
	for item, style := range itemStyles {
		if w.items[item] != hwnd {
			continue
		}
		if style.dim {
			ink = w.theme.dim
		}
		if style.onBack {
			back, brush = w.theme.back, w.backBrush
		}
	}
	procSetTextColor.Call(dc, ink.ref())
	procSetBkColor.Call(dc, back.ref())
	return brush
}

func (w *window) setHover(hwnd uintptr) {
	if hwnd != w.items[copyButton] && hwnd != w.items[detailsButton] {
		hwnd = 0
	}
	if hwnd == w.hover {
		return
	}
	for _, changed := range [2]uintptr{w.hover, hwnd} {
		if changed != 0 { // 0 is the whole screen
			procInvalidateRect.Call(changed, 0, 0)
		}
	}
	w.hover = hwnd
	if hwnd != 0 {
		procSetTimer.Call(w.hwnd, hoverTimer, 100, 0)
	} else {
		procKillTimer.Call(w.hwnd, hoverTimer)
	}
}

func (w *window) paint() {
	var ps struct { // PAINTSTRUCT
		dc                 uintptr
		erase              int32
		area               windows.Rect
		restore, incUpdate int32
		reserved           [32]byte
	}
	dc, _, _ := procBeginPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	defer procEndPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	t, border := w.theme, w.px(1)
	if bar := w.scene.bar; ps.area == bar { // the bar is running, nothing else has changed
		paint(dc, bar, t.card, func(c canvas) { w.paintBar(c, box(0, 0, bar.Right-bar.Left, bar.Bottom-bar.Top)) })
		return
	}
	paint(dc, box(0, 0, w.px(windowWidth), w.scene.height), t.back, func(c canvas) {
		for _, card := range w.scene.cards {
			c.frame(card, w.px(radius), border, t.line, t.card)
		}
		w.paintDot(c)
		w.paintBar(c, w.scene.bar)
	})
}

// paintDot draws the status circle: a check mark, an exclamation mark or an ellipsis.
func (w *window) paintDot(c canvas) {
	dot, scale := w.scene.dot, float32(w.dpi)/96
	at := func(x, y float32) point {
		return point{float32(dot.Left) + x*scale, float32(dot.Top) + y*scale}
	}
	circle := func(fill color) { c.round(dot, dot.Right-dot.Left, fill) }
	speck := func(x, y, r float32, fill color) {
		p := at(x-r, y-r)
		size := int32(2*r*scale + 0.5)
		c.round(box(int32(p.x+0.5), int32(p.y+0.5), size, size), size, fill)
	}
	switch {
	case w.shown.Bar.Failed:
		circle(w.theme.bad)
		c.lines(3*scale, w.theme.onState, at(20, 11.5), at(20, 21.5))
		speck(20, 28, 2, w.theme.onState)
	case w.shown.Ready():
		circle(w.theme.good)
		c.lines(3*scale, w.theme.onState, at(12.5, 20.5), at(18, 26), at(28, 15))
	default:
		circle(w.theme.accent)
		for _, x := range []float32{12.5, 20, 27.5} {
			speck(x, 20, 2.25, w.theme.onAccent)
		}
	}
}

func (w *window) paintBar(c canvas, bar windows.Rect) {
	width, thickness := bar.Right-bar.Left, bar.Bottom-bar.Top
	if width == 0 {
		return
	}
	c.round(bar, thickness, w.theme.track)
	done := bar
	if w.shown.Bar.Busy {
		// A segment runs along the bar from left to right and starts over.
		const period = 1600
		length := width * 3 / 10
		done.Left += int32(time.Now().UnixMilli()%period)*(width+length)/period - length
		done.Right = min(done.Left+length, bar.Right)
		done.Left = max(done.Left, bar.Left)
	} else {
		done.Right = done.Left + width*int32(w.shown.Bar.Percent)/100
	}
	c.round(done, thickness, w.theme.bar)
}

// drawButton draws a button, data is the address of a DRAWITEMSTRUCT.
func (w *window) drawButton(data uintptr) {
	var d struct {
		kind, id, item, action, state uint32
		hwnd, dc                      uintptr
		area                          windows.Rect
		data                          uintptr
	}
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&d)), data, unsafe.Sizeof(d))
	const (
		pressed = 0x1
		focused = 0x10
	)
	var (
		t      = w.theme
		px     = w.px
		size   = d.area
		ring   = d.state&focused != 0 && w.keyboard
		active = d.hwnd == w.hover || d.state&pressed != 0
	)
	switch int(d.id) - firstID {
	case copyButton:
		paint(d.dc, size, t.card, func(c canvas) {
			fill, ink, line := t.accent, t.onAccent, t.onAccent
			if active {
				fill = t.hot
			}
			if w.flash {
				fill, ink, line = t.card, t.good, t.good
				c.frame(size, px(5), px(1), t.good, fill)
			} else {
				c.round(size, px(5), fill)
			}
			if ring {
				c.frame(inset(size, px(3)), px(3), px(1), line, fill)
			}
			c.text(size, w.fonts[fontButton], ink, w.texts[copyButton], textCenter)
		})
	case detailsButton:
		paint(d.dc, size, t.back, func(c canvas) {
			switch {
			case ring:
				c.frame(size, px(4), px(1), t.text, t.back)
			case active && !t.contrast: // there the border color is the same as the text color
				c.round(size, px(4), t.line)
			}
			label := size
			label.Left += px(detailsPad)
			c.text(label, w.fonts[fontSmall], t.text, w.texts[detailsButton], 0)

			scale := float32(w.dpi) / 96
			x, y, tip := float32(size.Right)-(detailsPad+5)*scale, float32(size.Bottom)/2, 2*scale
			if w.expanded {
				tip = -tip
			}
			c.lines(1.4*scale, t.text, point{x - 4*scale, y - tip}, point{x, y + tip}, point{x + 4*scale, y - tip})
		})
	}
}

const dialogClass = "#32770" // class of Windows dialog boxes, including error messages

// findWindow looks for an open window, including one shown by another process of the program.
func findWindow(class, title string) uintptr {
	c, err := windows.UTF16PtrFromString(class)
	if err != nil {
		return 0
	}
	t, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	var hwnd uintptr
	for {
		hwnd, _, _ = procFindWindowEx.Call(0, hwnd, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)))
		if hwnd == 0 || ownWindow(hwnd) {
			return hwnd
		}
	}
}

// ownWindow tells the program's windows from those of its installer: their titles are the same.
func ownWindow(hwnd uintptr) bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, windowProcess(hwnd))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(process, 0, &path[0], &size); err != nil {
		return false
	}
	return strings.EqualFold(windows.UTF16ToString(path[:size]), self)
}

func windowProcess(hwnd uintptr) uint32 {
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func focusWindow(hwnd uintptr) {
	if minimized, _, _ := procIsIconic.Call(hwnd); minimized != 0 {
		procShowWindow.Call(hwnd, windows.SW_RESTORE)
	}
	procSetForegroundWindow.Call(hwnd)
}
