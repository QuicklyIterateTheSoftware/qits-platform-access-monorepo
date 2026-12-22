package tapes

import (
	"bufio"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-fonts/dejavu/dejavusans"
	"github.com/go-fonts/dejavu/dejavusansmono"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// One cell in pixels, for a text of 15.
const (
	wide     = 9
	high     = 17
	baseline = 13
	fontSize = 15
	border   = 8
)

// shades are the steps between the background and the text.
const shades = 8

var (
	dark  = color.RGBA{0x17, 0x19, 0x1e, 0xff}
	light = color.RGBA{0xd8, 0xdb, 0xe2, 0xff}
	faint = color.RGBA{0x8a, 0x90, 0x9c, 0xff}
)

// palette has the shades of plain text, then of dim text, then of highlighted
// text.
var palette = func() color.Palette {
	var all color.Palette
	for _, pair := range [][2]color.RGBA{{dark, light}, {dark, faint}, {light, dark}} {
		for i := range shades {
			mix := func(from, to uint8) uint8 { return uint8((int(from)*(shades-1-i) + int(to)*i) / (shades - 1)) }
			all = append(all, color.RGBA{mix(pair[0].R, pair[1].R), mix(pair[0].G, pair[1].G), mix(pair[0].B, pair[1].B), 0xff})
		}
	}
	return all
}()

// faces are the fonts. Not every sign of the TUI is in the first one.
var faces = sync.OnceValues(func() ([]*opentype.Font, error) {
	mono, err := opentype.Parse(dejavusansmono.TTF)
	if err != nil {
		return nil, err
	}
	sans, err := opentype.Parse(dejavusans.TTF)
	return []*opentype.Font{mono, sans}, err
})

// painter draws cells. A font face is for one goroutine only.
type painter struct {
	faces []font.Face
	drawn map[cell]*image.Paletted
}

func newPainter() (*painter, error) {
	fonts, err := faces()
	if err != nil {
		return nil, err
	}
	p := &painter{drawn: map[cell]*image.Paletted{}}
	for _, one := range fonts {
		face, err := opentype.NewFace(one, &opentype.FaceOptions{Size: fontSize, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return nil, err
		}
		p.faces = append(p.faces, face)
	}
	return p, nil
}

// cell is the picture of one cell. A wide character has two.
func (p *painter) cell(c cell) *image.Paletted {
	if known := p.drawn[c]; known != nil {
		return known
	}
	is := c
	first := 0
	switch {
	case c.inverse:
		first = 2 * shades
	case c.dim:
		first = shades
	}
	if c.char == '␛' {
		c.char = '⎋' // the sign for the same key that the fonts have
	}
	face := p.faces[0]
	for _, one := range p.faces {
		if _, has := one.GlyphAdvance(c.char); has {
			face = one
			break
		}
	}
	mask := image.NewAlpha(image.Rect(0, 0, 2*wide, high))
	if c.char != 0 {
		(&font.Drawer{Dst: mask, Src: image.Opaque, Face: face, Dot: fixed.P(0, baseline)}).DrawString(string(c.char))
	}
	picture := image.NewPaletted(mask.Rect, palette)
	for i, alpha := range mask.Pix {
		picture.Pix[i] = uint8(first + int(alpha)*(shades-1)/255)
	}
	p.drawn[is] = picture
	return picture
}

// WriteGIF writes the frames as a picture that moves. A frame has only what
// changed since the one before.
func (r *Recording) WriteGIF(file string) error {
	p, err := newPainter()
	if err != nil {
		return err
	}
	full := image.Rect(0, 0, columns*wide+2*border, rows*high+2*border)
	out := &gif.GIF{Config: image.Config{ColorModel: palette, Width: full.Dx(), Height: full.Dy()}}
	var before *screen
	for _, frame := range r.Frames {
		changed := full
		if before != nil {
			changed = image.Rectangle{}
			for row := range frame.screen {
				for col := range frame.screen[row] {
					if frame.screen[row][col] != before[row][col] {
						changed = changed.Union(place(row, col))
					}
				}
			}
		}
		picture := image.NewPaletted(changed, palette)
		for row := range frame.screen {
			for col, c := range frame.screen[row] {
				if at := place(row, col); at.Overlaps(changed) && c.char != 0 {
					if col+1 < columns && frame.screen[row][col+1].char == 0 {
						at.Max.X += wide
					}
					draw.Draw(picture, at, p.cell(c), image.Point{}, draw.Src)
				}
			}
		}
		out.Image = append(out.Image, picture)
		out.Delay = append(out.Delay, int(frame.For/(10*time.Millisecond)))
		before = frame.screen
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	to, err := os.Create(file)
	if err != nil {
		return err
	}
	buffered := bufio.NewWriter(to)
	return errors.Join(gif.EncodeAll(buffered, out), buffered.Flush(), to.Close())
}

func place(row, col int) image.Rectangle {
	return image.Rect(0, 0, wide, high).Add(image.Pt(border+col*wide, border+row*high))
}
