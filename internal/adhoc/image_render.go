package adhoc

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/draw"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

type imageProtocol int

const (
	protoHalfblock imageProtocol = iota
	protoKitty
	protoITerm2
	protoSixel
)

func (p imageProtocol) String() string {
	switch p {
	case protoKitty:
		return "kitty"
	case protoITerm2:
		return "iterm2"
	case protoSixel:
		return "sixel"
	default:
		return "halfblock"
	}
}

const (
	kittyImageID      = 6094
	kittyPitchImageID = 6095
	kittyChunkSize    = 4096
	sixelMaxWidth     = 1280
	sixelMaxHeight    = 720
	imageBackdropBG   = "\x1b[48;2;28;28;28m"
)

var imageBackdrop = color.RGBA{R: 0x1c, G: 0x1c, B: 0x1c, A: 0xff}

// detectImageProtocol picks the terminal graphics protocol from environment
// variables without blocking terminal queries. QITS_IMAGE_PROTOCOL overrides
// auto-detection; TMUX defaults to halfblock unless overridden.
func detectImageProtocol(env platform.Env) imageProtocol {
	switch strings.ToLower(strings.TrimSpace(env["QITS_IMAGE_PROTOCOL"])) {
	case "kitty":
		return protoKitty
	case "iterm2":
		return protoITerm2
	case "sixel":
		return protoSixel
	case "halfblock":
		return protoHalfblock
	}
	if env["TMUX"] != "" {
		return protoHalfblock
	}
	termProgram := env["TERM_PROGRAM"]
	termName := env["TERM"]
	if env["KITTY_WINDOW_ID"] != "" || termName == "xterm-kitty" ||
		strings.EqualFold(termProgram, "ghostty") || strings.EqualFold(termProgram, "WezTerm") {
		return protoKitty
	}
	if termProgram == "iTerm.app" || env["LC_TERMINAL"] == "iTerm2" {
		return protoITerm2
	}
	termLower := strings.ToLower(termName)
	if env["WT_SESSION"] != "" || strings.EqualFold(termProgram, "mintty") ||
		strings.Contains(termLower, "sixel") || strings.Contains(termLower, "foot") || strings.Contains(termLower, "mlterm") {
		return protoSixel
	}
	return protoHalfblock
}

// decodeImageBytes checks dimensions before full decoding to guard against
// decompression bombs, then decodes PNG or JPEG into an image.Image.
func decodeImageBytes(raw []byte) (image.Image, image.Config, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, image.Config{}, errors.New("cannot decode image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, image.Config{}, errors.New("image has empty dimensions")
	}
	if int64(cfg.Width) > mostPoints || int64(cfg.Height) > mostPoints || int64(cfg.Width)*int64(cfg.Height) > mostPoints {
		return nil, image.Config{}, fmt.Errorf("image is too large (%dx%d)", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, image.Config{}, errors.New("cannot decode image")
	}
	return img, cfg, nil
}

// scaleFit scales srcW x srcH to fit inside maxW x maxH while preserving aspect
// ratio. When upscale is false, images smaller than the target stay at 1:1.
func scaleFit(srcW, srcH, maxW, maxH int, upscale bool) (int, int) {
	if maxW <= 0 || maxH <= 0 {
		return 1, 1
	}
	if srcW <= 0 || srcH <= 0 {
		return 1, 1
	}
	if !upscale && srcW <= maxW && srcH <= maxH {
		return srcW, srcH
	}
	scale := min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	dstW := max(1, min(maxW, int(math.Round(float64(srcW)*scale))))
	dstH := max(1, min(maxH, int(math.Round(float64(srcH)*scale))))
	return dstW, dstH
}

// fitCells computes aspect-ratio-preserving character cell dimensions (assuming
// a 1:2 cell aspect ratio) inside maxCols x maxRows.
func fitCells(srcW, srcH, maxCols, maxRows int) (cols, rows int) {
	if maxCols <= 0 || maxRows <= 0 {
		return 1, 1
	}
	if srcW <= 0 || srcH <= 0 {
		return maxCols, maxRows
	}
	scale := min(float64(maxCols)/float64(srcW), float64(maxRows*2)/float64(srcH))
	cols = max(1, min(maxCols, int(math.Round(float64(srcW)*scale))))
	rows = max(1, min(maxRows, int(math.Round(float64(srcH)*scale/2.0))))
	return cols, rows
}

// compositeScale scales img with bilinear filtering over #1c1c1c.
func compositeScale(img image.Image, dstW, dstH int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = imageBackdrop.R
		dst.Pix[i+1] = imageBackdrop.G
		dst.Pix[i+2] = imageBackdrop.B
		dst.Pix[i+3] = imageBackdrop.A
	}
	draw.BiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
	return dst
}

// renderHalfblock downscales img to fit innerCols x (innerRows*2) pixels over
// #1c1c1c and renders 24-bit truecolor Unicode upper half-blocks (▀).
func renderHalfblock(img image.Image, innerCols, innerRows int) (lines []string, usedCols, usedRows int) {
	if innerCols <= 0 || innerRows <= 0 {
		return nil, 0, 0
	}
	b := img.Bounds()
	dstW, dstH := scaleFit(b.Dx(), b.Dy(), innerCols, innerRows*2, false)
	rgba := compositeScale(img, dstW, dstH)
	usedCols = dstW
	usedRows = (dstH + 1) / 2
	lines = make([]string, 0, usedRows)
	for row := range usedRows {
		var sb strings.Builder
		var prevTop, prevBot color.RGBA
		for x := range dstW {
			top := rgba.RGBAAt(x, row*2)
			bot := imageBackdrop
			if row*2+1 < dstH {
				bot = rgba.RGBAAt(x, row*2+1)
			}
			if x == 0 || top != prevTop || bot != prevBot {
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm", top.R, top.G, top.B, bot.R, bot.G, bot.B)
				prevTop, prevBot = top, bot
			}
			sb.WriteRune('▀')
		}
		sb.WriteString(reset)
		lines = append(lines, sb.String())
	}
	return lines, usedCols, usedRows
}

// encodeKitty encodes an image using the Kitty Graphics Protocol (f=100 PNG,
// chunked APC with q=2 so the terminal emits no replies) under kittyImageID.
func encodeKitty(raw []byte, contentType string, img image.Image, cols, rows int) (string, error) {
	return encodeKittyWithID(kittyImageID, raw, contentType, img, cols, rows)
}

// encodeKittyWithID encodes an image using the Kitty Graphics Protocol under
// the given image ID so Original (6094) and Proposed (6095) coexist cleanly.
func encodeKittyWithID(id int, raw []byte, contentType string, img image.Image, cols, rows int) (string, error) {
	pngBytes := raw
	if contentType != "image/png" || !bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return "", err
		}
		pngBytes = buf.Bytes()
	}
	encoded := base64.StdEncoding.EncodeToString(pngBytes)
	var out strings.Builder
	if len(encoded) == 0 {
		fmt.Fprintf(&out, "\x1b_Ga=T,f=100,i=%d,c=%d,r=%d,q=2,m=0;\x1b\\", id, cols, rows)
		return out.String(), nil
	}
	for off := 0; off < len(encoded); off += kittyChunkSize {
		end := min(off+kittyChunkSize, len(encoded))
		more := 0
		if end < len(encoded) {
			more = 1
		}
		chunk := encoded[off:end]
		if off == 0 {
			fmt.Fprintf(&out, "\x1b_Ga=T,f=100,i=%d,c=%d,r=%d,q=2,m=%d;%s\x1b\\", id, cols, rows, more, chunk)
		} else {
			fmt.Fprintf(&out, "\x1b_Gm=%d,q=2;%s\x1b\\", more, chunk)
		}
	}
	return out.String(), nil
}

// kittyDeleteSequence removes both the Original (6094) and Proposed (6095)
// Kitty graphics images by ID.
func kittyDeleteSequence() string {
	return fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", kittyImageID, kittyPitchImageID)
}

// encodeITerm2 encodes raw PNG/JPEG bytes as an iTerm2 OSC 1337 inline image.
func encodeITerm2(raw []byte, cols, rows int) string {
	return fmt.Sprintf("\x1b]1337;File=inline=1;width=%d;height=%d;preserveAspectRatio=1:%s\x07",
		cols, rows, base64.StdEncoding.EncodeToString(raw))
}

// encodeSixel encodes img as a palette-quantized RLE Sixel DCS sequence.
func encodeSixel(img image.Image, innerCols, innerRows int) string {
	if innerCols <= 0 || innerRows <= 0 {
		return ""
	}
	maxW := min(innerCols*8, sixelMaxWidth)
	maxH := min(innerRows*16, sixelMaxHeight)
	b := img.Bounds()
	dstW, dstH := scaleFit(b.Dx(), b.Dy(), max(1, maxW), max(1, maxH), false)
	rgba := compositeScale(img, dstW, dstH)

	type rgbKey struct{ r, g, b uint8 }
	// Try exact palette first (common for crisp UI element screenshots); fall
	// back to a 6x7x6 (252-color) cube when there are more than 256 colors.
	exact := map[rgbKey]int{}
	var palette []rgbKey
	indexed := make([]uint8, dstW*dstH)
	overflow := false
	for y := range dstH {
		rowOff := y * dstW
		for x := range dstW {
			c := rgba.RGBAAt(x, y)
			k := rgbKey{c.R, c.G, c.B}
			idx, ok := exact[k]
			if !ok {
				if len(palette) >= 256 {
					overflow = true
					break
				}
				idx = len(palette)
				exact[k] = idx
				palette = append(palette, k)
			}
			indexed[rowOff+x] = uint8(idx)
		}
		if overflow {
			break
		}
	}
	if overflow {
		// 6x7x6 quantized palette (252 slots max), keeping only colors that appear.
		cubeMap := make([]int, 6*7*6)
		for i := range cubeMap {
			cubeMap[i] = -1
		}
		palette = palette[:0]
		for y := range dstH {
			rowOff := y * dstW
			for x := range dstW {
				c := rgba.RGBAAt(x, y)
				rq := (int(c.R)*5 + 127) / 255
				gq := (int(c.G)*6 + 127) / 255
				bq := (int(c.B)*5 + 127) / 255
				slot := (rq*7+gq)*6 + bq
				idx := cubeMap[slot]
				if idx < 0 {
					idx = len(palette)
					cubeMap[slot] = idx
					palette = append(palette, rgbKey{
						r: uint8(rq * 255 / 5),
						g: uint8(gq * 255 / 6),
						b: uint8(bq * 255 / 5),
					})
				}
				indexed[rowOff+x] = uint8(idx)
			}
		}
	}

	var out strings.Builder
	fmt.Fprintf(&out, "\x1bPq\"1;1;%d;%d", dstW, dstH)
	for i, c := range palette {
		fmt.Fprintf(&out, "#%d;2;%d;%d;%d", i, int(c.r)*100/255, int(c.g)*100/255, int(c.b)*100/255)
	}

	band := make([]byte, dstW)
	present := make([]bool, len(palette))
	for y := 0; y < dstH; y += 6 {
		clear(present)
		bandH := min(6, dstH-y)
		for dy := range bandH {
			rowOff := (y + dy) * dstW
			for x := range dstW {
				present[indexed[rowOff+x]] = true
			}
		}
		firstColor := true
		for ci := range len(palette) {
			if !present[ci] {
				continue
			}
			if !firstColor {
				out.WriteByte('$')
			}
			firstColor = false
			fmt.Fprintf(&out, "#%d", ci)
			last := -1
			for x := range dstW {
				var mask byte
				for dy := range bandH {
					if int(indexed[(y+dy)*dstW+x]) == ci {
						mask |= 1 << dy
					}
				}
				band[x] = 0x3f + mask
				if mask != 0 {
					last = x
				}
			}
			if last < 0 {
				continue
			}
			writeSixelRLE(&out, band[:last+1])
		}
		if y+6 < dstH {
			out.WriteByte('-')
		}
	}
	out.WriteString("\x1b\\")
	return out.String()
}

func writeSixelRLE(out *strings.Builder, row []byte) {
	for i := 0; i < len(row); {
		ch := row[i]
		j := i + 1
		for j < len(row) && row[j] == ch {
			j++
		}
		run := j - i
		if run >= 4 {
			fmt.Fprintf(out, "!%d%c", run, ch)
		} else {
			for range run {
				out.WriteByte(ch)
			}
		}
		i = j
	}
}
