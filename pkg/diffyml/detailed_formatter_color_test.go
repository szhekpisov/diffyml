package diffyml

import (
	"strings"
	"testing"
	"time"
)

// Basic color coding tests

func TestDetailedFormatter_ColorEnabled_AdditionGreen(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffAdded, To: "newItem"},
	}

	output := f.Format(diffs, opts)
	// Addition symbol and value should be colored green
	if !strings.Contains(output, "\033[32m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected green color code for addition, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_RemovalRed(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffRemoved, From: "oldItem"},
	}

	output := f.Format(diffs, opts)
	// Removal symbol and value should be colored red
	if !strings.Contains(output, "\033[31m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected red color code for removal, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ModificationYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Modification descriptor should be colored yellow
	if !strings.Contains(output, "\033[33m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected yellow color code for modification descriptor, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ModificationValues(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Old value line should be red, new value line should be green
	if !strings.Contains(output, "\033[31m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected red color code for old value in modification, got: %q", output)
	}
	if !strings.Contains(output, "\033[32m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected green color code for new value in modification, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ContextGray(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	from := "aaa\nbbb\nccc"
	to := "aaa\nBBB\nccc"

	diffs := []Difference{
		{Path: DiffPath{"text"}, Type: DiffModified, From: from, To: to},
	}

	output := f.Format(diffs, opts)
	// Context lines should be in gray
	if !strings.Contains(output, "\033[90m") && !strings.Contains(output, "\033[38;2;105;105;105m") {
		t.Errorf("expected gray color code for context lines, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ResetCodes(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Should contain reset codes
	if !strings.Contains(output, "\033[0m") {
		t.Errorf("expected color reset codes in colored output, got: %q", output)
	}
}

func TestDetailedFormatter_ColorDisabled_NoAnsiCodes(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false

	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffAdded, To: "newItem"},
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
		{Path: DiffPath{"old", "key"}, Type: DiffRemoved, From: "value"},
	}

	output := f.Format(diffs, opts)
	// Should not contain any ANSI escape codes
	if strings.Contains(output, "\033[") {
		t.Errorf("expected no ANSI codes when color is disabled, got: %q", output)
	}
}

// TrueColor tests

func TestDetailedFormatter_TrueColor_AdditionGreen(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true

	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffAdded, To: "newItem"},
	}

	output := f.Format(diffs, opts)
	// Scalar list entry uses palette scalar color
	expectedScalar := cachedGreenPalette.Scalar
	if !strings.Contains(output, expectedScalar) {
		t.Errorf("expected palette scalar green %q for addition, got: %q", expectedScalar, output)
	}
}

func TestDetailedFormatter_TrueColor_RemovalRed(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true

	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffRemoved, From: "oldItem"},
	}

	output := f.Format(diffs, opts)
	// Scalar list entry uses palette scalar color
	expectedScalar := cachedRedPalette.Scalar
	if !strings.Contains(output, expectedScalar) {
		t.Errorf("expected palette scalar red %q for removal, got: %q", expectedScalar, output)
	}
}

func TestDetailedFormatter_TrueColor_ModificationYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Should use detailed true color yellow (199, 196, 63)
	expectedTrueColor := "\033[38;2;199;196;63m"
	if !strings.Contains(output, expectedTrueColor) {
		t.Errorf("expected true color yellow %q for modification, got: %q", expectedTrueColor, output)
	}
}

func TestDetailedFormatter_ColorEnabled_OrderChangeYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"items"}, Type: DiffOrderChanged, From: []any{"a", "b"}, To: []any{"b", "a"}},
	}

	output := f.Format(diffs, opts)
	// Order change descriptor should be yellow
	if !strings.Contains(output, "\033[33m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected yellow color for order change, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_TypeChangeYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
	}

	output := f.Format(diffs, opts)
	// Type change descriptor should be yellow
	if !strings.Contains(output, "\033[33m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected yellow color for type change descriptor, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_MultilineDiffColors(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	from := "aaa\nbbb\nccc"
	to := "aaa\nBBB\nccc"

	diffs := []Difference{
		{Path: DiffPath{"text"}, Type: DiffModified, From: from, To: to},
	}

	output := f.Format(diffs, opts)
	// Should contain green (for additions), red (for deletions), and gray (for context)
	hasGreen := strings.Contains(output, "\033[32m") || strings.Contains(output, "\033[38;2;88;191;56m")
	hasRed := strings.Contains(output, "\033[31m") || strings.Contains(output, "\033[38;2;185;49;27m")
	if !hasGreen {
		t.Errorf("expected green color for additions in multiline diff, got: %q", output)
	}
	if !hasRed {
		t.Errorf("expected red color for deletions in multiline diff, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_WhitespaceChangeYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	diffs := []Difference{
		{Path: DiffPath{"key"}, Type: DiffModified, From: "hello world", To: "hello  world"},
	}

	output := f.Format(diffs, opts)
	// Whitespace change descriptor should be yellow
	if !strings.Contains(output, "\033[33m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected yellow color for whitespace change descriptor, got: %q", output)
	}
}

// Bold path headings

func TestDetailedFormatter_ColorEnabled_BoldPathHeading(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Path heading should contain bold escape code
	if !strings.Contains(output, styleBold+"config.timeout"+colorReset) {
		t.Errorf("expected bold path heading, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_BoldRootLevel(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: nil, Type: DiffModified, From: "old", To: "new"},
	}

	output := f.Format(diffs, opts)
	// Root-level heading should also be bold
	if !strings.Contains(output, styleBold+"(root level)"+colorReset) {
		t.Errorf("expected bold root-level heading, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_BoldGoPatchRoot(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true
	opts.UseGoPatchStyle = true

	diffs := []Difference{
		{Path: nil, Type: DiffModified, From: "old", To: "new"},
	}

	output := f.Format(diffs, opts)
	// "/" root heading should be bold in go-patch mode
	if !strings.Contains(output, styleBold+"/"+colorReset) {
		t.Errorf("expected bold '/' root heading in go-patch mode, got: %q", output)
	}
}

func TestDetailedFormatter_ColorDisabled_NoBoldPathHeading(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
	}

	output := f.Format(diffs, opts)
	// Should not contain any ANSI codes
	if strings.Contains(output, "\033[") {
		t.Errorf("expected no ANSI codes when color disabled, got: %q", output)
	}
}

// Italic type names

func TestDetailedFormatter_ColorEnabled_ItalicTypeNames(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
	}

	output := f.Format(diffs, opts)
	// Type names should be wrapped in italic escape codes within the yellow descriptor
	if !strings.Contains(output, styleItalic+"int"+styleItalicOff) {
		t.Errorf("expected italic 'int' type name, got: %q", output)
	}
	if !strings.Contains(output, styleItalic+"string"+styleItalicOff) {
		t.Errorf("expected italic 'string' type name, got: %q", output)
	}
}

func TestDetailedFormatter_ColorDisabled_NoItalicTypeNames(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
	}

	output := f.Format(diffs, opts)
	// Should contain plain type names without italic
	if !strings.Contains(output, "from int to string") {
		t.Errorf("expected plain type names, got: %q", output)
	}
	if strings.Contains(output, "\033[3m") {
		t.Errorf("expected no italic codes when color disabled, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ItalicPreservesYellow(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
	}

	output := f.Format(diffs, opts)
	// The descriptor line should use styleItalicOff (not colorReset) to preserve yellow
	if strings.Contains(output, styleItalic+"int"+colorReset) {
		t.Errorf("italic type name should use styleItalicOff, not colorReset, to preserve yellow context")
	}
}

// Colored entry values

func TestDetailedFormatter_ColorEnabled_EntryValueColored(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "name", "port")
	om.Values["name"] = "nginx"
	om.Values["port"] = 80

	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: om},
	}

	output := f.Format(diffs, opts)
	// Key and value should be colored separately (both green in 8-color mode)
	addedColor := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, false)
	if !strings.Contains(output, addedColor+"    - name:"+colorReset+addedColor+" nginx") {
		t.Errorf("expected green colored '- name:' + ' nginx', got: %q", output)
	}
	if !strings.Contains(output, addedColor+"      port:"+colorReset+addedColor+" 80") {
		t.Errorf("expected green colored 'port:' + ' 80' at +2 indent, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_NestedEntryValueColored(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	inner := NewOrderedMap()
	inner.Keys = append(inner.Keys, "host", "port")
	inner.Values["host"] = "localhost"
	inner.Values["port"] = 8080

	outer := NewOrderedMap()
	outer.Keys = append(outer.Keys, "name", "config")
	outer.Values["name"] = "myapp"
	outer.Values["config"] = inner

	diffs := []Difference{
		{Path: DiffPath{"apps", "0"}, Type: DiffAdded, To: outer},
	}

	output := f.Format(diffs, opts)
	// All nested value lines should be colored green
	addedColor := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, false)
	colorCount := strings.Count(output, addedColor)
	// Should color: descriptor line, name: myapp, config:, host: localhost, port: 8080
	if colorCount < 4 {
		t.Errorf("expected multiple green colored lines for nested structure, got %d color occurrences in: %q", colorCount, output)
	}
}

func TestDetailedFormatter_ColorDisabled_PlainEntryValues(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false
	opts.OmitHeader = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "name", "port")
	om.Values["name"] = "nginx"
	om.Values["port"] = 80

	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: om},
	}

	output := f.Format(diffs, opts)
	// Should contain plain YAML-style values with dash prefix, without color
	if !strings.Contains(output, "    - name: nginx") {
		t.Errorf("expected '- name: nginx' in output, got: %q", output)
	}
	if !strings.Contains(output, "      port: 80") {
		t.Errorf("expected 'port: 80' at +2 indent in output, got: %q", output)
	}
	if strings.Contains(output, "\033[") {
		t.Errorf("expected no ANSI codes when color disabled, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_ListEntryValueColored(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	listVal := []any{"alpha", "beta", "gamma"}
	diffs := []Difference{
		{Path: DiffPath{"items", "0"}, Type: DiffAdded, To: listVal},
	}

	output := f.Format(diffs, opts)
	// List entries should have colored prefix and value (both green in 8-color mode)
	addedColor := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, false)
	if !strings.Contains(output, addedColor+"    -"+colorReset+addedColor+" alpha") {
		t.Errorf("expected green colored '- alpha' list item, got: %q", output)
	}
}

// Colored order change was/now values

func TestDetailedFormatter_ColorEnabled_OrderChangeWasRed(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b"},
			To:   []any{"b", "a"},
		},
	}

	output := f.Format(diffs, opts)
	removedColor := DefaultCustomColorPalette().ColorCode(ColorRoleRemoved, false)
	// "- " line should be in removal (red) color
	if !strings.Contains(output, removedColor+"    - ") {
		t.Errorf("expected red color on '- ' line, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_OrderChangeNowGreen(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b"},
			To:   []any{"b", "a"},
		},
	}

	output := f.Format(diffs, opts)
	addedColor := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, false)
	// "+ " line should be in addition (green) color
	if !strings.Contains(output, addedColor+"    + ") {
		t.Errorf("expected green color on '+ ' line, got: %q", output)
	}
}

func TestDetailedFormatter_ColorDisabled_PlainOrderChange(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false
	opts.OmitHeader = true

	diffs := []Difference{
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b"},
			To:   []any{"b", "a"},
		},
	}

	output := f.Format(diffs, opts)
	// Should contain plain -/+ without color
	if !strings.Contains(output, "    - ") || !strings.Contains(output, "    + ") {
		t.Errorf("expected plain -/+ lines, got: %q", output)
	}
	if strings.Contains(output, "\033[") {
		t.Errorf("expected no ANSI codes when color disabled, got: %q", output)
	}
}

// Integration color tests

func TestDetailedFormatter_Integration_AllDiffTypesColored(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "name", "port")
	om.Values["name"] = "nginx"
	om.Values["port"] = 80

	diffs := []Difference{
		// Added: structured map entry (exercises pipe guides)
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: om},
		// Removed: scalar
		{Path: DiffPath{"config", "oldKey"}, Type: DiffRemoved, From: "deprecated"},
		// Modified: type change (exercises italic type names)
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
		// Modified: scalar value change
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
		// Order changed (exercises colored was/now)
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b", "c"},
			To:   []any{"c", "b", "a"},
		},
	}

	output := f.Format(diffs, opts)

	// 1. Bold path headings: all path headings should be wrapped in bold
	for _, path := range []string{"services.0", "config.oldKey", "config.port", "config.timeout", "items"} {
		if !strings.Contains(output, styleBold+path+colorReset) {
			t.Errorf("expected bold path heading for %q, got: %q", path, output)
		}
	}

	// 2. Italic type names in type-change descriptor
	if !strings.Contains(output, styleItalic+"int"+styleItalicOff) {
		t.Errorf("expected italic 'int' in type change descriptor, got: %q", output)
	}
	if !strings.Contains(output, styleItalic+"string"+styleItalicOff) {
		t.Errorf("expected italic 'string' in type change descriptor, got: %q", output)
	}

	// 3. Entry values colored (key and value separately, both green in 8-color mode)
	addedColor := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, false)
	if !strings.Contains(output, addedColor+"    - name:"+colorReset+addedColor+" nginx") {
		t.Errorf("expected green colored entry value lines, got: %q", output)
	}

	// 4. Red on - line, green on + line (order change)
	removedColor := DefaultCustomColorPalette().ColorCode(ColorRoleRemoved, false)
	if !strings.Contains(output, removedColor+"    - ") {
		t.Errorf("expected red color on '- ' line, got: %q", output)
	}
	if !strings.Contains(output, addedColor+"    + ") {
		t.Errorf("expected green color on '+ ' line, got: %q", output)
	}

	// 5. Reset codes present
	if !strings.Contains(output, colorReset) {
		t.Errorf("expected color reset codes, got: %q", output)
	}
}

func TestDetailedFormatter_Integration_AllDiffTypesUncolored(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = false

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "name", "port")
	om.Values["name"] = "nginx"
	om.Values["port"] = 80

	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: om},
		{Path: DiffPath{"config", "oldKey"}, Type: DiffRemoved, From: "deprecated"},
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
		{Path: DiffPath{"config", "timeout"}, Type: DiffModified, From: "30", To: "60"},
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b", "c"},
			To:   []any{"c", "b", "a"},
		},
	}

	output := f.Format(diffs, opts)

	// No ANSI escape codes whatsoever when color is disabled
	if strings.Contains(output, "\033[") {
		t.Errorf("expected no ANSI escape codes in uncolored output, got: %q", output)
	}

	// Content should still be present
	for _, expected := range []string{
		"services.0", "config.oldKey", "config.port", "config.timeout", "items",
		"- name: nginx", "port: 80",
		"type change from int to string",
		"± value change",
		"⇆ order changed",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in uncolored output, got: %q", expected, output)
		}
	}
}

func TestDetailedFormatter_Integration_TrueColorBoldItalicCombination(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true

	diffs := []Difference{
		// Type change to exercise italic + yellow true color
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
		// Added structured map to exercise pipe guides + true color context
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: func() *OrderedMap {
			om := NewOrderedMap()
			om.Keys = append(om.Keys, "name", "port")
			om.Values["name"] = "nginx"
			om.Values["port"] = 80
			return om
		}()},
		// Order change to exercise true color red/green on was/now
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"x", "y"},
			To:   []any{"y", "x"},
		},
	}

	output := f.Format(diffs, opts)

	// Bold path headings should still work with true color
	if !strings.Contains(output, styleBold+"config.port"+colorReset) {
		t.Errorf("expected bold path heading in true color mode, got: %q", output)
	}

	// Italic type names within true color yellow descriptor
	trueYellow := DefaultCustomColorPalette().ColorCode(ColorRoleModified, true)
	if !strings.Contains(output, trueYellow) {
		t.Errorf("expected true color yellow for type change descriptor, got: %q", output)
	}
	if !strings.Contains(output, styleItalic+"int"+styleItalicOff) {
		t.Errorf("expected italic type names in true color mode, got: %q", output)
	}

	// Palette key green on key, scalar green on value (split coloring)
	paletteKey := cachedGreenPalette.Key
	paletteScalar := cachedGreenPalette.Scalar
	if !strings.Contains(output, paletteKey+"    - name:"+colorReset+paletteScalar+" nginx") {
		t.Errorf("expected palette key/scalar green for entry value lines, got: %q", output)
	}

	// True color red/green on order change -/+ (single-color, not palette)
	trueRed := DefaultCustomColorPalette().ColorCode(ColorRoleRemoved, true)
	trueGreen := DefaultCustomColorPalette().ColorCode(ColorRoleAdded, true)
	if !strings.Contains(output, trueRed+"    - ") {
		t.Errorf("expected true color red on '- ' line, got: %q", output)
	}
	if !strings.Contains(output, trueGreen+"    + ") {
		t.Errorf("expected true color green on '+ ' line, got: %q", output)
	}
}

func TestDetailedFormatter_Integration_AutoColorModeNoTerminal(t *testing.T) {
	// When auto color mode resolves to no-color (stdout is not a terminal),
	// the output should contain zero ANSI escape sequences
	cfg := NewColorConfig(ColorModeAuto, true)
	cfg.SetIsTerminal(false)

	opts := DefaultFormatOptions()
	cfg.ToFormatOptions(opts)

	// Verify auto mode resolved to no color
	if opts.Color {
		t.Fatal("expected Color=false when auto mode with non-terminal")
	}

	f, _ := FormatterByName("detailed")
	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: func() *OrderedMap {
			om := NewOrderedMap()
			om.Keys = append(om.Keys, "name", "port")
			om.Values["name"] = "nginx"
			om.Values["port"] = 80
			return om
		}()},
		{Path: DiffPath{"config", "port"}, Type: DiffModified, From: 8080, To: "8080"},
		{
			Path: DiffPath{"items"}, Type: DiffOrderChanged,
			From: []any{"a", "b"},
			To:   []any{"b", "a"},
		},
	}

	output := f.Format(diffs, opts)

	if strings.Contains(output, "\033[") {
		t.Errorf("auto color mode with non-terminal should emit no ANSI codes, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_DocumentRemovalRed(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "apiVersion", "kind")
	om.Values["apiVersion"] = "v1"
	om.Values["kind"] = "Service"

	diffs := []Difference{
		{Path: DiffPath{"[0]"}, Type: DiffRemoved, From: om},
	}
	output := f.Format(diffs, opts)
	// Document removal value lines should use red color, not green
	if strings.Contains(output, "\033[32m") {
		t.Errorf("document removal should not use green color, got:\n%s", output)
	}
	if !strings.Contains(output, "\033[31m") && !strings.Contains(output, "\033[38;2;") {
		t.Errorf("expected red color code for document removal, got:\n%s", output)
	}
}

// Per-element palette tests (TrueColor mode only)

func TestDetailedFormatter_TrueColor_PaletteKeyColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "metadata")
	inner := NewOrderedMap()
	inner.Keys = append(inner.Keys, "name")
	inner.Values["name"] = "test"
	om.Values["metadata"] = inner

	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffAdded, To: om},
	}
	output := f.Format(diffs, opts)

	keyGreen := cachedGreenPalette.Key
	// "metadata:" is a key-only line → palette.Key
	if !strings.Contains(output, keyGreen) {
		t.Errorf("expected palette key green %q, got: %q", keyGreen, output)
	}
	// Key color must include bold style for structural emphasis
	if !strings.HasPrefix(cachedGreenPalette.Key, styleBold) {
		t.Errorf("green palette key should start with bold style, got: %q", cachedGreenPalette.Key)
	}
	if !strings.HasPrefix(cachedRedPalette.Key, styleBold) {
		t.Errorf("red palette key should start with bold style, got: %q", cachedRedPalette.Key)
	}
}

func TestDetailedFormatter_TrueColor_PaletteScalarColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "name"}, Type: DiffAdded, To: "nginx"},
	}
	output := f.Format(diffs, opts)

	scalarGreen := cachedGreenPalette.Scalar
	if !strings.Contains(output, scalarGreen) {
		t.Errorf("expected palette scalar green %q, got: %q", scalarGreen, output)
	}
}

func TestDetailedFormatter_TrueColor_PaletteMultilineColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "data"}, Type: DiffAdded, To: "line1\nline2\nline3"},
	}
	output := f.Format(diffs, opts)

	mlGreen := cachedGreenPalette.MultilineText
	if !strings.Contains(output, mlGreen) {
		t.Errorf("expected palette multiline green %q, got: %q", mlGreen, output)
	}
	// The prefix "data: |" should use key color
	keyGreen := cachedGreenPalette.Key
	if !strings.Contains(output, keyGreen) {
		t.Errorf("expected palette key green for multiline prefix, got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_PaletteNullColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "value"}, Type: DiffAdded, To: nil},
	}
	output := f.Format(diffs, opts)

	nullGreen := cachedGreenPalette.Null
	if !strings.Contains(output, nullGreen) {
		t.Errorf("expected palette null green %q, got: %q", nullGreen, output)
	}
}

func TestDetailedFormatter_TrueColor_RedPaletteScalarColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "name"}, Type: DiffRemoved, From: "nginx"},
	}
	output := f.Format(diffs, opts)

	scalarRed := cachedRedPalette.Scalar
	if !strings.Contains(output, scalarRed) {
		t.Errorf("expected palette scalar red %q, got: %q", scalarRed, output)
	}
}

func TestDetailedFormatter_TrueColor_RedPaletteKeyColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	om := NewOrderedMap()
	om.Keys = append(om.Keys, "metadata")
	inner := NewOrderedMap()
	inner.Keys = append(inner.Keys, "name")
	inner.Values["name"] = "old"
	om.Values["metadata"] = inner

	diffs := []Difference{
		{Path: DiffPath{"services", "0"}, Type: DiffRemoved, From: om},
	}
	output := f.Format(diffs, opts)

	keyRed := cachedRedPalette.Key
	if !strings.Contains(output, keyRed) {
		t.Errorf("expected palette key red %q, got: %q", keyRed, output)
	}
}

func TestDetailedFormatter_TrueColor_RedPaletteMultilineColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "data"}, Type: DiffRemoved, From: "line1\nline2"},
	}
	output := f.Format(diffs, opts)

	mlRed := cachedRedPalette.MultilineText
	if !strings.Contains(output, mlRed) {
		t.Errorf("expected palette multiline red %q, got: %q", mlRed, output)
	}
}

func TestDetailedFormatter_TrueColor_EmptyStructureColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	// A parent map with "labels" key pointing to an empty OrderedMap
	om := NewOrderedMap()
	om.Keys = append(om.Keys, "labels")
	om.Values["labels"] = NewOrderedMap()

	diffs := []Difference{
		{Path: DiffPath{"config", "0"}, Type: DiffAdded, To: om},
	}
	output := f.Format(diffs, opts)

	emptyGreen := cachedGreenPalette.EmptyStructure
	if !strings.Contains(output, emptyGreen) {
		t.Errorf("expected palette empty structure green %q, got: %q", emptyGreen, output)
	}
	if !strings.Contains(output, "labels: {}") {
		t.Errorf("expected empty map rendered as 'labels: {}', got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_EmptyMapStringAnyColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	// Use map[string]any{} to cover the map[string]any empty branch in renderKVCore
	om := NewOrderedMap()
	om.Keys = append(om.Keys, "labels")
	om.Values["labels"] = map[string]any{}

	diffs := []Difference{
		{Path: DiffPath{"config", "0"}, Type: DiffAdded, To: om},
	}
	output := f.Format(diffs, opts)

	emptyGreen := cachedGreenPalette.EmptyStructure
	if !strings.Contains(output, emptyGreen) {
		t.Errorf("expected palette empty structure green %q, got: %q", emptyGreen, output)
	}
	if !strings.Contains(output, "labels: {}") {
		t.Errorf("expected empty map rendered as 'labels: {}', got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_EmptyListColor(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"config", "items"}, Type: DiffAdded, To: []any{}},
	}
	output := f.Format(diffs, opts)

	emptyGreen := cachedGreenPalette.EmptyStructure
	if !strings.Contains(output, emptyGreen) {
		t.Errorf("expected palette empty structure green %q, got: %q", emptyGreen, output)
	}
	if !strings.Contains(output, "items: []") {
		t.Errorf("expected empty list rendered as 'items: []', got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_DocumentPaletteColors(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	doc := NewOrderedMap()
	doc.Keys = append(doc.Keys, "metadata")
	inner := NewOrderedMap()
	inner.Keys = append(inner.Keys, "name")
	inner.Values["name"] = "my-service"
	doc.Values["metadata"] = inner

	diffs := []Difference{
		{Path: DiffPath{"[0]"}, Type: DiffAdded, To: doc},
	}
	output := f.Format(diffs, opts)

	// "metadata:" key-only line should use palette key color
	if !strings.Contains(output, cachedGreenPalette.Key+"    metadata:") {
		t.Errorf("expected palette key green for document key line, got: %q", output)
	}
	// "name: my-service" should have key and scalar colored separately
	if !strings.Contains(output, cachedGreenPalette.Key+"      name:"+colorReset+cachedGreenPalette.Scalar+" my-service") {
		t.Errorf("expected palette key/scalar green for document scalar line, got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_FallbackNoPalette(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = false // 8-color mode

	diffs := []Difference{
		{Path: DiffPath{"config", "name"}, Type: DiffAdded, To: "nginx"},
	}
	output := f.Format(diffs, opts)

	// Should use standard 8-color green, not palette colors
	if !strings.Contains(output, "\033[32m") {
		t.Errorf("expected 8-color green in non-TrueColor mode, got: %q", output)
	}
	// Should NOT contain any palette true color codes
	if strings.Contains(output, cachedGreenPalette.Scalar) {
		t.Errorf("palette colors should not appear in 8-color mode, got: %q", output)
	}
}

// Inline diff highlighting tests

func TestDetailedFormatter_ColorEnabled_InlineDiffBold(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"image"}, Type: DiffModified, From: "demo:v1.20.1", To: "demo:v1.21.1"},
	}

	output := f.Format(diffs, opts)
	// Changed parts should be bold
	if !strings.Contains(output, styleBold) {
		t.Errorf("expected bold styling for changed inline diff segments, got: %q", output)
	}
	if !strings.Contains(output, styleBoldOff) {
		t.Errorf("expected bold-off styling after changed inline diff segments, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_InlineDiffFallback(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	// Completely different values — should fall back to full-color (no bold)
	diffs := []Difference{
		{Path: DiffPath{"name"}, Type: DiffModified, From: "alpha", To: "omega"},
	}

	output := f.Format(diffs, opts)
	if !strings.Contains(output, "- alpha") {
		t.Errorf("expected fallback rendering with full old value, got: %q", output)
	}
	if !strings.Contains(output, "+ omega") {
		t.Errorf("expected fallback rendering with full new value, got: %q", output)
	}
}

func TestDetailedFormatter_ColorEnabled_InlineDiffNonString(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.OmitHeader = true

	// time.Time values produce multi-token formatted strings (e.g. "2024-01-15T10:30:00Z")
	// which are eligible for inline diff highlighting.
	from := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	to := time.Date(2024, 3, 20, 10, 30, 0, 0, time.UTC)
	diffs := []Difference{
		{Path: DiffPath{"config", "updated"}, Type: DiffModified, From: from, To: to},
	}

	output := f.Format(diffs, opts)
	// Should use bold for changed parts (month/day differ)
	if !strings.Contains(output, styleBold) {
		t.Errorf("expected bold styling for changed inline diff segments in non-string scalar, got: %q", output)
	}
}

func TestDetailedFormatter_TrueColor_InlineDiffDimmed(t *testing.T) {
	f, _ := FormatterByName("detailed")
	opts := DefaultFormatOptions()
	opts.Color = true
	opts.TrueColor = true
	opts.OmitHeader = true

	diffs := []Difference{
		{Path: DiffPath{"image"}, Type: DiffModified, From: "demo:v1.20.1", To: "demo:v1.21.1"},
	}

	output := f.Format(diffs, opts)
	// Should have dimmed color for unchanged parts (blended toward gray)
	dimRed := TrueColorCode((DetailedRedR+128)/2, (DetailedRedG+128)/2, (DetailedRedB+128)/2)
	dimGreen := TrueColorCode((DetailedGreenR+128)/2, (DetailedGreenG+128)/2, (DetailedGreenB+128)/2)
	if !strings.Contains(output, dimRed) {
		t.Errorf("expected dimmed red for unchanged parts of old value, got: %q", output)
	}
	if !strings.Contains(output, dimGreen) {
		t.Errorf("expected dimmed green for unchanged parts of new value, got: %q", output)
	}
}
