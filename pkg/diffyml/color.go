// color.go - Terminal color detection and built-in ANSI escape codes.
//
// Detects terminal capabilities (color, true color, width) from environment.
// Provides ANSI color codes and the built-in YAML palettes used for diff
// output highlighting. User-customizable overrides live in color_custom.go.
// Key types: ColorMode, ColorConfig.
package diffyml

import (
	"fmt"
	"os"
	"strings"
)

// ColorMode represents the color output mode.
type ColorMode int

const (
	// ColorModeAuto automatically detects terminal capability.
	ColorModeAuto ColorMode = iota
	// ColorModeAlways always enables color output.
	ColorModeAlways
	// ColorModeNever always disables color output.
	ColorModeNever
)

// ParseColorMode parses a color mode string (always, never, auto).
// Empty string defaults to auto.
func ParseColorMode(s string) (ColorMode, error) {
	switch strings.ToLower(s) {
	case "", "auto":
		return ColorModeAuto, nil
	case "always":
		return ColorModeAlways, nil
	case "never":
		return ColorModeNever, nil
	default:
		return ColorModeAuto, fmt.Errorf("invalid color mode %q, valid modes: always, never, auto", s)
	}
}

// resolveColorMode determines if color should be enabled based on mode and terminal state.
func resolveColorMode(mode ColorMode, isTerminal bool) bool {
	switch mode {
	case ColorModeAlways:
		return true
	case ColorModeNever:
		return false
	case ColorModeAuto:
		return isTerminal
	default:
		return isTerminal
	}
}

// stdoutStatFn is an injectable function for os.Stdout.Stat(), enabling
// terminal-mode mocking in tests without a real TTY.
var stdoutStatFn = func() (os.FileInfo, error) {
	return os.Stdout.Stat()
}

// isTerminal checks if stdout is a terminal.
func isTerminal() bool {
	stat, err := stdoutStatFn()
	if err != nil {
		return false
	}
	// Check if it's a character device (terminal)
	return (stat.Mode() & os.ModeCharDevice) != 0
}

// ColorConfig holds color and terminal configuration.
type ColorConfig struct {
	mode       ColorMode
	trueColor  bool
	isTerminal bool
}

// NewColorConfig creates a new color configuration.
func NewColorConfig(mode ColorMode, trueColor bool) *ColorConfig {
	return &ColorConfig{
		mode:       mode,
		trueColor:  trueColor,
		isTerminal: false, // Default; populated by DetectTerminal
	}
}

// DetectTerminal automatically detects if stdout is a terminal.
func (c *ColorConfig) DetectTerminal() {
	c.isTerminal = isTerminal()
}

// shouldUseColor returns whether color output should be used.
func (c *ColorConfig) shouldUseColor() bool {
	return resolveColorMode(c.mode, c.isTerminal)
}

// shouldUseTrueColor returns whether 24-bit true color should be used.
// trueColor is only set for "always" mode, so the explicit request is honored.
func (c *ColorConfig) shouldUseTrueColor() bool {
	return c.trueColor
}

// ToFormatOptions applies the color config to FormatOptions.
func (c *ColorConfig) ToFormatOptions(opts *FormatOptions) {
	if opts == nil {
		return
	}
	opts.Color = c.shouldUseColor()
	opts.TrueColor = c.shouldUseTrueColor()
}

// Detailed color palette constants (24-bit RGB values)
const (
	// detailedYellowR, detailedYellowG, detailedYellowB - Yellow for change indicators
	detailedYellowR, detailedYellowG, detailedYellowB = 199, 196, 63
	// detailedRedR, detailedRedG, detailedRedB - Red for removed values
	detailedRedR, detailedRedG, detailedRedB = 185, 49, 27
	// detailedGreenR, detailedGreenG, detailedGreenB - Green for added values
	detailedGreenR, detailedGreenG, detailedGreenB = 88, 191, 56
	// detailedGrayR, detailedGrayG, detailedGrayB - Gray for context lines
	detailedGrayR, detailedGrayG, detailedGrayB = 105, 105, 105
	// detailedDocNameR, detailedDocNameG, detailedDocNameB - Light steel blue for document identifiers
	detailedDocNameR, detailedDocNameG, detailedDocNameB = 176, 196, 222
)

// ANSI color codes (8-color fallback)
const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorCyan   = "\033[36m"
	colorWhite  = "\033[37m"
	colorGray   = "\033[90m" // Bright black
)

// ANSI style codes (bold, italic)
const (
	styleBold      = "\033[1m"
	styleBoldOff   = "\033[22m"
	styleItalic    = "\033[3m"
	styleItalicOff = "\033[23m"
)

// trueColorCode returns an ANSI escape sequence for 24-bit RGB color.
// RGB values are clamped to the valid range [0, 255].
func trueColorCode(r, g, b int) string {
	r = clamp(r, 0, 255)
	g = clamp(g, 0, 255)
	b = clamp(b, 0, 255)
	return fmt.Sprintf("\033[38;2;%d;%d;%dm", r, g, b)
}

// colorStart returns the ANSI color code if color is enabled, empty string otherwise.
func colorStart(opts *FormatOptions, code string) string {
	if opts.Color {
		return code
	}
	return ""
}

// colorEnd returns the ANSI reset code if color is enabled, empty string otherwise.
func colorEnd(opts *FormatOptions) string {
	if opts.Color {
		return colorReset
	}
	return ""
}

// yamlColorPalette holds per-element color codes for YAML syntax highlighting.
// Each field is a pre-computed ANSI escape string. In TrueColor mode, fields
// have distinct shades; in 8-color mode, all fields share the same ANSI code.
type yamlColorPalette struct {
	Key            string // Map keys, key-only lines, and structured list "- " prefixes
	Scalar         string // String, bool, int, float values
	MultilineText  string // Block literal content lines
	Null           string // nil/null values
	EmptyStructure string // Empty maps {} and empty lists []
}

// scalarColor returns the color for a scalar value, using Null for nil values.
func (p *yamlColorPalette) scalarColor(val any) string {
	if val == nil {
		return p.Null
	}
	return p.Scalar
}

// Cached palettes (computed once). TrueColor palettes use per-element shading;
// flat palettes use a single ANSI code for all elements.
var (
	cachedGreenPalette = &yamlColorPalette{
		Key:            styleBold + trueColorCode(50, 170, 100),
		Scalar:         trueColorCode(130, 230, 100),
		MultilineText:  trueColorCode(140, 200, 95),
		Null:           trueColorCode(100, 155, 115),
		EmptyStructure: trueColorCode(80, 135, 95),
	}
	cachedRedPalette = &yamlColorPalette{
		Key:            styleBold + trueColorCode(210, 80, 70),
		Scalar:         trueColorCode(245, 140, 110),
		MultilineText:  trueColorCode(230, 155, 120),
		Null:           trueColorCode(195, 140, 130),
		EmptyStructure: trueColorCode(170, 120, 110),
	}
	cachedFlatGreen = flatPalette(colorGreen)
	cachedFlatRed   = flatPalette(colorRed)
	// Neutral palette for unexpected DiffTypes — renders as white so it's
	// visually distinct from additions (green) and removals (red).
	cachedNeutralPalette = &yamlColorPalette{
		Key:            styleBold + trueColorCode(200, 200, 200),
		Scalar:         trueColorCode(220, 220, 220),
		MultilineText:  trueColorCode(210, 210, 210),
		Null:           trueColorCode(180, 180, 180),
		EmptyStructure: trueColorCode(170, 170, 170),
	}
	cachedFlatNeutral = flatPalette(colorWhite)
)

func flatPalette(code string) *yamlColorPalette {
	return &yamlColorPalette{
		Key: code, Scalar: code, MultilineText: code,
		Null: code, EmptyStructure: code,
	}
}

// entryPalette returns the color palette for rendering diff entries.
// Always returns a non-nil palette: TrueColor mode gets per-element shading,
// 8-color mode gets a flat palette where all fields share the same ANSI code.
func entryPalette(diffType DiffType, useTrueColor bool) *yamlColorPalette {
	switch diffType {
	case DiffAdded:
		if useTrueColor {
			return cachedGreenPalette
		}
		return cachedFlatGreen
	case DiffRemoved:
		if useTrueColor {
			return cachedRedPalette
		}
		return cachedFlatRed
	default:
		// Neutral palette — reached for DiffUnchanged entry batches (inverse mode).
		// DiffModified and DiffOrderChanged route through formatChangeDescriptor,
		// not renderEntryValue, so they never land here.
		if useTrueColor {
			return cachedNeutralPalette
		}
		return cachedFlatNeutral
	}
}

// DetectTrueColorSupport checks if the terminal supports 24-bit color
// via the COLORTERM environment variable (standard detection method).
func DetectTrueColorSupport() bool {
	ct := os.Getenv("COLORTERM")
	return ct == "truecolor" || ct == "24bit"
}

// clamp restricts a value to the range [lo, hi].
func clamp(val, lo, hi int) int {
	return max(lo, min(val, hi))
}
