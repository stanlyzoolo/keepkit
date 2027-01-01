package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Preset adds a display name and a terminal canvas to the semantic colors.
// KeepKit inherits the terminal background, as it did before the picker.
type Preset struct {
	Name       string
	Light      bool
	Background lipgloss.Color
	Syntax     string
	Theme      Theme
}

var Presets = [...]Preset{
	{Name: "KeepKit", Theme: Default},
	{Name: "Gruvbox Dark", Syntax: "gruvbox", Background: "#282828", Theme: Theme{
		Accent: "#fe8019", Signal: "#fabd2f", Ok: "#b8bb26", Danger: "#fb4934", Link: "#95bdb0",
		Emphasis: "#fbf1c7", Text: "#ebdbb2", Dim: "#bdae93", Border: "#7c6f64", Surface: "#32302f", SignalDim: "#806323",
	}},
	{Name: "Nord", Syntax: "nord", Background: "#2e3440", Theme: Theme{
		Accent: "#88c0d0", Signal: "#ebcb8b", Ok: "#a3be8c", Danger: "#bf616a", Link: "#9dbdd9",
		Emphasis: "#eceff4", Text: "#e5e9f0", Dim: "#c0c9d8", Border: "#64738a", Surface: "#3b4252", SignalDim: "#635a47",
	}},
	{Name: "Catppuccin Mocha", Syntax: "catppuccin-mocha", Background: "#1e1e2e", Theme: Theme{
		Accent: "#cba6f7", Signal: "#fab387", Ok: "#a6e3a1", Danger: "#f38ba8", Link: "#89b4fa",
		Emphasis: "#cdd6f4", Text: "#bac2de", Dim: "#a6adc8", Border: "#6c7086", Surface: "#313244", SignalDim: "#75614e",
	}},
	{Name: "Dracula", Syntax: "dracula", Background: "#282a36", Theme: Theme{
		Accent: "#ff79c6", Signal: "#f1fa8c", Ok: "#50fa7b", Danger: "#ff5555", Link: "#8be9fd",
		Emphasis: "#f8f8f2", Text: "#e8e8f2", Dim: "#abb4d8", Border: "#6272a4", Surface: "#343746", SignalDim: "#75674e",
	}},
	{Name: "Tokyo Night", Syntax: "tokyonight-night", Background: "#1a1b26", Theme: Theme{
		Accent: "#7aa2f7", Signal: "#e0af68", Ok: "#9ece6a", Danger: "#f7768e", Link: "#7dcfff",
		Emphasis: "#c0caf5", Text: "#a9b1d6", Dim: "#99a4ce", Border: "#565f89", Surface: "#292e42", SignalDim: "#685338",
	}},
	{Name: "Kanagawa Wave", Syntax: "nordic", Background: "#1f1f28", Theme: Theme{
		Accent: "#7fb4ca", Signal: "#e6c384", Ok: "#98bb6c", Danger: "#e46876", Link: "#95afe5",
		Emphasis: "#dcd7ba", Text: "#c8c093", Dim: "#b8b4d0", Border: "#54546d", Surface: "#2a2a37", SignalDim: "#685b40",
	}},
	{Name: "One Dark", Syntax: "onedark", Background: "#282c34", Theme: Theme{
		Accent: "#61afef", Signal: "#e5c07b", Ok: "#98c379", Danger: "#e06c75", Link: "#71c4cd",
		Emphasis: "#dce0e7", Text: "#abb2bf", Dim: "#a3aab7", Border: "#5c6370", Surface: "#31353f", SignalDim: "#705b42",
	}},
	{Name: "Rosé Pine Dawn", Syntax: "rose-pine-dawn", Light: true, Background: "#faf4ed", Theme: Theme{
		Accent: "#93425e", Signal: "#875100", Ok: "#22645e", Danger: "#b4637a", Link: "#286983",
		Emphasis: "#464261", Text: "#464261", Dim: "#655f7f", Border: "#9893a5", Surface: "#f2e9e1", SignalDim: "#e7cbaa",
	}},
	{Name: "Solarized Light", Syntax: "solarized-light", Light: true, Background: "#fdf6e3", Theme: Theme{
		Accent: "#166aa5", Signal: "#994010", Ok: "#556606", Danger: "#dc322f", Link: "#52579d",
		Emphasis: "#002b36", Text: "#073642", Dim: "#50636a", Border: "#93a1a1", Surface: "#eee8d5", SignalDim: "#e1c68e",
	}},
	{Name: "GitHub Light", Syntax: "github", Light: true, Background: "#ffffff", Theme: Theme{
		Accent: "#075fc1", Signal: "#7d4e00", Ok: "#116329", Danger: "#cf222e", Link: "#0550ae",
		Emphasis: "#1f2328", Text: "#393f46", Dim: "#59636e", Border: "#c8d1da", Surface: "#eff2f5", SignalDim: "#f4ceb0",
	}},
}

func (p Preset) Swatch() string {
	var swatch strings.Builder
	for _, c := range []lipgloss.Color{p.Theme.Surface, p.Theme.Accent, p.Theme.Signal, p.Theme.Ok, p.Theme.Link} {
		swatch.WriteString(lipgloss.NewStyle().Background(c).Render("  "))
	}
	return swatch.String()
}

func PresetIndex(name string) int {
	for i, p := range Presets {
		if p.Name == name {
			return i
		}
	}
	return 0
}

// Paint restores the preset after each styled span. A terminal renders only
// changed rows, so each row must also start and end with independent colors.
// This never changes the terminal's own default colors.
func (p Preset) Paint(frame string) string {
	profile := lipgloss.ColorProfile()
	if p.Background == "" || profile == termenv.Ascii {
		return frame
	}
	const reset = "\x1b[0m"
	fg := "\x1b[" + profile.Color(string(p.Theme.Text)).Sequence(false) + "m"
	bg := "\x1b[" + profile.Color(string(p.Background)).Sequence(true) + "m"
	base := fg + bg
	restore := strings.NewReplacer(
		reset, reset+base, "\x1b[m", reset+base,
		"\x1b[39m", fg, "\x1b[49m", bg,
		"\n", reset+"\n"+base,
	)
	return base + restore.Replace(frame) + reset
}
