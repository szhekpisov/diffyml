package diffyml

import (
	"strings"
	"testing"
)

func TestParseColor_Hex6(t *testing.T) {
	c, err := ParseColor("#6aa3a5")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 106 || c.G != 163 || c.B != 165 {
		t.Errorf("got RGB(%d,%d,%d), want (106,163,165)", c.R, c.G, c.B)
	}
	if !c.IsCustom {
		t.Error("expected IsCustom=true")
	}
	if c.ANSICode == "" {
		t.Error("expected non-empty ANSICode")
	}
}

func TestParseColor_Hex3(t *testing.T) {
	c, err := ParseColor("#f00")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 255 || c.G != 0 || c.B != 0 {
		t.Errorf("got RGB(%d,%d,%d), want (255,0,0)", c.R, c.G, c.B)
	}
	if !c.IsCustom {
		t.Error("expected IsCustom=true")
	}
}

func TestParseColor_Invalid(t *testing.T) {
	// errSubstr pins the specific error path so the empty / non-hex / bad-hex
	// cases stay distinguishable from each other (mutation testing surfaced
	// equivalent-error-message gaps when only `err != nil` was asserted).
	tests := []struct {
		input     string
		errSubstr string
	}{
		{"", "empty color specification"},
		{"red", "use hex"},
		{"blue", "use hex"},
		{"invalid", "use hex"},
		{"#gg0000", "invalid hex color"},
		{"#00gg00", "invalid hex color"},
		{"#0000gg", "invalid hex color"},
		{"#12345", "expected #rrggbb or #rgb"},
		{"#1234567", "expected #rrggbb or #rgb"},
		{"#xyz", "invalid hex color"},
		{"#0x0", "invalid hex color"},
		{"#00x", "invalid hex color"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			_, err := ParseColor(tt.input)
			if err == nil {
				t.Fatalf("expected error for %q", tt.input)
			}
			if !strings.Contains(err.Error(), tt.errSubstr) {
				t.Errorf("ParseColor(%q) error = %q, want substring %q", tt.input, err.Error(), tt.errSubstr)
			}
		})
	}
}

func TestParseColor_HexCaseInsensitive(t *testing.T) {
	c, err := ParseColor("#FF00FF")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 255 || c.G != 0 || c.B != 255 {
		t.Errorf("got RGB(%d,%d,%d), want (255,0,255)", c.R, c.G, c.B)
	}
}

func TestParseColor_Hex3_Uppercase(t *testing.T) {
	c, err := ParseColor("#F0A")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 255 || c.G != 0 || c.B != 170 {
		t.Errorf("got RGB(%d,%d,%d), want (255,0,170)", c.R, c.G, c.B)
	}
	if !c.IsCustom {
		t.Error("expected IsCustom=true")
	}
}

// TestParseColor_Hex3_AllChannelsNonExtreme exercises the case-3 bit-extraction
// (`int(val>>16)&0xFF, int(val>>8)&0xFF, int(val)&0xFF`) with values where
// every channel is non-zero and below 0xFF. The earlier hex-3 tests use only
// 0x00 / 0xFF channel values, which leaves bitwise mutants (& → |, >> → <<)
// on the high byte indistinguishable from the original. With #abc → 0xAABBCC
// each shift width and mask drop-out is observable.
func TestParseColor_Hex3_AllChannelsNonExtreme(t *testing.T) {
	c, err := ParseColor("#abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 0xAA || c.G != 0xBB || c.B != 0xCC {
		t.Errorf("got RGB(%d,%d,%d), want (170,187,204)", c.R, c.G, c.B)
	}
}

func TestParseColor_Whitespace(t *testing.T) {
	c, err := ParseColor("  #ff0000  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.R != 255 || c.G != 0 || c.B != 0 {
		t.Errorf("got RGB(%d,%d,%d), want (255,0,0)", c.R, c.G, c.B)
	}
}

func TestNearestANSI(t *testing.T) {
	tests := []struct {
		r, g, b int
		want    string
	}{
		{255, 0, 0, colorRed},
		{0, 255, 0, colorGreen},
		{200, 200, 0, colorYellow},
		{0, 200, 200, colorCyan},
		{100, 100, 100, colorGray},
		{240, 240, 240, colorWhite},
		// Blue and magenta
		{0, 0, 200, "\033[34m"},
		{200, 0, 200, "\033[35m"},
		// Teal (#6aa3a5) is closer to gray in RGB distance
		{106, 163, 165, colorGray},
		// Equidistant to white and gray — first match (white) wins
		{178, 178, 178, colorWhite},
	}
	for _, tt := range tests {
		got := nearestANSI(tt.r, tt.g, tt.b)
		if got != tt.want {
			t.Errorf("nearestANSI(%d,%d,%d) = %q, want %q", tt.r, tt.g, tt.b, got, tt.want)
		}
	}
}

func TestCustomColorPalette_ColorCode_Default(t *testing.T) {
	p := DefaultCustomColorPalette()

	if got, want := p.ColorCode(ColorRoleAdded, false), colorGreen; got != want {
		t.Errorf("Added 8-color: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleAdded, true), TrueColorCode(DetailedGreenR, DetailedGreenG, DetailedGreenB); got != want {
		t.Errorf("Added TrueColor: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleRemoved, false), colorRed; got != want {
		t.Errorf("Removed 8-color: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleRemoved, true), TrueColorCode(DetailedRedR, DetailedRedG, DetailedRedB); got != want {
		t.Errorf("Removed TrueColor: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleModified, false), colorYellow; got != want {
		t.Errorf("Modified 8-color: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleModified, true), TrueColorCode(DetailedYellowR, DetailedYellowG, DetailedYellowB); got != want {
		t.Errorf("Modified TrueColor: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleContext, false), colorGray; got != want {
		t.Errorf("Context 8-color: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleContext, true), TrueColorCode(DetailedGrayR, DetailedGrayG, DetailedGrayB); got != want {
		t.Errorf("Context TrueColor: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleDocName, false), colorCyan; got != want {
		t.Errorf("DocName 8-color: got %q, want %q", got, want)
	}
	if got, want := p.ColorCode(ColorRoleDocName, true), TrueColorCode(DetailedDocNameR, DetailedDocNameG, DetailedDocNameB); got != want {
		t.Errorf("DocName TrueColor: got %q, want %q", got, want)
	}
}

func TestCustomColorPalette_ColorCode_Custom(t *testing.T) {
	p := DefaultCustomColorPalette()
	p.Added = &CustomColor{R: 106, G: 163, B: 165, ANSICode: colorCyan, IsCustom: true}

	// Custom color in TrueColor mode
	got := p.ColorCode(ColorRoleAdded, true)
	want := TrueColorCode(106, 163, 165)
	if got != want {
		t.Errorf("Custom Added TrueColor: got %q, want %q", got, want)
	}

	// Custom color in 8-color mode
	got = p.ColorCode(ColorRoleAdded, false)
	if got != colorCyan {
		t.Errorf("Custom Added 8-color: got %q, want %q", got, colorCyan)
	}

	// Non-custom role still uses defaults
	got = p.ColorCode(ColorRoleRemoved, false)
	want = colorRed
	if got != want {
		t.Errorf("Default Removed: got %q, want %q", got, want)
	}
}

func TestCustomColorPalette_EntryPalette_Default(t *testing.T) {
	p := DefaultCustomColorPalette()

	// Default palette should return cached palettes
	got := p.EntryPalette(DiffAdded, true)
	want := entryPalette(DiffAdded, true)
	if got != want {
		t.Error("Default Added TrueColor should return cached palette")
	}

	got = p.EntryPalette(DiffRemoved, false)
	want = entryPalette(DiffRemoved, false)
	if got != want {
		t.Error("Default Removed 8-color should return cached palette")
	}
}

func TestCustomColorPalette_EntryPalette_Custom(t *testing.T) {
	p := DefaultCustomColorPalette()
	p.Added = &CustomColor{R: 106, G: 163, B: 165, ANSICode: colorCyan, IsCustom: true}

	// Custom TrueColor palette should be flat with bold Key
	palette := p.EntryPalette(DiffAdded, true)
	expectedCode := TrueColorCode(106, 163, 165)
	if palette.Scalar != expectedCode {
		t.Errorf("Custom palette Scalar: got %q, want %q", palette.Scalar, expectedCode)
	}
	if palette.Key != styleBold+expectedCode {
		t.Errorf("Custom palette Key: got %q, want %q", palette.Key, styleBold+expectedCode)
	}
	if palette.MultilineText != expectedCode {
		t.Errorf("Custom palette MultilineText: got %q, want %q", palette.MultilineText, expectedCode)
	}
	if palette.Null != expectedCode {
		t.Errorf("Custom palette Null: got %q, want %q", palette.Null, expectedCode)
	}
	if palette.EmptyStructure != expectedCode {
		t.Errorf("Custom palette EmptyStructure: got %q, want %q", palette.EmptyStructure, expectedCode)
	}

	// Custom 8-color palette should be flat
	palette = p.EntryPalette(DiffAdded, false)
	if palette.Scalar != colorCyan {
		t.Errorf("Custom 8-color Scalar: got %q, want %q", palette.Scalar, colorCyan)
	}
	if palette.Key != colorCyan {
		t.Errorf("Custom 8-color Key: got %q, want %q", palette.Key, colorCyan)
	}
}

func TestCustomColorPalette_EntryPalette_CustomRemoved(t *testing.T) {
	p := DefaultCustomColorPalette()
	p.Removed = &CustomColor{R: 112, G: 45, B: 6, ANSICode: colorRed, IsCustom: true}

	// Custom Removed TrueColor
	palette := p.EntryPalette(DiffRemoved, true)
	expectedCode := TrueColorCode(112, 45, 6)
	if palette.Scalar != expectedCode {
		t.Errorf("Custom Removed TrueColor Scalar: got %q, want %q", palette.Scalar, expectedCode)
	}

	// Custom Removed 8-color
	palette = p.EntryPalette(DiffRemoved, false)
	if palette.Scalar != colorRed {
		t.Errorf("Custom Removed 8-color Scalar: got %q, want %q", palette.Scalar, colorRed)
	}
}

func TestCustomColorPalette_ColorForRole_Default(t *testing.T) {
	p := DefaultCustomColorPalette()
	// Invalid role should fall back to Modified
	got := p.ColorCode(ColorRole(99), false)
	want := p.ColorCode(ColorRoleModified, false)
	if got != want {
		t.Errorf("invalid role: got %q, want %q (Modified default)", got, want)
	}
}

func TestCustomColorPalette_EntryPalette_NeutralDefault(t *testing.T) {
	p := DefaultCustomColorPalette()

	// Neutral (non-added, non-removed) should use cached palettes
	got := p.EntryPalette(DiffModified, true)
	want := entryPalette(DiffModified, true)
	if got != want {
		t.Error("Neutral TrueColor should return cached palette")
	}
}

func TestResolvedPalette_Nil(t *testing.T) {
	got := resolvedPalette(nil)
	if got != defaultPalette {
		t.Error("nil opts should return defaultPalette")
	}

	opts := &FormatOptions{}
	got = resolvedPalette(opts)
	if got != defaultPalette {
		t.Error("opts with nil Palette should return defaultPalette")
	}
}

func TestResolvedPalette_Custom(t *testing.T) {
	custom := DefaultCustomColorPalette()
	custom.Added = &CustomColor{R: 1, G: 2, B: 3, ANSICode: colorRed, IsCustom: true}

	opts := &FormatOptions{Palette: custom}
	got := resolvedPalette(opts)
	if got != custom {
		t.Error("opts with custom Palette should return it")
	}
}

func TestCompactFormatter_CustomPalette(t *testing.T) {
	palette := DefaultCustomColorPalette()
	palette.Added = &CustomColor{R: 106, G: 163, B: 165, ANSICode: colorCyan, IsCustom: true}
	palette.Removed = &CustomColor{R: 112, G: 45, B: 6, ANSICode: colorRed, IsCustom: true}

	diffs := []Difference{
		{Type: DiffAdded, Path: DiffPath{"key"}, To: "new"},
		{Type: DiffRemoved, Path: DiffPath{"old"}, From: "gone"},
		{Type: DiffModified, Path: DiffPath{"val"}, From: "a", To: "b"},
	}

	f := &CompactFormatter{}

	// TrueColor mode: custom colors should appear as 24-bit ANSI codes
	opts := &FormatOptions{Color: true, TrueColor: true, Palette: palette}
	out := f.Format(diffs, opts)

	addedCode := TrueColorCode(106, 163, 165)
	removedCode := TrueColorCode(112, 45, 6)

	if !strings.Contains(out, addedCode) {
		t.Errorf("expected custom added TrueColor code %q in output:\n%s", addedCode, out)
	}
	if !strings.Contains(out, removedCode) {
		t.Errorf("expected custom removed TrueColor code %q in output:\n%s", removedCode, out)
	}

	// 8-color mode: custom colors should fall back to nearest ANSI
	opts8 := &FormatOptions{Color: true, TrueColor: false, Palette: palette}
	out8 := f.Format(diffs, opts8)

	if !strings.Contains(out8, colorCyan) {
		t.Errorf("expected custom added ANSI code %q in 8-color output:\n%s", colorCyan, out8)
	}
}

func TestDetailedFormatter_CustomPalette(t *testing.T) {
	palette := DefaultCustomColorPalette()
	palette.Added = &CustomColor{R: 106, G: 163, B: 165, ANSICode: colorCyan, IsCustom: true}
	palette.Removed = &CustomColor{R: 112, G: 45, B: 6, ANSICode: colorRed, IsCustom: true}

	diffs := []Difference{
		{Type: DiffAdded, Path: DiffPath{"key"}, To: "new-value"},
		{Type: DiffRemoved, Path: DiffPath{"old"}, From: "removed-value"},
	}

	f := &DetailedFormatter{}
	opts := &FormatOptions{Color: true, TrueColor: true, Palette: palette}
	out := f.Format(diffs, opts)

	addedCode := TrueColorCode(106, 163, 165)
	removedCode := TrueColorCode(112, 45, 6)

	if !strings.Contains(out, addedCode) {
		t.Errorf("expected custom added TrueColor code %q in detailed output:\n%s", addedCode, out)
	}
	if !strings.Contains(out, removedCode) {
		t.Errorf("expected custom removed TrueColor code %q in detailed output:\n%s", removedCode, out)
	}
}
