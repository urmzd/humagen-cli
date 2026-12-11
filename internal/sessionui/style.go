package sessionui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	colorful "github.com/lucasb-eyer/go-colorful"
)

// The Humagen mark is four rounded squares on a 2 by 2 grid. In a terminal
// cell is twice as tall as it is wide, so a square is two columns by one
// row, and the gap between the rows is half a row.
var markLines = []string{
	"██ ██",
	"▄▄ ▄▄",
	"▀▀ ▀▀",
}

// markCell is the mark in one cell: four dots of a braille cell.
const markCell = "⠶"

// thinkingFrames move the mark as the console's "thinking" motion does: one
// square is larger than the others, and the larger place goes round
// clockwise. In a braille cell the larger square is two dots instead of one.
var thinkingFrames = []string{"⠷", "⠾", "⢶", "⡶"}

// oklch is a color the console names in OKLCH, as a terminal hex color.
func oklch(l, c, h float64) string {
	return colorful.OkLch(l, c, h).Clamped().Hex()
}

// adaptive is one OKLCH color tuned for light and dark terminals, as the
// console tunes its mode colors.
func adaptive(lightL, darkL, c, h float64) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: oklch(lightL, c, h), Dark: oklch(darkL, c, h)}
}

// The console's palette: neutral text and borders, its red accent, and its
// brand yellow and green. Hues are the console's (theme.css).
var (
	colorMuted   = adaptive(0.45, 0.72, 0, 0)
	colorBorder  = adaptive(0.86, 0.36, 0, 0)
	colorAccent  = adaptive(0.50, 0.70, 0.17, 27)
	colorWarning = adaptive(0.55, 0.80, 0.12, 88)
	colorSuccess = adaptive(0.50, 0.75, 0.13, 152)
	colorDanger  = adaptive(0.50, 0.70, 0.16, 27)
)

var (
	styleMuted   = lipgloss.NewStyle().Foreground(colorMuted)
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleAccent  = lipgloss.NewStyle().Foreground(colorAccent)
	styleWarning = lipgloss.NewStyle().Foreground(colorWarning)
	styleSuccess = lipgloss.NewStyle().Foreground(colorSuccess)
	styleDanger  = lipgloss.NewStyle().Foreground(colorDanger)
	styleRule    = lipgloss.NewStyle().Foreground(colorBorder)
	stylePanel   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorBorder).Padding(0, 1)
	styleDock    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorWarning).Padding(0, 1)
	stylePerson  = lipgloss.NewStyle().Foreground(colorMuted)
	styleSelect  = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
)

// pill is a short status in reverse video, as the console shows status as a
// pill and not as more words.
func pill(text string, color lipgloss.TerminalColor) string {
	return lipgloss.NewStyle().Foreground(color).Reverse(true).Render(" " + text + " ")
}

// agentColor is an agent's console hue as a terminal color.
func agentColor(hue float64, ok bool) lipgloss.TerminalColor {
	if !ok {
		return lipgloss.NoColor{}
	}
	return adaptive(0.50, 0.74, 0.13, math.Mod(hue+360, 360))
}

// rule is a horizontal line across width columns.
func rule(width int) string {
	if width < 1 {
		width = 1
	}
	return styleRule.Render(strings.Repeat("─", width))
}
