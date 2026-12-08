package diffyml

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// DiffType represents the kind of difference detected between YAML documents.
type DiffType int

const (
	// DiffAdded indicates a new entry was added in the target document.
	DiffAdded DiffType = iota
	// DiffRemoved indicates an entry was removed from the source document.
	DiffRemoved
	// DiffModified indicates a value was changed between documents.
	DiffModified
	// DiffOrderChanged indicates list order changed (when not ignoring order).
	DiffOrderChanged
	// DiffUnchanged indicates a value equal between both documents. Only emitted
	// in inverse mode (Options.Unchanged); the normal comparison never reports it.
	DiffUnchanged
)

// Difference represents a single change between two YAML documents.
type Difference struct {
	// Path is the structured path to the changed value (e.g., DiffPath{"some", "yaml", "structure", "name"}).
	Path DiffPath
	// Type indicates the kind of change (added, removed, modified, order changed).
	Type DiffType
	// From is the original value (nil for additions).
	From any
	// To is the new value (nil for removals).
	To any
	// DocumentIndex indicates which document in a multi-document YAML file (0-based).
	DocumentIndex int
	// DocumentName is a human-readable label for the document (e.g., K8s resource display name).
	// Empty for non-K8s documents or when detection is disabled.
	DocumentName string
	// DocumentKind is the Kubernetes "kind" of the document (e.g., "Secret", "ConfigMap").
	// Empty for non-K8s documents or when detection is disabled. Used by sensitive value
	// masking to identify Secret resources without parsing DocumentName, since apiVersion
	// can itself contain "/" (e.g., "apps/v1").
	DocumentKind string
	// listEntry marks a collapsed DiffUnchanged entry whose immediate container
	// is a sequence (inverse mode only). The normal added/removed path infers
	// list-vs-map from the value shape via hasIdentifierField, but inverse mode
	// emits raw collapsed values, so the walk records the container kind directly
	// for isListEntryDiff. Unexported: only the inverse walk sets it.
	listEntry bool
	// patchPath overrides Path for RFC 6902 JSON Patch formatting when Path
	// uses identifier segments (e.g. container name) or parent array paths for
	// list items instead of numeric indices / "-". Unexported: nil means use Path.
	patchPath DiffPath
}

// Options configures the comparison behavior.
type Options struct {
	// IgnoreOrderChanges ignores list order differences when true.
	IgnoreOrderChanges bool
	// IgnoreWhitespaceChanges ignores leading/trailing whitespace differences when true.
	IgnoreWhitespaceChanges bool
	// FormatStrings canonicalizes embedded JSON strings before comparison.
	// When true, if both values parse as valid JSON, formatting-only differences are ignored.
	FormatStrings bool
	// IgnoreValueChanges excludes value changes from the report when true.
	IgnoreValueChanges bool
	// DetectKubernetes enables Kubernetes resource structure detection.
	DetectKubernetes bool
	// DetectRenames enables document-level rename detection for Kubernetes resources.
	DetectRenames bool
	// IgnoreApiVersion omits apiVersion from K8s resource identifiers when matching.
	IgnoreApiVersion bool
	// AdditionalIdentifiers specifies additional fields to use as identifiers in named entry lists.
	AdditionalIdentifiers []string
	// NoCertInspection disables x509 certificate inspection, comparing as raw text.
	NoCertInspection bool
	// Swap reverses the from/to comparison.
	Swap bool
	// Unchanged inverts the report: instead of differences, emit the keys/values
	// that are equal between both documents (the "inverse diff"). Equal subtrees
	// collapse to a single entry at the highest equal node.
	Unchanged bool
	// Chroot changes the comparison root to this path for both files.
	Chroot string
	// ChrootFrom changes only the 'from' file's root to this path.
	ChrootFrom string
	// ChrootTo changes only the 'to' file's root to this path.
	ChrootTo string
	// ChrootListToDocuments treats list items as separate documents when chroot points to a list.
	ChrootListToDocuments bool
}

// Compare compares two YAML documents and returns the differences.
// The from and to parameters should contain valid YAML content.
// If opts is nil, default options are used.
func Compare(from, to []byte, opts *Options) ([]Difference, error) {
	if opts == nil {
		opts = &Options{}
	}

	// Parse both YAML inputs into per-document *yaml.Node trees. Nodes flow
	// end-to-end through chroot, extractPathOrder, and compareDocs;
	// nodeToInterface materialization is deferred to Difference.From/To
	// emission sites.
	fromNodes, err := parse(from)
	if err != nil {
		return nil, err
	}
	toNodes, err := parse(to)
	if err != nil {
		return nil, err
	}

	if opts.Swap {
		fromNodes, toNodes = toNodes, fromNodes
	}

	// Apply chroot on the node trees so post-chroot output keeps source-line
	// info and matches extractPathOrder's view exactly.
	if opts.Chroot != "" {
		fromNodes, err = applyChrootToDocs(fromNodes, opts.Chroot, opts.ChrootListToDocuments)
		if err != nil {
			return nil, err
		}
		toNodes, err = applyChrootToDocs(toNodes, opts.Chroot, opts.ChrootListToDocuments)
		if err != nil {
			return nil, err
		}
	} else {
		if opts.ChrootFrom != "" {
			fromNodes, err = applyChrootToDocs(fromNodes, opts.ChrootFrom, opts.ChrootListToDocuments)
			if err != nil {
				return nil, err
			}
		}
		if opts.ChrootTo != "" {
			toNodes, err = applyChrootToDocs(toNodes, opts.ChrootTo, opts.ChrootListToDocuments)
			if err != nil {
				return nil, err
			}
		}
	}

	// Compare documents and sort results. In inverse mode, collect equal
	// values instead of differences; both paths feed the same sort/filter/
	// format pipeline downstream. Extract document path order after comparison
	// succeeds so budget-exceeded inputs fail fast without walking twice.
	budget := newAliasBudget(fromNodes, toNodes)
	comp := newDocComparator(opts, budget)
	var diffs []Difference
	if opts.Unchanged {
		diffs, err = comp.collectUnchangedDocs(fromNodes, toNodes)
	} else {
		diffs, err = comp.compareDocs(fromNodes, toNodes)
	}
	if err != nil {
		return nil, err
	}
	// gomutants:disable-next-line CONDITIONALS_BOUNDARY,INTEGER_DECREMENT reason="sorting 0 or 1 diffs is a no-op; fast path skips path-order extraction"
	if len(diffs) > 1 {
		pathOrder := extractPathOrder(fromNodes, toNodes, opts, buildNeededPaths(diffs), &aliasBudget{limit: budget.limit})
		sortDiffsWithOrder(diffs, pathOrder)
	}

	return diffs, nil
}

// appendPathSegment appends seg to buf using the same formatting rules as DiffPath.String.
func appendPathSegment(buf []byte, seg string) []byte {
	switch {
	case strings.Contains(seg, "."):
		buf = append(buf, '[')
		buf = append(buf, seg...)
		return append(buf, ']')
	case len(buf) > 0 && !strings.HasPrefix(seg, "["):
		buf = append(buf, '.')
		return append(buf, seg...)
	default:
		return append(buf, seg...)
	}
}

// buildNeededPaths builds the set of path strings that sortDiffsWithOrder may
// look up for diffs. A value of true marks a strict prefix that pathWalker must
// descend into; false marks a leaf path that only needs to be registered.
func buildNeededPaths(diffs []Difference) map[string]bool {
	needed := make(map[string]bool, len(diffs))
	var buf []byte
	for i := range diffs {
		p := diffs[i].Path
		buf = buf[:0]
		for k, seg := range p {
			buf = appendPathSegment(buf, seg)
			if k < len(p)-1 {
				if !needed[string(buf)] {
					needed[string(buf)] = true
				}
			} else if _, exists := needed[string(buf)]; !exists {
				needed[string(buf)] = false
			}
		}
	}
	return needed
}

// pathWalker holds state for extractPathOrder to avoid per-node DiffPath and String allocations.
// It maintains an incremental byte buffer that is pushed/popped as we descend/ascend.
type pathWalker struct {
	pathOrder map[string]int
	index     int
	opts      *Options
	buf       []byte
	lengths   []int
	needed    map[string]bool
	aliasSeen map[*yaml.Node]bool
	budget    *aliasBudget
}

// push appends a segment to the running path buffer.
func (w *pathWalker) push(seg string) {
	w.lengths = append(w.lengths, len(w.buf))
	w.buf = appendPathSegment(w.buf, seg)
}

// pop restores the path buffer to the state before the last push.
func (w *pathWalker) pop() {
	n := len(w.lengths) - 1
	w.buf = w.buf[:w.lengths[n]]
	w.lengths = w.lengths[:n]
}

// register records the current path in pathOrder if not already present.
func (w *pathWalker) register() {
	if len(w.buf) == 0 {
		return
	}
	if _, exists := w.pathOrder[string(w.buf)]; !exists {
		w.pathOrder[string(w.buf)] = w.index
		w.index++
	}
}

func (w *pathWalker) shouldDescend() bool {
	return w.needed == nil || len(w.buf) == 0 || w.needed[string(w.buf)]
}

func (w *pathWalker) walkChild(seg string, child *yaml.Node) {
	w.push(seg)
	if _, ok := w.needed[string(w.buf)]; w.needed == nil || ok {
		w.walk(child)
	}
	w.pop()
}

// walk recursively extracts path ordering from a *yaml.Node tree using the
// incremental path buffer. Aliases are dereferenced inline with a per-walk
// cycle break and alias budget so cyclic anchors and alias bombs terminate.
func (w *pathWalker) walk(n *yaml.Node) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) > 0 {
			w.walk(n.Content[0])
		}
	case yaml.AliasNode:
		target := n.Alias
		if target == nil || w.aliasSeen[target] {
			return
		}
		if w.budget != nil && isContainerNode(target) && !w.budget.consume() {
			return
		}
		if w.aliasSeen == nil {
			w.aliasSeen = make(map[*yaml.Node]bool)
		}
		w.aliasSeen[target] = true
		w.walk(target)
		delete(w.aliasSeen, target)
	case yaml.MappingNode:
		w.register()
		if !w.shouldDescend() {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			w.walkChild(n.Content[i].Value, n.Content[i+1])
		}
	case yaml.SequenceNode:
		w.register()
		if !w.shouldDescend() {
			return
		}
		for i, item := range n.Content {
			var seg string
			if id := getIdentifierNode(item, w.opts); isComparableIdentifier(id) {
				seg = sprintIdentifier(id)
			} else {
				seg = strconv.Itoa(i)
			}
			w.walkChild(seg, item)
		}
	default:
		w.register()
	}
}

// extractPathOrder extracts the document order of paths from parsed documents
// (per-document *yaml.Node trees, already merge-resolved by parseNodes).
// When needed is non-nil, subtrees outside needed are skipped.
func extractPathOrder(fromNodes, toNodes []*yaml.Node, opts *Options, needed map[string]bool, budget *aliasBudget) map[string]int {
	w := pathWalker{
		pathOrder: make(map[string]int, len(needed)),
		opts:      opts,
		buf:       make([]byte, 0, 256),
		lengths:   make([]int, 0, 16),
		needed:    needed,
		budget:    budget,
	}

	for _, n := range fromNodes {
		w.walk(n)
	}
	for _, n := range toNodes {
		w.walk(n)
	}

	return w.pathOrder
}

// hasIdentifierField checks if a value is a map containing "name" or "id" fields.
func hasIdentifierField(val any) bool {
	if _, ok := mapLookup(val, "name"); ok {
		return true
	}
	_, ok := mapLookup(val, "id")
	return ok
}

// isListEntryDiff checks if a difference represents a list entry.
func isListEntryDiff(diff Difference) bool {
	// Check if last segment is numeric (list index)
	if diff.Path.HasNumericLast() {
		return true
	}
	// Check for bracket notation [0], [1], etc. (bare doc index)
	if diff.Path.IsBareDocIndex() {
		return true
	}
	// Inverse mode emits raw collapsed values, so the hasIdentifierField shape
	// heuristic below would misfire on map subtrees whose value carries a
	// name/id key. The inverse walk records the real container kind instead.
	if diff.Type == DiffUnchanged {
		return diff.listEntry
	}
	// Check if the value is a map with identifier fields
	var val any
	if diff.To != nil {
		val = diff.To
	} else {
		val = diff.From
	}
	return hasIdentifierField(val)
}

// diffSortKey pre-computes every order lookup for a Difference once in O(D)
// so slices.SortStableFunc runs with zero map lookups or path allocations.
type diffSortKey struct {
	root, pathStr                      string
	rootOrder, exactOrder, parentOrder int
	depth, idx                         int
	hasRoot, hasExact, hasParent       bool
}

func sortDiffsWithOrder(diffs []Difference, pathOrder map[string]int) {
	keys := make([]diffSortKey, len(diffs))
	for i, d := range diffs {
		pathStr := d.Path.String()
		root := d.Path.Root()
		rootOrder, hasRoot := pathOrder[root]
		exactOrder, hasExact := pathOrder[pathStr]

		k := diffSortKey{
			root:       root,
			pathStr:    pathStr,
			rootOrder:  rootOrder,
			exactOrder: exactOrder,
			depth:      d.Path.Depth(),
			idx:        i,
			hasRoot:    hasRoot,
			hasExact:   hasExact,
		}
		// gomutants:disable-next-line EXPRESSION_REMOVE reason="optimization; compareDiffSortKeys returns on hasExact before reading parentOrder"
		if !hasExact {
			for p := d.Path.Parent(); !p.IsEmpty(); p = p.Parent() {
				if order, ok := pathOrder[p.String()]; ok {
					k.parentOrder = order
					k.hasParent = true
					break
				}
			}
		}
		keys[i] = k
	}

	slices.SortStableFunc(keys, compareDiffSortKeys)

	sorted := make([]Difference, len(diffs))
	for i, k := range keys {
		sorted[i] = diffs[k.idx]
	}
	copy(diffs, sorted)
}

func compareDiffSortKeys(a, b diffSortKey) int {
	if a.root != b.root {
		if a.hasRoot && b.hasRoot {
			return cmp.Compare(a.rootOrder, b.rootOrder)
		}
		return cmp.Compare(a.root, b.root)
	}
	if a.hasExact != b.hasExact {
		if a.hasExact {
			return -1
		}
		return 1
	}
	if a.hasExact {
		return cmp.Compare(a.exactOrder, b.exactOrder)
	}
	if a.hasParent && b.hasParent {
		if c := cmp.Compare(a.parentOrder, b.parentOrder); c != 0 {
			return c
		}
	}
	if c := cmp.Compare(a.depth, b.depth); c != 0 {
		return c
	}
	return cmp.Compare(a.pathStr, b.pathStr)
}
