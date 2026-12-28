// color_custom.go - User-customizable color overrides.
//
// CustomColorPalette layers user-supplied hex colors on top of the built-in
// ANSI/true-color defaults defined in color.go. Includes hex parsing
// (ParseColor) and 8-color ANSI fallback (nearestANSI) for terminals
// without true-color support.
package diffyml

import (
	"fmt"
	"strconv"
	"strings"
)

// colorRole represents a semantic color role in diff output.
type colorRole int

const (
	colorRoleAdded colorRole = iota
	colorRoleRemoved
	colorRoleModified
	colorRoleContext
	colorRoleDocName
)

// CustomColor holds a parsed custom color specification.
type CustomColor struct {
	R, G, B  int
	ANSICode string
	IsCustom bool
}

// CustomColorPalette holds user-customizable colors for each semantic role.
// Any nil field falls back to the corresponding built-in default color.
type CustomColorPalette struct {
	Added    *CustomColor
	Removed  *CustomColor
	Modified *CustomColor
	Context  *CustomColor
	DocName  *CustomColor
}

// DefaultCustomColorPalette returns a palette with the built-in default colors.
func DefaultCustomColorPalette() *CustomColorPalette {
	return &CustomColorPalette{
		Added:    &CustomColor{R: detailedGreenR, G: detailedGreenG, B: detailedGreenB, ANSICode: colorGreen},
		Removed:  &CustomColor{R: detailedRedR, G: detailedRedG, B: detailedRedB, ANSICode: colorRed},
		Modified: &CustomColor{R: detailedYellowR, G: detailedYellowG, B: detailedYellowB, ANSICode: colorYellow},
		Context:  &CustomColor{R: detailedGrayR, G: detailedGrayG, B: detailedGrayB, ANSICode: colorGray},
		DocName:  &CustomColor{R: detailedDocNameR, G: detailedDocNameG, B: detailedDocNameB, ANSICode: colorCyan},
	}
}

var defaultPalette = DefaultCustomColorPalette()

func (p *CustomColorPalette) colorForRole(role colorRole) *CustomColor {
	var c *CustomColor
	switch role {
	case colorRoleAdded:
		c = p.Added
	case colorRoleRemoved:
		c = p.Removed
	case colorRoleModified:
		c = p.Modified
	case colorRoleContext:
		c = p.Context
	case colorRoleDocName:
		c = p.DocName
	default:
		c = p.Modified
	}
	if c == nil {
		return defaultPalette.colorForRole(role)
	}
	return c
}

// colorCode returns the ANSI escape string for a color role, using 24-bit
// true color when useTrueColor is true or the 8-color ANSI fallback otherwise.
func (p *CustomColorPalette) colorCode(role colorRole, useTrueColor bool) string {
	c := p.colorForRole(role)
	if useTrueColor {
		return trueColorCode(c.R, c.G, c.B)
	}
	return c.ANSICode
}

// entryPalette returns the YAML color palette for rendering diff entry values.
// For default colors, returns the existing cached palettes (zero allocation).
// For custom colors, builds a flat palette using the custom color.
func (p *CustomColorPalette) entryPalette(diffType DiffType, useTrueColor bool) *yamlColorPalette {
	var c *CustomColor
	switch diffType {
	case DiffAdded:
		c = p.Added
	case DiffRemoved:
		c = p.Removed
	default:
		return entryPalette(diffType, useTrueColor)
	}

	if c == nil || !c.IsCustom {
		return entryPalette(diffType, useTrueColor)
	}

	if useTrueColor {
		code := trueColorCode(c.R, c.G, c.B)
		return &yamlColorPalette{
			Key:            styleBold + code,
			Scalar:         code,
			MultilineText:  code,
			Null:           code,
			EmptyStructure: code,
		}
	}
	return flatPalette(c.ANSICode)
}

// resolvedPalette returns the custom palette from opts, or the default palette if nil.
func resolvedPalette(opts *FormatOptions) *CustomColorPalette {
	if opts != nil && opts.Palette != nil {
		return opts.Palette
	}
	return defaultPalette
}

// ParseColor parses a color specification string.
// Supports hex formats: #rrggbb and #rgb.
func ParseColor(s string) (*CustomColor, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty color specification")
	}

	if !strings.HasPrefix(s, "#") {
		return nil, fmt.Errorf("invalid color %q: use hex (#rrggbb or #rgb)", s)
	}

	hex := s[1:]
	var ri, gi, bi int
	switch len(hex) {
	case 3:
		val, err := strconv.ParseUint(string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}), 16, 24)
		if err != nil {
			return nil, fmt.Errorf("invalid hex color %q", s)
		}
		ri, gi, bi = int(val>>16)&0xFF, int(val>>8)&0xFF, int(val)&0xFF
	case 6:
		val, err := strconv.ParseUint(hex, 16, 24)
		if err != nil {
			return nil, fmt.Errorf("invalid hex color %q", s)
		}
		ri, gi, bi = int(val>>16)&0xFF, int(val>>8)&0xFF, int(val)&0xFF
	default:
		return nil, fmt.Errorf("invalid hex color %q: expected #rrggbb or #rgb", s)
	}

	return &CustomColor{
		R: ri, G: gi, B: bi,
		ANSICode: nearestANSI(ri, gi, bi),
		IsCustom: true,
	}, nil
}

// ansiColorRef maps an ANSI code to approximate RGB values for nearest-match.
type ansiColorRef struct {
	code    string
	r, g, b int
}

var ansiColorRefs = []ansiColorRef{
	{colorRed, 205, 0, 0},
	{colorGreen, 0, 205, 0},
	{colorYellow, 205, 205, 0},
	{"\033[34m", 0, 0, 238},
	{"\033[35m", 205, 0, 205},
	{colorCyan, 0, 205, 205},
	{colorWhite, 229, 229, 229},
	{colorGray, 127, 127, 127},
}

// nearestANSI returns the nearest 8-color ANSI code for an RGB value
// using squared Euclidean distance.
func nearestANSI(r, g, b int) string {
	best := ansiColorRefs[0].code
	bestDist := colorDistSq(r, g, b, ansiColorRefs[0])
	for _, c := range ansiColorRefs[1:] {
		if dist := colorDistSq(r, g, b, c); dist < bestDist {
			bestDist = dist
			best = c.code
		}
	}
	return best
}

func colorDistSq(r, g, b int, c ansiColorRef) int {
	dr := r - c.r
	dg := g - c.g
	db := b - c.b
	return dr*dr + dg*dg + db*db
}
