package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestPresetCanvasResetsPerRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.Ascii} {
		lipgloss.SetColorProfile(profile)
		for i, p := range Presets {
			if PresetIndex(p.Name) != i {
				t.Fatalf("duplicate preset %q", p.Name)
			}
			frame := "body " + NewStyles(p.Theme).Accent.Render("key") + " text\nnext"
			got := p.Paint(frame)
			if StripANSI(got) != "body key text\nnext" {
				t.Fatalf("%s changed the text", p.Name)
			}
			if i == 0 || profile == termenv.Ascii {
				if frame != got {
					t.Fatalf("unexpected canvas for %s", p.Name)
				}
				continue
			}
			bg := "\x1b[" + profile.Color(string(p.Background)).Sequence(true) + "m"
			for _, line := range strings.Split(got, "\n") {
				if !strings.Contains(line, bg) || !strings.HasSuffix(line, "\x1b[0m") {
					t.Fatalf("%s row lacks background or terminal reset: %q", p.Name, line)
				}
			}
			if !strings.Contains(got, bg+" text") {
				t.Fatalf("%s lost background after key", p.Name)
			}
		}
	}
}
