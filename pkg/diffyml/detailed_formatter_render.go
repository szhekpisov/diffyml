// detailed_formatter_render.go - YAML value rendering for detailed output.
//
// Handles rendering of structured values (OrderedMap, maps, lists) and scalars
// as indented YAML-style text for the detailed formatter.
package diffyml

import (
	"fmt"
	"strings"
)

// diffTypeForSymbol maps an entry-batch symbol back to its DiffType so the
// correct color palette is selected ("+" add, "=" unchanged, anything else
// remove). Used by renderEntryValue and renderDocumentValue.
func diffTypeForSymbol(symbol string) DiffType {
	switch symbol {
	case "+":
		return DiffAdded
	case "=":
		return DiffUnchanged
	default:
		return DiffRemoved
	}
}

// renderEntryValue renders a value for an entry batch line.
// For list entries, renders values with "- " prefix. For map entries, renders as "key: value".
// The entire block is colored (green for adds, red for removes).
func (f *DetailedFormatter) renderEntryValue(sb *strings.Builder, val any, symbol string, indent int, path DiffPath, isList bool, opts *FormatOptions) {
	palette := resolvedPalette(opts).entryPalette(diffTypeForSymbol(symbol), opts.TrueColor)

	// Map entries: render as key: value pairs
	if !isList {
		// When value is an OrderedMap (parent-level diff), render each key-value directly
		if om, ok := val.(*OrderedMap); ok {
			for _, k := range om.Keys {
				f.renderKeyValueYAML(sb, k, om.Values[k], indent, palette, opts)
			}
			return
		}
		key := path.last()
		f.renderKeyValueYAML(sb, key, val, indent, palette, opts)
		return
	}

	// List entries: delegate to renderListItems which handles *OrderedMap,
	// map[string]any, and scalar fallback uniformly.
	// For []any values, pass items directly; otherwise wrap as single item.
	if v, ok := val.([]any); ok {
		f.renderListItems(sb, v, indent, palette, opts)
	} else {
		f.renderListItems(sb, []any{val}, indent, palette, opts)
	}
}

// renderDocumentValue renders a whole YAML document (top-level key-value pairs without list "- " prefix).
func (f *DetailedFormatter) renderDocumentValue(sb *strings.Builder, val any, symbol string, indent int, opts *FormatOptions) {
	palette := resolvedPalette(opts).entryPalette(diffTypeForSymbol(symbol), opts.TrueColor)

	pad := strings.Repeat(" ", indent)
	whiteCode := colorWhite
	if opts.TrueColor {
		// gomutants:disable-next-line INTEGER_INCREMENT reason="trueColorCode clamps RGB channels to [0, 255], so 256 is equivalent to 255"
		whiteCode = trueColorCode(255, 255, 255)
	}
	f.writeColoredLine(sb, pad+"---", whiteCode, opts)

	if count, ok := forEachMapEntry(val, func(key string, child any) {
		f.renderKeyValueYAML(sb, key, child, indent, palette, opts)
	}); ok {
		if count == 0 && symbol == "=" {
			f.writeColoredLine(sb, pad+"{}", palette.EmptyStructure, opts)
		}
		return
	}
	if v, ok := val.([]any); ok && symbol == "=" {
		if len(v) == 0 {
			f.writeColoredLine(sb, pad+"[]", palette.EmptyStructure, opts)
			return
		}
		f.renderListItems(sb, v, indent, palette, opts)
		return
	}
	f.writeColoredLine(sb, fmt.Sprintf("%s%v", pad, formatDetailedValue(val)), palette.scalarColor(val), opts)
}

// renderKeyValueYAML renders a key: value pair in plain YAML style with color.
// Uses standard YAML indentation (2 spaces per level), no pipe guides.
func (f *DetailedFormatter) renderKeyValueYAML(sb *strings.Builder, key string, val any, indent int, palette *yamlColorPalette, opts *FormatOptions) {
	f.renderKVCore(sb, key, val, indent, "", indent+2, palette, opts)
}

// renderFirstKeyValueYAML renders the first key of a list entry with "- " prefix.
// The key is rendered as "    - key: value" where indent is the base indentation.
// For nested values, continuation uses indent+4 to align under the key.
func (f *DetailedFormatter) renderFirstKeyValueYAML(sb *strings.Builder, key string, val any, indent int, palette *yamlColorPalette, opts *FormatOptions) {
	f.renderKVCore(sb, key, val, indent, "- ", indent+4, palette, opts)
}

// renderKVCore is the shared implementation for renderKeyValueYAML and renderFirstKeyValueYAML.
// prefix is "" for plain keys or "- " for list-item first keys; childIndent is the
// indentation level used for nested children.
func (f *DetailedFormatter) renderKVCore(sb *strings.Builder, key string, val any, indent int, prefix string, childIndent int, palette *yamlColorPalette, opts *FormatOptions) {
	pad := strings.Repeat(" ", indent)
	keyPrefix := pad + prefix + key
	wroteHeader := false
	if count, ok := forEachMapEntry(val, func(k string, child any) {
		if !wroteHeader {
			f.writeColoredLine(sb, keyPrefix+":", palette.Key, opts)
			wroteHeader = true
		}
		f.renderKeyValueYAML(sb, k, child, childIndent, palette, opts)
	}); ok {
		if count == 0 {
			f.writeColoredLine(sb, keyPrefix+": {}", palette.EmptyStructure, opts)
		}
		return
	}

	if v, ok := val.([]any); ok {
		if len(v) == 0 {
			f.writeColoredLine(sb, keyPrefix+": []", palette.EmptyStructure, opts)
		} else {
			f.writeColoredLine(sb, keyPrefix+":", palette.Key, opts)
			f.renderListItems(sb, v, childIndent, palette, opts)
		}
		return
	}

	if str, _ := val.(string); strings.Contains(str, "\n") {
		// For multiline, content indentation is always baseIndent+2 regardless of prefix
		mlIndent := indent
		if prefix != "" {
			mlIndent = indent + 2
		}
		f.renderMultilineValue(sb, keyPrefix+":", str, palette, mlIndent, opts)
	} else {
		f.writeKeyValueLine(sb, keyPrefix+":", formatDetailedValue(val), palette.Key, palette.scalarColor(val), opts)
	}
}

// renderListItems renders items of a []any list with proper type dispatch.
// Structured items (*OrderedMap, map[string]any) are rendered using YAML-style
// key-value methods. Scalars use formatDetailedValue().
func (f *DetailedFormatter) renderListItems(sb *strings.Builder, items []any, indent int, palette *yamlColorPalette, opts *FormatOptions) {
	for _, item := range items {
		first := true
		if _, ok := forEachMapEntry(item, func(key string, child any) {
			if first {
				f.renderFirstKeyValueYAML(sb, key, child, indent, palette, opts)
				first = false
			} else {
				f.renderKeyValueYAML(sb, key, child, indent+2, palette, opts)
			}
		}); !ok {
			pad := strings.Repeat(" ", indent)
			f.writeKeyValueLine(sb, pad+"-", formatDetailedValue(item), palette.Key, palette.scalarColor(item), opts)
		}
	}
}

// renderMultilineValue renders a multiline string in YAML block literal style (|).
func (f *DetailedFormatter) renderMultilineValue(sb *strings.Builder, prefix, value string, palette *yamlColorPalette, indent int, opts *FormatOptions) {
	f.writeColoredLine(sb, prefix+" |", palette.Key, opts)
	pad := strings.Repeat(" ", indent+2)
	for line := range strings.SplitSeq(strings.TrimRight(value, "\n"), "\n") {
		f.writeColoredLine(sb, pad+line, palette.MultilineText, opts)
	}
}

// writeTypeChangeValue renders a value for type-change display.
// For structured values (maps, lists), renders as indented YAML lines.
// For scalars, renders as a single line.
func (f *DetailedFormatter) writeTypeChangeValue(sb *strings.Builder, val any, symbol string, colorCode string, opts *FormatOptions) {
	for _, line := range formatValueAsYAMLLines(val) {
		f.writeColoredLine(sb, fmt.Sprintf("    %s %s", symbol, line), colorCode, opts)
	}
}

// formatValueAsYAMLLines formats a structured value as YAML lines for type-change display.
func formatValueAsYAMLLines(val any) []string {
	var lines []string
	formatValueAsYAMLRecurse(val, "", &lines)
	return lines
}

func formatValueAsYAMLRecurse(val any, indent string, lines *[]string) {
	if _, ok := forEachMapEntry(val, func(key string, child any) {
		if isStructured(child) {
			*lines = append(*lines, fmt.Sprintf("%s%s:", indent, key))
			formatValueAsYAMLRecurse(child, indent+"  ", lines)
		} else {
			*lines = append(*lines, fmt.Sprintf("%s%s: %v", indent, key, formatDetailedValue(child)))
		}
	}); ok {
		return
	}
	if v, ok := val.([]any); ok {
		for _, item := range v {
			if isStructured(item) {
				*lines = append(*lines, fmt.Sprintf("%s- ...", indent))
				formatValueAsYAMLRecurse(item, indent+"  ", lines)
			} else {
				*lines = append(*lines, fmt.Sprintf("%s- %v", indent, formatDetailedValue(item)))
			}
		}
		return
	}
	*lines = append(*lines, fmt.Sprintf("%s%v", indent, formatDetailedValue(val)))
}

func isStructured(val any) bool {
	switch val.(type) {
	case *OrderedMap, map[string]any, []any:
		return true
	default:
		return false
	}
}
