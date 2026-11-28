package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
)

// dump lists the PNG entries of an .ico and renders one of them (the largest,
// or the entry whose size is given) as a colour-classified ASCII picture, so
// the design can be inspected as text.
func main() {
	data, _ := os.ReadFile(os.Args[1])
	count := int(binary.LittleEndian.Uint16(data[4:]))
	want := 0
	if len(os.Args) > 3 {
		want, _ = strconv.Atoi(os.Args[3])
	}
	var chosen image.Image
	for i := 0; i < count; i++ {
		e := data[6+16*i:]
		size := binary.LittleEndian.Uint32(e[8:])
		off := binary.LittleEndian.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(data[off : off+size]))
		if err != nil {
			panic(err)
		}
		b := img.Bounds()
		if want > 0 && b.Dx() == want {
			chosen = img
			break
		}
		if want == 0 && (chosen == nil || b.Dx() > chosen.Bounds().Dx()) {
			chosen = img
		}
	}
	if len(os.Args) > 2 {
		f, _ := os.Create(os.Args[2])
		png.Encode(f, chosen)
		f.Close()
	}
	b := chosen.Bounds()
	n := 64
	if b.Dx() <= 64 {
		n = b.Dx()
	}
	step := float64(b.Dx()) / float64(n)
	pal := []struct {
		c   byte
		col color.RGBA
	}{
		{' ', color.RGBA{20, 60, 120, 255}},   // tile
		{'.', color.RGBA{10, 33, 72, 255}},    // tile bottom
		{'g', color.RGBA{147, 230, 241, 255}}, // gopher fur light
		{'G', color.RGBA{91, 199, 219, 255}},  // gopher fur / feet
		{'e', color.RGBA{59, 157, 181, 255}},  // ear inner
		{'#', color.RGBA{255, 255, 255, 255}}, // white
		{'@', color.RGBA{31, 31, 31, 255}},    // pupil
		{'n', color.RGBA{91, 59, 43, 255}},    // nose
	}
	for yy := 0; yy < n; yy++ {
		line := make([]byte, 0, n)
		for xx := 0; xx < n; xx++ {
			r, g, bl, a := chosen.At(int(float64(xx)*step+step/2), int(float64(yy)*step+step/2)).RGBA()
			if a < 0x8000 {
				line = append(line, '~')
				continue
			}
			best, bd := byte('?'), 1<<30
			for _, p := range pal {
				d := int(r>>8) - int(p.col.R)
				d *= d
				e := int(g>>8) - int(p.col.G)
				d += e * e
				e = int(bl>>8) - int(p.col.B)
				d += e * e
				if d < bd {
					bd, best = d, p.c
				}
			}
			line = append(line, best)
		}
		os.Stdout.Write(append(line, '\n'))
	}
}
