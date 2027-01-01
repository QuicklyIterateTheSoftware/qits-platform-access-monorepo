//go:build windows

package tray

import (
	"unsafe"
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

// createTrayIcon synthesizes a crisp 16x16 32-bit BGRA QITS badge icon in memory
// so the tray binary needs no external .ico files at runtime.
func createTrayIcon() uintptr {
	const size = 16
	var pixels [size * size * 4]byte

	// Rounded dark-teal tile with a white "Q" glyph.
	glyph := [size]string{
		"..############..",
		".##############.",
		"################",
		"#####......#####",
		"####..####..####",
		"###..######..###",
		"###..######..###",
		"###..######..###",
		"###..######..###",
		"###..###.##..###",
		"####..####..####",
		"#####.....######",
		"##########..####",
		"################",
		".##############.",
		"..############..",
	}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			off := (y*size + x) * 4
			switch glyph[y][x] {
			case '#':
				// Teal badge (#0E7C7B in BGRA)
				pixels[off+0] = 0x7B
				pixels[off+1] = 0x7C
				pixels[off+2] = 0x0E
				pixels[off+3] = 0xFF
			case '.':
				// Corner transparency vs interior white Q glyph
				isCorner := (y == 0 || y == size-1) && (x < 2 || x >= size-2) ||
					(y == 1 || y == size-2) && (x == 0 || x == size-1)
				if isCorner {
					pixels[off+0] = 0
					pixels[off+1] = 0
					pixels[off+2] = 0
					pixels[off+3] = 0
				} else {
					pixels[off+0] = 0xFF
					pixels[off+1] = 0xFF
					pixels[off+2] = 0xFF
					pixels[off+3] = 0xFF
				}
			}
		}
	}

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return loadFallbackIcon()
	}
	defer procReleaseDC.Call(0, hdc)

	bi := bitmapInfoHeader{
		Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:    size,
		Height:   -size, // top-down DIB
		Planes:   1,
		BitCount: 32,
	}
	var bitsPtr unsafe.Pointer
	hbmColor, _, _ := procCreateDIBSection.Call(
		hdc,
		uintptr(unsafe.Pointer(&bi)),
		0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hbmColor == 0 || bitsPtr == nil {
		return loadFallbackIcon()
	}
	defer procDeleteObject.Call(hbmColor)

	dst := unsafe.Slice((*byte)(bitsPtr), len(pixels))
	copy(dst, pixels[:])

	hbmMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, 0)
	if hbmMask == 0 {
		return loadFallbackIcon()
	}
	defer procDeleteObject.Call(hbmMask)

	ii := iconInfo{
		FIcon:    1,
		HbmMask:  hbmMask,
		HbmColor: hbmColor,
	}
	hicon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if hicon == 0 {
		return loadFallbackIcon()
	}
	return hicon
}

func loadFallbackIcon() uintptr {
	const idiApplication = 32512
	hicon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hicon
}
