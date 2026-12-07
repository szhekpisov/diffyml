// kubernetes.go - Kubernetes resource detection and matching.
//
// Detects K8s resources by checking for apiVersion, kind, and metadata fields.
// Matches resources across documents using apiVersion + kind + metadata.name (or generateName).
// Key functions: IsKubernetesResource(), K8sResourceIdentifier().
package diffyml

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// k8sDocumentPath is the diff path used for document-level changes (e.g. order).
var k8sDocumentPath = DiffPath{"(document)"}

// IsKubernetesResource checks if a document has the structure of a Kubernetes resource.
// A Kubernetes resource must have apiVersion, kind, and metadata fields,
// where metadata is a map containing at least a name field.
func IsKubernetesResource(doc any) bool {
	// apiVersion and kind must be present as string values. A single type-
	// assertion check covers both "missing key" (mapLookup returns nil) and
	// "wrong type" — the redundant existence check was dead defensive code.
	apiVersion, _ := mapLookup(doc, "apiVersion")
	if _, ok := apiVersion.(string); !ok {
		return false
	}
	kind, _ := mapLookup(doc, "kind")
	if _, ok := kind.(string); !ok {
		return false
	}

	// metadata may be any value — mapLookup(nil/non-map, …) returns (nil, false)
	// for name and generateName, so the guard below also catches missing
	// metadata.
	metadata, _ := mapLookup(doc, "metadata")
	metaName, hasName := mapLookup(metadata, "name")
	metaGenName, hasGenName := mapLookup(metadata, "generateName")
	if (!hasName || metaName == nil) && (!hasGenName || metaGenName == nil) {
		return false
	}

	return true
}

// k8sGetVal extracts a value by key from an OrderedMap or map[string]any.
func k8sGetVal(m any, key string) any {
	v, _ := mapLookup(m, key)
	return v
}

// k8sResourceFields holds the extracted fields from a Kubernetes resource document.
type k8sResourceFields struct {
	apiVersion string
	kind       string
	name       string
	namespace  string // empty if cluster-scoped
}

// k8sExtractFields extracts common fields from a K8s resource document.
// Returns false if the document is not a valid K8s resource.
func k8sExtractFields(doc any) (k8sResourceFields, bool) {
	if !IsKubernetesResource(doc) {
		return k8sResourceFields{}, false
	}
	apiVersion, _ := k8sGetVal(doc, "apiVersion").(string)
	kind, _ := k8sGetVal(doc, "kind").(string)
	metadata := k8sGetVal(doc, "metadata")
	nameVal := k8sGetVal(metadata, "name")
	if nameVal == nil {
		nameVal = k8sGetVal(metadata, "generateName")
	}
	var ns string
	if nsVal := k8sGetVal(metadata, "namespace"); nsVal != nil {
		ns = fmt.Sprintf("%v", nsVal)
	}
	return k8sResourceFields{
		apiVersion: apiVersion,
		kind:       kind,
		name:       fmt.Sprintf("%v", nameVal),
		namespace:  ns,
	}, true
}

// K8sResourceIdentifier returns a unique identifier for a Kubernetes resource.
// When ignoreApiVersion is false: "apiVersion:kind:namespace/name" or "apiVersion:kind:name".
// When ignoreApiVersion is true: "kind:namespace/name" or "kind:name".
func K8sResourceIdentifier(doc any, ignoreApiVersion bool) string {
	f, ok := k8sExtractFields(doc)
	if !ok {
		return ""
	}
	return f.identifier(ignoreApiVersion)
}

// K8sResourceDisplayName returns a slash-separated display name for a Kubernetes resource.
// Format: "apiVersion/kind/name" or "apiVersion/kind/namespace/name".
// Returns empty string if the document is not a valid K8s resource.
func K8sResourceDisplayName(doc any) string {
	f, ok := k8sExtractFields(doc)
	if !ok {
		return ""
	}
	return f.displayName()
}

// K8sResourceKind returns the "kind" field of a Kubernetes resource document.
// Returns empty string if the document is not a valid K8s resource (the
// zero-value k8sResourceFields has an empty kind, so no explicit guard).
func K8sResourceKind(doc any) string {
	f, _ := k8sExtractFields(doc)
	return f.kind
}

// identifier renders k8sResourceFields in the same format as K8sResourceIdentifier.
func (f k8sResourceFields) identifier(ignoreApiVersion bool) string {
	if ignoreApiVersion {
		if f.namespace != "" {
			return fmt.Sprintf("%s:%s/%s", f.kind, f.namespace, f.name)
		}
		return fmt.Sprintf("%s:%s", f.kind, f.name)
	}
	if f.namespace != "" {
		return fmt.Sprintf("%s:%s:%s/%s", f.apiVersion, f.kind, f.namespace, f.name)
	}
	return fmt.Sprintf("%s:%s:%s", f.apiVersion, f.kind, f.name)
}

// displayName renders k8sResourceFields in the same format as K8sResourceDisplayName.
func (f k8sResourceFields) displayName() string {
	if f.namespace != "" {
		return fmt.Sprintf("%s/%s/%s/%s", f.apiVersion, f.kind, f.namespace, f.name)
	}
	return fmt.Sprintf("%s/%s/%s", f.apiVersion, f.kind, f.name)
}

// k8sExtractFieldsNode extracts common fields from a K8s resource *yaml.Node
// without materializing the document subtree. Matches k8sExtractFields
// semantics: apiVersion and kind must resolve to string scalars, and metadata
// must be a mapping containing a non-null name or generateName.
func k8sExtractFieldsNode(n *yaml.Node) (k8sResourceFields, bool) {
	n = resolveNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return k8sResourceFields{}, false
	}
	apiVersion, ok := stringScalarNodeValue(lookupMappingValueNode(n, "apiVersion"))
	if !ok {
		return k8sResourceFields{}, false
	}
	kind, ok := stringScalarNodeValue(lookupMappingValueNode(n, "kind"))
	if !ok {
		return k8sResourceFields{}, false
	}
	meta := resolveNode(lookupMappingValueNode(n, "metadata"))
	if meta == nil || meta.Kind != yaml.MappingNode {
		return k8sResourceFields{}, false
	}
	nameNode := lookupMappingValueNode(meta, "name")
	if isNullNode(nameNode) {
		nameNode = lookupMappingValueNode(meta, "generateName")
		if isNullNode(nameNode) {
			return k8sResourceFields{}, false
		}
	}
	var ns string
	if nsNode := lookupMappingValueNode(meta, "namespace"); !isNullNode(nsNode) {
		ns = formatK8sFieldNode(nsNode)
	}
	return k8sResourceFields{
		apiVersion: apiVersion,
		kind:       kind,
		name:       formatK8sFieldNode(nameNode),
		namespace:  ns,
	}, true
}

func isKubernetesResourceNode(n *yaml.Node) bool {
	_, ok := k8sExtractFieldsNode(n)
	return ok
}

func stringScalarNodeValue(n *yaml.Node) (string, bool) {
	n = resolveNode(n)
	if n == nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	s, ok := resolveScalar(n).(string)
	return s, ok
}

func formatK8sFieldNode(n *yaml.Node) string {
	return sprintIdentifier(nodeToInterface(n))
}

// identifierFromMap extracts an identifier value from an *OrderedMap or
// map[string]any, checking additionalIdentifiers first and then "name" and "id".
func identifierFromMap(val any, additionalIdentifiers []string) any {
	for _, field := range additionalIdentifiers {
		if v, ok := mapLookup(val, field); ok {
			return v
		}
	}
	if name, ok := mapLookup(val, "name"); ok {
		return name
	}
	if id, ok := mapLookup(val, "id"); ok {
		return id
	}
	return nil
}

// IdentifierWithAdditional gets an identifier value from a map,
// checking default fields (name, id) and any additional specified fields.
func IdentifierWithAdditional(m map[string]any, additionalIdentifiers []string) any {
	return identifierFromMap(m, additionalIdentifiers)
}

// CanMatchByIdentifierWithAdditional checks if list items can be matched by identifier,
// including additional identifier fields.
func CanMatchByIdentifierWithAdditional(list []any, additionalIdentifiers []string) bool {
	hasIdentifier := false
	for _, item := range list {
		switch item.(type) {
		case *OrderedMap, map[string]any:
		default:
			// Not a map, can't match by identifier
			return false
		}
		if isComparableIdentifier(identifierFromMap(item, additionalIdentifiers)) {
			hasIdentifier = true
		}
	}
	return hasIdentifier
}

// isComparableIdentifier returns true when a value can be safely used as a Go map key.
func isComparableIdentifier(id any) bool {
	if id == nil {
		return false
	}
	return reflect.TypeOf(id).Comparable()
}

// matchK8sDocuments matches Kubernetes documents from two slices by their
// identifiers directly on parsed *yaml.Node trees.
func matchK8sDocuments(from, to []*yaml.Node, opts *Options) (matched map[int]int, unmatchedFrom, unmatchedTo []int) {
	matched = make(map[int]int)
	ignoreApiVersion := opts != nil && opts.IgnoreApiVersion

	toIndex := make(map[string]int)
	toMatched := make([]bool, len(to))
	for i, doc := range to {
		if f, ok := k8sExtractFieldsNode(doc); ok {
			id := f.identifier(ignoreApiVersion)
			if _, exists := toIndex[id]; !exists {
				toIndex[id] = i
			}
		}
	}

	for i, doc := range from {
		if f, ok := k8sExtractFieldsNode(doc); ok {
			id := f.identifier(ignoreApiVersion)
			if toIdx, found := toIndex[id]; found {
				matched[i] = toIdx
				toMatched[toIdx] = true
				continue
			}
		}
		unmatchedFrom = append(unmatchedFrom, i)
	}

	for i := range to {
		if !toMatched[i] {
			unmatchedTo = append(unmatchedTo, i)
		}
	}

	return matched, unmatchedFrom, unmatchedTo
}

// detectK8sOrderChanges detects document order changes among matched K8s
// documents directly on *yaml.Node trees. Matched pairs share an identifier by
// definition, so only the from-side nodes are needed for identifier rendering.
func detectK8sOrderChanges(matched map[int]int, from []*yaml.Node, ignoreApiVersion bool) *Difference {
	// No early-return for len(matched) < 2: the loop builds an empty/singleton
	// pairs slice, IsSortedFunc is trivially true, orderChanged stays false,
	// and the function returns nil naturally.
	type idxPair struct{ fromIdx, toIdx int }
	pairs := make([]idxPair, 0, len(matched))
	for fromIdx, toIdx := range matched {
		pairs = append(pairs, idxPair{fromIdx, toIdx})
	}
	slices.SortFunc(pairs, func(a, b idxPair) int { return cmp.Compare(a.fromIdx, b.fromIdx) })

	if slices.IsSortedFunc(pairs, func(a, b idxPair) int { return cmp.Compare(a.toIdx, b.toIdx) }) {
		return nil
	}

	// fromOrder: identifiers in from-document source order.
	fromOrder := make([]any, len(pairs))
	for i, p := range pairs {
		f, _ := k8sExtractFieldsNode(from[p.fromIdx])
		fromOrder[i] = f.identifier(ignoreApiVersion)
	}
	// toOrder: same identifiers, re-sorted by their to-side position. Pulling
	// from `from[p.fromIdx]` (not `to[p.toIdx]`) is intentional: matched pairs
	// share an identifier under K8sResourceIdentifier, so only `from` is needed.
	slices.SortFunc(pairs, func(a, b idxPair) int { return cmp.Compare(a.toIdx, b.toIdx) })
	toOrder := make([]any, len(pairs))
	for i, p := range pairs {
		f, _ := k8sExtractFieldsNode(from[p.fromIdx])
		toOrder[i] = f.identifier(ignoreApiVersion)
	}

	// DocumentName is intentionally empty: order-change diffs span the entire
	// document set, so no single resource name applies.
	return &Difference{
		Path: k8sDocumentPath,
		Type: DiffOrderChanged,
		From: fromOrder,
		To:   toOrder,
	}
}

// k8sDocMetadata extracts the display name and kind for a Kubernetes resource
// node, returning empty strings for non-K8s documents.
func k8sDocMetadata(n *yaml.Node) (docName, docKind string) {
	if f, ok := k8sExtractFieldsNode(n); ok {
		return f.displayName(), f.kind
	}
	return "", ""
}

// walkMatchedK8sDocs invokes walk on each matched (or rename-matched) K8s
// document pair in deterministic fromIdx order, building the multi-document
// [docIdx] prefix and stamping DocumentIndex/DocumentName/DocumentKind.
// useToIdx selects the to-side document index for rename-matched pairs.
func (c *docComparator) walkMatchedK8sDocs(
	matched map[int]int,
	fromNodes, toNodes []*yaml.Node,
	useToIdx bool,
	walk func(DiffPath, *yaml.Node, *yaml.Node) []Difference,
) []Difference {
	var diffs []Difference
	for _, fromIdx := range slices.Sorted(maps.Keys(matched)) {
		toIdx := matched[fromIdx]
		docIdx := fromIdx
		if useToIdx {
			docIdx = toIdx
		}

		var pathPrefix DiffPath
		if len(fromNodes) > 1 || len(toNodes) > 1 {
			pathPrefix = DiffPath{"[" + strconv.Itoa(docIdx) + "]"}
		}

		nodeDiffs := walk(pathPrefix, fromNodes[fromIdx], toNodes[toIdx])
		docName, docKind := k8sDocMetadata(toNodes[toIdx])
		for i := range nodeDiffs {
			nodeDiffs[i].DocumentIndex = docIdx
			nodeDiffs[i].DocumentName = docName
			nodeDiffs[i].DocumentKind = docKind
		}
		diffs = append(diffs, nodeDiffs...)
	}
	return diffs
}

// compareK8sDocs compares Kubernetes document node trees by matching them on
// their resource identifier (and optional rename detection).
func (c *docComparator) compareK8sDocs(fromNodes, toNodes []*yaml.Node) []Difference {
	var diffs []Difference

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromNodes, toNodes, c.opts)

	if !c.opts.IgnoreOrderChanges {
		if orderDiff := detectK8sOrderChanges(matched, fromNodes, c.opts.IgnoreApiVersion); orderDiff != nil {
			diffs = append(diffs, *orderDiff)
		}
	}

	diffs = append(diffs, c.walkMatchedK8sDocs(matched, fromNodes, toNodes, false, c.compareNodes)...)
	// gomutants:disable-next-line BRANCH_IF reason="early-exit optimization; subsequent budget checks return nil either way"
	if c.cycles.budget.exceeded {
		return nil
	}

	renameMatched, remainingFrom, remainingTo := detectRenames(fromNodes, toNodes, unmatchedFrom, unmatchedTo, c.opts, c.cycles.budget)
	// gomutants:disable-next-line BRANCH_IF reason="early-exit optimization; the post-renameMatched budget check returns nil either way"
	if c.cycles.budget.exceeded {
		return nil
	}

	diffs = append(diffs, c.walkMatchedK8sDocs(renameMatched, fromNodes, toNodes, true, c.compareNodes)...)
	if c.cycles.budget.exceeded {
		return nil
	}

	for _, fromIdx := range remainingFrom {
		if isNullNode(fromNodes[fromIdx]) {
			continue
		}
		fromVal := nodeToInterfaceWithBudget(fromNodes[fromIdx], c.cycles.budget)
		if c.cycles.budget.exceeded {
			return nil
		}
		docName, docKind := k8sDocMetadata(fromNodes[fromIdx])
		diffs = append(diffs, Difference{
			Path:          DiffPath{"[" + strconv.Itoa(fromIdx) + "]"},
			Type:          DiffRemoved,
			From:          fromVal,
			To:            nil,
			DocumentIndex: fromIdx,
			DocumentName:  docName,
			DocumentKind:  docKind,
		})
	}

	for _, toIdx := range remainingTo {
		if isNullNode(toNodes[toIdx]) {
			continue
		}
		toVal := nodeToInterfaceWithBudget(toNodes[toIdx], c.cycles.budget)
		if c.cycles.budget.exceeded {
			return nil
		}
		docName, docKind := k8sDocMetadata(toNodes[toIdx])
		diffs = append(diffs, Difference{
			Path:          DiffPath{"[" + strconv.Itoa(toIdx) + "]"},
			Type:          DiffAdded,
			From:          nil,
			To:            toVal,
			DocumentIndex: toIdx,
			DocumentName:  docName,
			DocumentKind:  docKind,
		})
	}

	return diffs
}
