// Command mkicon renders an SVG into a multi-size Windows .ico file.
//
//	mkicon assets/go-shell.svg assets/go-shell.ico
//
// The SVG is rasterised once at its native view box size and the result is
// resampled to every icon size. Rendering each size directly would be more
// precise in theory, but oksvg does not scale stroke widths along with the
// geometry, so small sizes come out with strokes many pixels too thick.
// Images are stored PNG-compressed, which every Windows version since Vista
// understands.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/draw"
)

// sizes are the resolutions Windows asks for, from task bar and title bar up
// to the extra-large explorer view.
var sizes = []int{16, 24, 32, 48, 64, 128, 256}

// renderSize is the edge length of the master render; it matches the SVG view
// box so that no scaling takes place while rasterising.
const renderSize = 256

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: mkicon <input.svg> <output.ico>")
		os.Exit(2)
	}
	svg, err := os.ReadFile(os.Args[1])
	if err != nil {
		fail(err)
	}
	master, err := render(svg)
	if err != nil {
		fail(err)
	}
	images := make([][]byte, len(sizes))
	for i, size := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(img, img.Bounds(), master, master.Bounds(), draw.Src, nil)
		if data, err := encodePNG(img); err != nil {
			fail(err)
		} else {
			images[i] = data
		}
	}
	if err := os.WriteFile(os.Args[2], ico(images), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%s: %d sizes %v\n", os.Args[2], len(sizes), sizes)
}

// render draws the SVG at its view box size, where oksvg's stroke widths are
// correct.
func render(svg []byte) (image.Image, error) {
	icon, err := oksvg.ReadIconStream(bytes.NewReader(svg))
	if err != nil {
		return nil, err
	}
	w, h := int(icon.ViewBox.W), int(icon.ViewBox.H)
	if w != renderSize || h != renderSize {
		return nil, fmt.Errorf("view box is %dx%d, want %dx%d", w, h, renderSize, renderSize)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, scanner), 1.0)
	return img, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ico assembles PNG images into an ICONDIR with one directory entry each.
func ico(images [][]byte) []byte {
	var out bytes.Buffer
	header := make([]byte, 6)
	binary.LittleEndian.PutUint16(header[2:], 1) // type: icon
	binary.LittleEndian.PutUint16(header[4:], uint16(len(images)))
	out.Write(header)

	offset := 6 + 16*len(images)
	for i, data := range images {
		dim := sizes[i]
		if dim >= 256 {
			dim = 0 // 0 means 256 in the directory entry
		}
		entry := []byte{byte(dim), byte(dim), 0, 0, 1, 0, 32, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(offset))
		out.Write(entry)
		offset += len(data)
	}
	for _, data := range images {
		out.Write(data)
	}
	return out.Bytes()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "mkicon:", err)
	os.Exit(1)
}
