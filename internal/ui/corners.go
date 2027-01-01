package ui

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Text and solid interior cells are drawn by the terminal. The graphics
// layer supplies antialiased edges and the usage meter in reserved spaces.
const (
	cellWidth  = 16
	cellHeight = 32
	firstImage = 893010
)

// Meter uses terminal columns relative to the left edge of the button.
type Meter struct {
	Start, Width, Percent int
	Color                 lipgloss.Color
}

type buttonShape struct {
	columns                 int
	border, accent, surface lipgloss.Color
	filled                  bool
	meter                   Meter
}

func rgbValue(c lipgloss.Color) uint64 {
	n, _ := strconv.ParseUint(string(c)[1:], 16, 24)
	return n
}

func (b buttonShape) pixels() []byte {
	const r = cellHeight / 4
	width := b.columns * cellWidth
	border, accent := rgbValue(b.border), rgbValue(b.accent)
	track, ink := border, accent
	opacity := 0.65
	if b.meter.Width > 0 {
		ink = rgbValue(b.meter.Color)
		if b.filled {
			ink = rgbValue(b.surface)
			track, opacity = ink, 0.32
		}
	}
	meterWidth := b.meter.Width * cellWidth
	level := (meterWidth*b.meter.Percent + 50) / 100
	pixels := make([]byte, 0, width*cellHeight*4)
	for y := 0; y < cellHeight; y++ {
		for x := 0; x < width; x++ {
			u := float64(min(x, width-1-x)) + 0.5
			v := float64(min(y, cellHeight-1-y)) + 0.5
			dx, dy := r-u, r-v
			d := math.Hypot(max(0, dx), max(0, dy)) + min(0, max(dx, dy)) - r
			alpha := min(1.0, max(0.0, 0.5-d))
			rgb := accent
			switch {
			case b.filled || x < 3*cellWidth:
				// Interior cells already have a background, including both
				// sides of the hotkey. Leave the letter itself unobscured.
				if u >= cellWidth {
					alpha = 0
				}
			default:
				rgb = border
				alpha *= min(1.0, max(0.0, 2.5+d))
			}
			if mx := x - b.meter.Start*cellWidth; mx >= 0 && mx < meterWidth && v > 9 {
				const radius = 5.0
				dx := max(0.0, radius-float64(min(mx, meterWidth-1-mx))-0.5)
				alpha = min(1.0, max(0.0, radius+0.5-math.Hypot(dx, cellHeight/2-v)))
				rgb = ink
				if mx >= level {
					rgb = track
					alpha *= opacity
				}
			}
			pixels = append(pixels, byte(rgb>>16), byte(rgb>>8), byte(rgb), byte(math.Round(255*alpha)))
		}
	}
	return pixels
}

// Cache by geometry, theme colors and whole percentages, never by raw counts.
var buttonImages sync.Map

func (b buttonShape) payload() []byte {
	if data, ok := buttonImages.Load(b); ok {
		return data.([]byte)
	}
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	_, _ = writer.Write(b.pixels())
	_ = writer.Close()
	data := make([]byte, base64.StdEncoding.EncodedLen(compressed.Len()))
	base64.StdEncoding.Encode(data, compressed.Bytes())
	buttonImages.Store(b, data)
	return data
}

func ClearButton(index int) string {
	return ansi.KittyGraphics(nil, fmt.Sprintf("a=d,d=I,i=%d,q=2", firstImage+index))
}

func ButtonFrame(index, columns int, t Theme, accent lipgloss.Color, filled bool, meter Meter) string {
	b := buttonShape{columns, t.Border, accent, t.Surface, filled, meter}
	opts := fmt.Sprintf("a=T,i=%d,f=32,o=z,s=%d,v=%d,c=%d,r=1,C=1,q=2,z=1", firstImage+index, columns*cellWidth, cellHeight, columns)
	return ClearButton(index) + ansi.KittyGraphics(b.payload(), opts)
}
