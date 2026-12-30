//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	procGetSysColor          = user32.NewProc("GetSysColor")
)

// color is a 0xRRGGBB color.
type color uint32

// ref is the same color for GDI, where red and blue are swapped.
func (c color) ref() uintptr { return uintptr(c&0xFF<<16 | c&0xFF00 | c>>16&0xFF) }

// argb is an opaque color for GDI+.
func (c color) argb() uintptr { return uintptr(0xFF000000 | c) }

// theme holds the window colors.
type theme struct {
	dark, contrast bool

	back, card, line   color // window background, card background and border
	text, dim          color // main text and explanations
	accent, hot        color // button: normal and hovered
	onAccent           color // text on the button
	bar, track         color // the bar and the part it has not reached yet
	good, bad, onState color // status circle and the drawing on it
}

var (
	lightTheme = theme{
		back: 0xF3F3F3, card: 0xFFFFFF, line: 0xE3E3E6,
		text: 0x1B1B1F, dim: 0x5C5C66,
		accent: 0x4A50D6, hot: 0x3F45C2, onAccent: 0xFFFFFF,
		bar: 0x4A50D6, track: 0xDEDFEA,
		good: 0x0F7B0F, bad: 0xC42B1C, onState: 0xFFFFFF,
	}
	darkTheme = theme{
		dark: true,
		back: 0x202023, card: 0x2C2C30, line: 0x3A3A40,
		text: 0xFFFFFF, dim: 0xBDBDC7,
		accent: 0x5F68EC, hot: 0x5159D8, onAccent: 0xFFFFFF,
		bar: 0x8B95FF, track: 0x45454E,
		good: 0x6CCB5F, bad: 0xFF99A4, onState: 0x16161A,
	}
)

// currentTheme returns the colors chosen in Windows Settings.
func currentTheme() theme {
	if highContrast() {
		return contrastTheme()
	}
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return lightTheme
	}
	defer key.Close()
	if light, _, err := key.GetIntegerValue("AppsUseLightTheme"); err == nil && light == 0 {
		return darkTheme
	}
	return lightTheme
}

func highContrast() bool {
	const (
		getHighContrast = 0x42 // SPI_GETHIGHCONTRAST
		on              = 0x1  // HCF_HIGHCONTRASTON
	)
	info := struct {
		size, flags uint32
		scheme      uintptr
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	r, _, _ := procSystemParametersInfo.Call(getHighContrast, uintptr(info.size), uintptr(unsafe.Pointer(&info)), 0)
	return r != 0 && info.flags&on != 0
}

// contrastTheme takes all colors from Windows: the user picked them to suit their eyesight.
func contrastTheme() theme {
	system := func(index uintptr) color {
		r, _, _ := procGetSysColor.Call(index)
		c := color(r)
		return c&0xFF<<16 | c&0xFF00 | c>>16&0xFF
	}
	const (
		windowBack    = 5
		windowText    = 8
		highlight     = 13
		highlightText = 14
		grayText      = 17
	)
	back, text := system(windowBack), system(windowText)
	accent := system(highlight)
	return theme{
		contrast: true,
		back:     back, card: back, line: text,
		text: text, dim: text,
		accent: accent, hot: accent, onAccent: system(highlightText),
		bar: accent, track: system(grayText),
		good: text, bad: text, onState: back,
	}
}

// paintCaption colors the window caption to match its background. Older Windows cannot do all of it, that is not an error.
func (t theme) paintCaption(hwnd uintptr) {
	const (
		darkModeBefore20H1 = 19
		defaultColor       = 0xFFFFFFFF
	)
	var dark uint32
	if t.dark {
		dark = 1
	}
	set := func(attribute, value uint32) error {
		return windows.DwmSetWindowAttribute(windows.HWND(hwnd), attribute, unsafe.Pointer(&value), 4)
	}
	if set(windows.DWMWA_USE_IMMERSIVE_DARK_MODE, dark) != nil {
		set(darkModeBefore20H1, dark)
	}
	caption := uint32(t.back.ref())
	if t.contrast {
		caption = defaultColor
	}
	set(windows.DWMWA_CAPTION_COLOR, caption)
}
