package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"
)

// icopixels prints the RGB values of an .ico entry at given points.
//
//	icopixels file.ico size 10,10 128,128
func main() {
	data, _ := os.ReadFile(os.Args[1])
	size, _ := strconv.Atoi(os.Args[2])
	count := int(binary.LittleEndian.Uint16(data[4:]))
	var img image.Image
	for i := 0; i < count; i++ {
		e := data[6+16*i:]
		n := binary.LittleEndian.Uint32(e[8:])
		off := binary.LittleEndian.Uint32(e[12:])
		m, err := png.Decode(bytes.NewReader(data[off : off+n]))
		if err != nil || m.Bounds().Dx() != size {
			continue
		}
		img = m
	}
	if img == nil {
		fmt.Println("no entry of size", size)
		return
	}
	for _, p := range os.Args[3:] {
		xy := strings.Split(p, ",")
		x, _ := strconv.Atoi(xy[0])
		y, _ := strconv.Atoi(xy[1])
		r, g, b, a := img.At(x, y).RGBA()
		fmt.Printf("(%3d,%3d) #%02x%02x%02x a=%d\n", x, y, r>>8, g>>8, b>>8, a>>8)
	}
}
