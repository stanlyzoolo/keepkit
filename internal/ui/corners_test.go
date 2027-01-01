package ui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestButtonOutlineAndFill(t *testing.T) {
	for _, p := range Presets {
		for _, cols := range []int{3, 8, 12, 15} {
			w := cols * cellWidth
			at := func(data []byte, x, y int) byte { return data[4*(y*w+x)+3] }
			outline := buttonShape{columns: cols, border: p.Theme.Border, accent: p.Theme.Accent}.pixels()
			fill := buttonShape{columns: cols, border: p.Theme.Border, accent: p.Theme.Accent, filled: true}.pixels()
			for _, pixels := range [][]byte{outline, fill} {
				if at(pixels, 0, 0) != 0 || at(pixels, 0, cellHeight/2) != 255 || at(pixels, w-1, cellHeight/2) != 255 {
					t.Fatal("missing rounded ends", p.Name)
				}
			}
			if at(outline, cellWidth/2, cellHeight/2) != 255 || at(outline, cellWidth+4, cellHeight/2) != 0 {
				t.Fatal("key cap must be filled and text visible")
			}
			if cols > 3 && (at(outline, 3*cellWidth, 0) != 255 || at(outline, 3*cellWidth, cellHeight/2) != 0) {
				t.Fatal("label needs a continuous border and transparent interior")
			}
			if at(fill, cellWidth/2, cellHeight/2) != 255 || at(fill, cellWidth+4, cellHeight/2) != 0 {
				t.Fatal("hover must fill the ends without obscuring text")
			}
			if lipgloss.Width(ButtonFrame(0, cols, p.Theme, p.Theme.Accent, false, Meter{})) != 0 {
				t.Fatal("image consumed a text cell")
			}
		}
	}
}

func TestMeterTrackAndFill(t *testing.T) {
	for _, p := range Presets {
		for _, hover := range []bool{false, true} {
			b := buttonShape{columns: 24, accent: p.Theme.Accent, border: p.Theme.Border, surface: p.Theme.Surface, filled: hover,
				meter: Meter{Start: 8, Width: 10, Percent: 30, Color: p.Theme.Signal}}
			pixels := b.pixels()
			alpha := func(x, y int) byte {
				return pixels[4*(y*b.columns*cellWidth+x)+3]
			}
			start, end := 8*cellWidth, 18*cellWidth
			mid := cellHeight / 2
			for x := start; x < end; x++ {
				a := alpha(x, mid)
				// Rounded caps are antialiased even on the center scanline.
				if (a >= 240) != (x < 11*cellWidth) || a == 0 {
					t.Fatalf("%s hover=%v: incorrect fill at %d", p.Name, hover, x)
				}
			}
			if alpha(start-1, mid) != 0 || alpha(end, mid) != 0 || alpha(start, mid-5) != 0 || alpha(start+10, mid-5) == 0 {
				t.Fatal("usage meter must have rounded ends and leave the label clear")
			}
		}
	}
}
