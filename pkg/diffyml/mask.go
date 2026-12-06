// mask.go - Sensitive value masking for diff output.
//
// Redacts values in [Difference.From] and [Difference.To] before they reach any
// formatter (including JSON, JSON-Patch, and the AI summarizer). When MaskSecrets
// is enabled, values under "data" and "stringData" of Kubernetes Secret resources
// are auto-masked. Users can declare additional paths via MaskPaths and
// MaskPathRegexp.
//
// Masking runs after Compare and before filtering, so a redacted diff still
// appears in the report — only the value is replaced with the placeholder.
package diffyml

import "regexp"

// DefaultMaskPlaceholder is the value substituted into masked diffs when
// MaskOptions.Placeholder is empty.
const DefaultMaskPlaceholder = "***"

// MaskOptions configures sensitive value masking.
type MaskOptions struct {
	// MaskSecrets enables auto-masking of "data" and "stringData" fields on
	// documents whose [Difference.DocumentKind] equals "Secret".
	MaskSecrets bool
	// MaskPaths is a list of dot-notation paths whose matching diffs are masked.
	// Paths are matched against the diff path with any leading document-index
	// prefix (e.g., "[0]") stripped. Prefix matches are honored ("data" matches
	// "data.password").
	MaskPaths []string
	// MaskPathRegexp is a list of regex patterns matched against the same
	// stripped path used by MaskPaths.
	MaskPathRegexp []string
	// Placeholder is the value substituted for masked scalars.
	// Defaults to [DefaultMaskPlaceholder] when empty.
	Placeholder string
	// AdditionalIdentifiers supplies non-default identifier fields used when
	// matching paths inside collapsed list values.
	AdditionalIdentifiers []string
}

// MaskDifferences redacts sensitive values in the given diffs in-place and
// returns the same slice. Order-change diffs ([DiffOrderChanged]) are never
// masked (their values are identifier lists, not secrets).
//
// Returns an error only if a regex pattern in opts.MaskPathRegexp fails to
// compile.
func MaskDifferences(diffs []Difference, opts MaskOptions) ([]Difference, error) {
	if !opts.MaskSecrets && len(opts.MaskPaths) == 0 && len(opts.MaskPathRegexp) == 0 {
		return diffs, nil
	}

	placeholder := opts.Placeholder
	if placeholder == "" {
		placeholder = DefaultMaskPlaceholder
	}

	regex, err := compileRegexPatterns(opts.MaskPathRegexp)
	if err != nil {
		return nil, err
	}

	for i := range diffs {
		if diffs[i].Type == DiffOrderChanged {
			continue
		}

		bases := []DiffPath{diffs[i].Path.withoutDocIndex()}
		diffs[i].From = maskValueAtPaths(diffs[i].From, bases, opts, regex, placeholder)
		diffs[i].To = maskValueAtPaths(diffs[i].To, bases, opts, regex, placeholder)

		switch secretMaskScopeFor(diffs[i], opts) {
		case maskScopeAll:
			diffs[i].From = maskValueRecursive(diffs[i].From, placeholder)
			diffs[i].To = maskValueRecursive(diffs[i].To, placeholder)
		case maskScopeSecretFields:
			diffs[i].From = maskSecretSubtrees(diffs[i].From, placeholder)
			diffs[i].To = maskSecretSubtrees(diffs[i].To, placeholder)
		}
	}
	return diffs, nil
}

type maskScope int

const (
	maskScopeNone maskScope = iota
	// maskScopeAll redacts every leaf in From/To.
	maskScopeAll
	// maskScopeSecretFields redacts only the "data" and "stringData" subtrees
	// within From/To. Used for whole-document Secret add/remove/unchanged diffs
	// so other fields (apiVersion, metadata) remain visible.
	maskScopeSecretFields
)

// secretMaskedKeys are the top-level Secret fields whose values are auto-masked.
var secretMaskedKeys = map[string]bool{"data": true, "stringData": true}

func secretMaskScopeFor(d Difference, opts MaskOptions) maskScope {
	if !opts.MaskSecrets || d.DocumentKind != "Secret" {
		return maskScopeNone
	}
	first, hasField := firstFieldAfterDocIndex(d.Path)
	if hasField && secretMaskedKeys[first] {
		return maskScopeAll
	}
	if isWholeDocumentPath(d.Path) {
		return maskScopeSecretFields
	}
	return maskScopeNone
}

// maskValueAtPaths selectively masks descendants of a collapsed structured
// diff. aliases contains every supported spelling of the current value's path
// (numeric and identifier list segments); a match at the current path masks the
// entire subtree, while a more-specific rule is found by descending further.
func maskValueAtPaths(value any, aliases []DiffPath, opts MaskOptions, regex []*regexp.Regexp, placeholder string) any {
	if anyAliasMatches(aliases, opts.MaskPaths, regex) {
		return maskValueRecursive(value, placeholder)
	}
	if out, ok := transformMapValues(value, func(key string, child any) any {
		return maskValueAtPaths(child, mappingValuePathAliases(aliases, key), opts, regex, placeholder)
	}); ok {
		return out
	}
	if val, ok := value.([]any); ok {
		out := make([]any, len(val))
		for i, child := range val {
			childAliases := sequenceValuePathAliases(aliases, child, i, opts.AdditionalIdentifiers)
			out[i] = maskValueAtPaths(child, childAliases, opts, regex, placeholder)
		}
		return out
	}
	return value
}

// maskValueRecursive returns a copy of v with every scalar leaf replaced by
// placeholder. Maps and lists are reconstructed; map keys and list lengths are
// preserved. nil values pass through unchanged.
func maskValueRecursive(v any, placeholder string) any {
	if v == nil {
		return nil
	}
	if out, ok := transformMapValues(v, func(_ string, sub any) any {
		return maskValueRecursive(sub, placeholder)
	}); ok {
		return out
	}
	if val, ok := v.([]any); ok {
		out := make([]any, len(val))
		for i, sub := range val {
			out[i] = maskValueRecursive(sub, placeholder)
		}
		return out
	}
	return placeholder
}

// maskSecretSubtrees returns a shallow copy of v in which only the values under
// keys in [secretMaskedKeys] are recursively masked. Other branches are
// preserved by reference. Used when an entire Secret document is added or
// removed.
func maskSecretSubtrees(v any, placeholder string) any {
	if out, ok := transformMapValues(v, func(k string, sub any) any {
		if secretMaskedKeys[k] {
			return maskValueRecursive(sub, placeholder)
		}
		return sub
	}); ok {
		return out
	}
	return v
}

// firstFieldAfterDocIndex returns the first non-document-index segment of the
// path, e.g. "data" for both "data.password" and "[0].data.password". Returns
// ("", false) if no field segment exists.
func firstFieldAfterDocIndex(p DiffPath) (string, bool) {
	stripped := p.withoutDocIndex()
	if len(stripped) == 0 {
		return "", false
	}
	return stripped[0], true
}

// isWholeDocumentPath reports whether the path refers to a whole document rather
// than a field within one. A bare "[N]" is a whole document in a multi-document
// file; an empty path is the whole (only) document in a single-document file —
// inverse mode (Options.Unchanged) collapses a fully-equal single document to a
// single entry at the empty path. Both must be recognized so --mask-secrets
// redacts a whole-document Secret's data/stringData subtrees in either case.
func isWholeDocumentPath(p DiffPath) bool {
	return len(p) == 0 || p.IsBareDocIndex()
}
