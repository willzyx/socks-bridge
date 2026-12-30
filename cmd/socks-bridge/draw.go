//go:build windows

package main

import (
	"fmt"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Drawing: text with GDI, shapes with GDI+, because GDI does not smooth edges.
// Both libraries are present in every Windows.

var (
	gdi32   = windows.NewLazySystemDLL("gdi32.dll")
	gdiplus = windows.NewLazySystemDLL("gdiplus.dll")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procCreateFont             = gdi32.NewProc("CreateFontW")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procSetBkColor             = gdi32.NewProc("SetBkColor")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procDrawText               = user32.NewProc("DrawTextW")

	procGdiplusStartup      = gdiplus.NewProc("GdiplusStartup")
	procGdipCreateFromHDC   = gdiplus.NewProc("GdipCreateFromHDC")
	procGdipDeleteGraphics  = gdiplus.NewProc("GdipDeleteGraphics")
	procGdipSetSmoothing    = gdiplus.NewProc("GdipSetSmoothingMode")
	procGdipSetPixelOffset  = gdiplus.NewProc("GdipSetPixelOffsetMode")
	procGdipGraphicsClear   = gdiplus.NewProc("GdipGraphicsClear")
	procGdipCreateSolidFill = gdiplus.NewProc("GdipCreateSolidFill")
	procGdipDeleteBrush     = gdiplus.NewProc("GdipDeleteBrush")
	procGdipCreatePath      = gdiplus.NewProc("GdipCreatePath")
	procGdipDeletePath      = gdiplus.NewProc("GdipDeletePath")
	procGdipAddPathArc      = gdiplus.NewProc("GdipAddPathArc")
	procGdipClosePathFigure = gdiplus.NewProc("GdipClosePathFigure")
	procGdipFillPath        = gdiplus.NewProc("GdipFillPath")
	procGdipCreatePen       = gdiplus.NewProc("GdipCreatePen1")
	procGdipDeletePen       = gdiplus.NewProc("GdipDeletePen")
	procGdipSetPenStartCap  = gdiplus.NewProc("GdipSetPenStartCap")
	procGdipSetPenEndCap    = gdiplus.NewProc("GdipSetPenEndCap")
	procGdipSetPenLineJoin  = gdiplus.NewProc("GdipSetPenLineJoin")
	procGdipDrawLines       = gdiplus.NewProc("GdipDrawLines")
	procGdipFlush           = gdiplus.NewProc("GdipFlush")
)

func startDrawing() error {
	if err := procGdiplusStartup.Find(); err != nil {
		return err
	}
	var token uintptr
	input := struct { // GdiplusStartupInput
		version                                     uint32
		debugCallback                               uintptr
		suppressBackgroundThread, suppressExtCodecs int32
	}{version: 1}
	if r, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&input)), 0); r != 0 {
		return fmt.Errorf("GDI+ не запустился, код %d", r)
	}
	return nil
}

type point struct{ x, y float32 }

func box(x, y, width, height int32) windows.Rect {
	return windows.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}
}

func inset(r windows.Rect, by int32) windows.Rect {
	return windows.Rect{Left: r.Left + by, Top: r.Top + by, Right: r.Right - by, Bottom: r.Bottom - by}
}

// canvas is an in-memory image.
type canvas struct{ dc, graphics uintptr }

// paint draws in memory and copies the result to area on the screen in one go, so that the window does not flicker.
// Coordinates in draw are relative to the corner of area.
func paint(screen uintptr, area windows.Rect, back color, draw func(canvas)) {
	width, height := area.Right-area.Left, area.Bottom-area.Top
	dc, _, _ := procCreateCompatibleDC.Call(screen)
	if dc == 0 {
		return
	}
	defer procDeleteDC.Call(dc)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(width), uintptr(height))
	if bitmap == 0 {
		return
	}
	defer procDeleteObject.Call(bitmap)
	old, _, _ := procSelectObject.Call(dc, bitmap)
	defer procSelectObject.Call(dc, old)

	c := canvas{dc: dc}
	if r, _, _ := procGdipCreateFromHDC.Call(dc, uintptr(unsafe.Pointer(&c.graphics))); r != 0 {
		return
	}
	const (
		antiAlias = 4
		half      = 4 // integer coordinates are pixel edges, not pixel centers: straight edges come out sharp
		copyBits  = 0xCC0020
	)
	procGdipSetSmoothing.Call(c.graphics, antiAlias)
	procGdipSetPixelOffset.Call(c.graphics, half)
	procGdipGraphicsClear.Call(c.graphics, back.argb())
	draw(c)
	procGdipDeleteGraphics.Call(c.graphics)
	procBitBlt.Call(screen, uintptr(area.Left), uintptr(area.Top), uintptr(width), uintptr(height), dc, 0, 0, copyBits)
}

// real passes a floating-point number to a Windows function, see the docs of windows.LazyProc.Call.
func real(v float32) uintptr { return uintptr(math.Float32bits(v)) }

// round fills a rectangle with rounded corners, or a circle if the radius is large.
func (c canvas) round(r windows.Rect, radius int32, fill color) {
	width, height := r.Right-r.Left, r.Bottom-r.Top
	d := min(2*radius, width, height)
	if d <= 0 {
		return
	}
	var brush, path uintptr
	procGdipCreateSolidFill.Call(fill.argb(), uintptr(unsafe.Pointer(&brush)))
	defer procGdipDeleteBrush.Call(brush)
	procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&path)))
	defer procGdipDeletePath.Call(path)
	for i, corner := range [4][2]int32{
		{r.Left, r.Top}, {r.Right - d, r.Top}, {r.Right - d, r.Bottom - d}, {r.Left, r.Bottom - d},
	} {
		procGdipAddPathArc.Call(path, real(float32(corner[0])), real(float32(corner[1])),
			real(float32(d)), real(float32(d)), real(float32(180+90*i)), real(90))
	}
	procGdipClosePathFigure.Call(path)
	procGdipFillPath.Call(c.graphics, brush, path)
}

// frame fills a rectangle with a border.
func (c canvas) frame(r windows.Rect, radius, border int32, line, fill color) {
	c.round(r, radius, line)
	c.round(inset(r, border), radius-border, fill)
}

// lines draws a polyline with round ends.
func (c canvas) lines(width float32, stroke color, points ...point) {
	const (
		pixels = 2
		round  = 2
	)
	var pen uintptr
	procGdipCreatePen.Call(stroke.argb(), real(width), pixels, uintptr(unsafe.Pointer(&pen)))
	defer procGdipDeletePen.Call(pen)
	procGdipSetPenStartCap.Call(pen, round)
	procGdipSetPenEndCap.Call(pen, round)
	procGdipSetPenLineJoin.Call(pen, round)
	procGdipDrawLines.Call(c.graphics, pen, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
}

// DrawText flags.
const (
	textCenter      = 0x1
	textMiddle      = 0x4
	textWrap        = 0x10
	textSingleLine  = 0x20
	textMeasure     = 0x400
	textNoPrefix    = 0x800
	textLikeEditBox = 0x2000 // also wrap a word that does not fit as a whole
)

// text writes one line, centered vertically.
func (c canvas) text(r windows.Rect, font uintptr, ink color, s string, flags uintptr) {
	const transparent, wait = 1, 1
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return
	}
	procGdipFlush.Call(c.graphics, wait) // otherwise shapes may end up on top of the text
	old, _, _ := procSelectObject.Call(c.dc, font)
	defer procSelectObject.Call(c.dc, old)
	procSetBkMode.Call(c.dc, transparent)
	procSetTextColor.Call(c.dc, ink.ref())
	procDrawText.Call(c.dc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&r)),
		flags|textMiddle|textSingleLine|textNoPrefix)
}

// measureText returns the size of the text. A width above zero means wrapping lines at that width.
func measureText(dc, font uintptr, s string, width int32) (int32, int32) {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return 0, 0
	}
	old, _, _ := procSelectObject.Call(dc, font)
	defer procSelectObject.Call(dc, old)
	flags := uintptr(textMeasure | textNoPrefix)
	if width > 0 {
		flags |= textWrap | textLikeEditBox
	}
	r := windows.Rect{Right: width}
	procDrawText.Call(dc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	return r.Right, r.Bottom
}

func createFont(size int32, weight uintptr, face string) uintptr {
	const (
		anyCharset = 1 // DEFAULT_CHARSET
		clearType  = 5
	)
	p, err := windows.UTF16PtrFromString(face)
	if err != nil {
		return 0
	}
	font, _, _ := procCreateFont.Call(uintptr(-size), 0, 0, 0, weight, 0, 0, 0, anyCharset, 0, 0, clearType, 0,
		uintptr(unsafe.Pointer(p)))
	return font
}
