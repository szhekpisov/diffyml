// comparator.go - Core YAML comparison logic.
//
// Compares YAML documents at the AST level (as *yaml.Node trees) to detect
// semantic differences. Handles mappings, sequences (ordered, unordered, and
// identifier-matched), scalars, and multi-document files. Materializes node
// subtrees to Go values via nodeToInterface only when emitting Difference.From/
// Difference.To, never to drive recursion. Integrates with kubernetes.go for
// K8s resource matching.
package diffyml

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// minAliasExpansionBudget is the floor on container-alias expansions allowed
	// per Compare / ParseWithOrder walk. Larger documents scale proportionally
	// with their raw AST node count (nodes * aliasExpansionFactor) so valid large
	// files with >10,000 aliases succeed while compact alias bombs fail fast.
	minAliasExpansionBudget = 10_000
	aliasExpansionFactor    = 4
)

// ErrAliasExpansionLimit is returned by Compare and ParseWithOrder when
// container-alias expansion exceeds the safety budget on heavily cross-linked
// cyclic or nested YAML aliases.
var ErrAliasExpansionLimit = errors.New("alias expansion limit exceeded: YAML contains excessive nested or cyclic aliases")

// aliasBudget enforces a single shared container-alias expansion cap across
// all stages of a Compare or ParseWithOrder call.
type aliasBudget struct {
	used     int
	limit    int
	exceeded bool
}

func newAliasBudget(docs ...[]*yaml.Node) *aliasBudget {
	nodes := 0
	for _, list := range docs {
		for _, doc := range list {
			nodes += countASTNodes(doc)
		}
	}
	return &aliasBudget{limit: max(minAliasExpansionBudget, nodes*aliasExpansionFactor)}
}

// countASTNodes counts raw *yaml.Node entries in a parsed tree without
// following AliasNode pointers (strictly O(file size)).
func countASTNodes(n *yaml.Node) int {
	if n == nil {
		return 0
	}
	total := 1
	for _, c := range n.Content {
		total += countASTNodes(c)
	}
	return total
}

func (b *aliasBudget) consume() bool {
	if b.used >= b.limit {
		b.exceeded = true
		return false
	}
	b.used++
	return true
}

// docComparator carries per-comparison options and cycle/alias-budget state
// across document, node, Kubernetes, and inverse walks.
type docComparator struct {
	opts   *Options
	cycles *nodeCycleSet
}

func newDocComparator(opts *Options, budget *aliasBudget) *docComparator {
	if budget == nil {
		budget = &aliasBudget{limit: minAliasExpansionBudget}
	}
	return &docComparator{
		opts:   opts,
		cycles: &nodeCycleSet{budget: budget},
	}
}

// compareDocs compares two slices of YAML document node trees and returns
// differences. c.opts must be non-nil (Compare normalizes it before calling).
func (c *docComparator) compareDocs(from, to []*yaml.Node) ([]Difference, error) {
	var diffs []Difference
	if c.opts.DetectKubernetes && (hasKubernetesDocNode(from) || hasKubernetesDocNode(to)) {
		diffs = c.compareK8sDocs(from, to)
	} else {
		diffs = c.walkPositionalDocs(from, to, c.compareNodes)
	}
	if c.cycles.budget.exceeded {
		return nil, ErrAliasExpansionLimit
	}
	return diffs, nil
}

// walkPositionalDocs pairs documents by position, builds multi-document [i]
// path prefixes, invokes walk for each pair, and stamps DocumentIndex.
func (c *docComparator) walkPositionalDocs(from, to []*yaml.Node, walk func(DiffPath, *yaml.Node, *yaml.Node) []Difference) []Difference {
	var diffs []Difference
	maxLen := max(len(from), len(to))
	for i := range maxLen {
		var fromN, toN *yaml.Node
		if i < len(from) {
			fromN = from[i]
		}
		if i < len(to) {
			toN = to[i]
		}

		var pathPrefix DiffPath
		if maxLen > 1 {
			pathPrefix = DiffPath{"[" + strconv.Itoa(i) + "]"}
		}

		nodeDiffs := walk(pathPrefix, fromN, toN)
		for j := range nodeDiffs {
			nodeDiffs[j].DocumentIndex = i
		}
		diffs = append(diffs, nodeDiffs...)
	}

	return diffs
}

func hasKubernetesDocNode(docs []*yaml.Node) bool {
	for _, doc := range docs {
		if isKubernetesResourceNode(doc) {
			return true
		}
	}
	return false
}

// resolveNode unwraps DocumentNode wrappers and dereferences AliasNodes. Stage-2
// resolveMergeKeys removes "<<" so the comparator never sees merge keys.
// resolveAlias safely no-ops on nil / non-alias inputs, so the post-DocumentNode
// hand-off is unconditional.
func resolveNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		n = n.Content[0]
	}
	return resolveAlias(n)
}

// isNullNode reports whether a node represents a YAML null (either a true nil
// pointer, an empty DocumentNode, or a scalar with the !!null tag).
func isNullNode(n *yaml.Node) bool {
	n = resolveNode(n)
	if n == nil {
		return true
	}
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return true
	}
	return false
}

// mapEntryWrapper builds the single-key *OrderedMap wrapper used for added /
// removed map entries (matches the legacy emission shape byte-for-byte).
// nodeToInterfaceWithBudget handles nil val (returns nil), so no separate guard is needed.
func (c *docComparator) mapEntryWrapper(key string, val *yaml.Node) *OrderedMap {
	return &OrderedMap{
		Keys:   []string{key},
		Values: map[string]any{key: nodeToInterfaceWithBudget(val, c.cycles.budget)},
	}
}

// compareNodeNils centralises every null/nil case for compareNodes and reports
// (diffs, true) when it produces the final answer. The four short-circuits:
// both null → nil; only from-side null → DiffAdded; only to-side null →
// DiffModified (or nil under IgnoreValueChanges); neither null → fall through
// to Kind dispatch in the caller. Handling the to-only-null case here keeps
// the dispatch in compareNodes free of nil-toN checks.
func (c *docComparator) compareNodeNils(path DiffPath, fromN, toN *yaml.Node) ([]Difference, bool) {
	fromIsNull := isNullNode(fromN)
	toIsNull := isNullNode(toN)
	if fromIsNull && toIsNull {
		return nil, true
	}
	if fromIsNull {
		return []Difference{{
			Path: path,
			Type: DiffAdded,
			From: nil,
			To:   nodeToInterfaceWithBudget(toN, c.cycles.budget),
		}}, true
	}
	if toIsNull {
		if c.opts.IgnoreValueChanges {
			return nil, true
		}
		return []Difference{{
			Path: path,
			Type: DiffModified,
			From: nodeToInterfaceWithBudget(fromN, c.cycles.budget),
			To:   nil,
		}}, true
	}
	return nil, false
}

// nodePair identifies an active (from, to) container pair on the current
// recursion stack to detect YAML anchor/alias cycles.
type nodePair struct {
	from, to *yaml.Node
}

// nodeVisitedSet tracks visited (from, to) container pairs during deep equality
// checks. Unlike nodeCycleSet (which unwinds on return so DAG aliases are
// diffed at every reference site), equality is coinductive: once a pair is
// entered on one path, it never needs to be re-verified on another path
// (matching reflect.DeepEqual), bounding worst-case work to O(|V1|*|V2|).
type nodeVisitedSet struct {
	visited map[nodePair]struct{}
}

func (s *nodeVisitedSet) visit(fromN, toN *yaml.Node) bool {
	pair := nodePair{fromN, toN}
	if _, ok := s.visited[pair]; ok {
		return false
	}
	if s.visited == nil {
		s.visited = make(map[nodePair]struct{})
	}
	s.visited[pair] = struct{}{}
	return true
}

func (s *nodeVisitedSet) reset() {
	clear(s.visited)
}

// nodeCycleSet tracks active (from, to) container pairs along the current
// recursion path with Tarjan-style lowlink tracking so proven-equal (0-diff)
// subtrees are only memoized when no cycle inside them was cut short at a
// strictly higher active ancestor. Container alias expansions draw from the
// shared aliasBudget so modified cross-linked cycles and alias bombs fail fast.
type nodeCycleSet struct {
	active map[nodePair]int
	equal  map[nodePair]struct{}
	nextID int
	minCut int
	budget *aliasBudget
}

type cycleFrame struct {
	id         int
	prevMinCut int
}

func (s *nodeCycleSet) enter(fromN, toN *yaml.Node, viaAlias bool) (cycleFrame, bool) {
	pair := nodePair{fromN, toN}
	if cutID, ok := s.active[pair]; ok {
		s.minCut = min(s.minCut, cutID)
		return cycleFrame{}, false
	}
	if _, ok := s.equal[pair]; ok {
		return cycleFrame{}, false
	}
	if viaAlias && !s.budget.consume() {
		return cycleFrame{}, false
	}
	if s.active == nil {
		s.active = make(map[nodePair]int)
	}
	s.nextID++
	myID := s.nextID
	s.active[pair] = myID
	prevMinCut := s.minCut
	s.minCut = myID
	return cycleFrame{id: myID, prevMinCut: prevMinCut}, true
}

func (s *nodeCycleSet) leave(fromN, toN *yaml.Node, frame cycleFrame, cacheEqual bool) {
	pair := nodePair{fromN, toN}
	delete(s.active, pair)
	subCut := s.minCut
	s.minCut = min(frame.prevMinCut, subCut)

	if cacheEqual && subCut == frame.id {
		if s.equal == nil {
			s.equal = make(map[nodePair]struct{})
		}
		s.equal[pair] = struct{}{}
	}
}

func isAliasNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.AliasNode
}

// compareNodes recursively compares two YAML node trees.
// compareNodeNils handles every null/nil case (both-null, from-only-null,
// to-only-null); on fall-through both fromN and toN resolve to non-nil
// non-null nodes, so the Kind dispatch below can dereference safely.
func (c *docComparator) compareNodes(path DiffPath, fromN, toN *yaml.Node) []Difference {
	if c.cycles.budget.exceeded {
		return nil
	}
	viaAlias := isAliasNode(fromN) || isAliasNode(toN)
	if diffs, done := c.compareNodeNils(path, fromN, toN); done {
		return diffs
	}
	fromN = resolveNode(fromN)
	toN = resolveNode(toN)

	if fromN.Kind != toN.Kind {
		if c.opts.IgnoreValueChanges {
			return nil
		}
		return []Difference{{
			Path: path,
			Type: DiffModified,
			From: nodeToInterfaceWithBudget(fromN, c.cycles.budget),
			To:   nodeToInterfaceWithBudget(toN, c.cycles.budget),
		}}
	}

	switch fromN.Kind {
	case yaml.MappingNode:
		return c.compareMappingNodes(path, fromN, toN, viaAlias)
	case yaml.SequenceNode:
		return c.compareSequenceNodes(path, fromN, toN, viaAlias)
	}
	// ScalarNode: dispatch through compareScalarNodes (the only remaining
	// Kind reachable from a resolved tree post-merge).
	return c.compareScalarNodes(path, fromN, toN)
}

// compareScalarNodes compares two ScalarNodes, materializing only the typed
// values and delegating equality logic to equalValues. equalValues correctly
// reports unequal for values of different dynamic types (Go's == on `any`
// requires both type and value match), so a type-mismatch fast path would be
// behaviorally indistinguishable from this single equality check.
func (c *docComparator) compareScalarNodes(path DiffPath, fromN, toN *yaml.Node) []Difference {
	fromVal := resolveScalar(fromN)
	toVal := resolveScalar(toN)

	if equalValues(fromVal, toVal, c.opts) {
		return nil
	}
	if c.opts.IgnoreValueChanges {
		return nil
	}
	return []Difference{{Path: path, Type: DiffModified, From: fromVal, To: toVal}}
}

// compareMappingNodes compares two MappingNodes preserving the from-side's
// source order. Stage-2 resolveMergeKeys removed "<<" entries, so this is a
// straight pair iteration. Duplicate keys (possible via the legacy explicit-
// key-after-merge quirk that resolveMergeKeys preserves) are handled with
// last-write-wins value lookup, matching the legacy *OrderedMap behavior
// exactly: each occurrence in fromN.Content triggers one recursion using the
// LAST value bound to that key in fromN.
//
// Both mappings are indexed once up front (last source-order position per
// key) so the per-iteration value lookups are O(1) and overall cost stays
// O(n+m) instead of the O(n*m) a naive double linear scan would produce.
func (c *docComparator) compareMappingNodes(path DiffPath, fromN, toN *yaml.Node, viaAlias bool) (diffs []Difference) {
	frame, ok := c.cycles.enter(fromN, toN, viaAlias)
	if !ok {
		return nil
	}
	defer func() {
		c.cycles.leave(fromN, toN, frame, len(diffs) == 0)
	}()

	fromIdx := indexMappingValues(fromN)
	toIdx := indexMappingValues(toN)

	for i := 0; i+1 < len(fromN.Content); i += 2 {
		key := fromN.Content[i].Value
		fromVal := fromN.Content[fromIdx[key]+1]
		toPos, inTo := toIdx[key]

		if !inTo {
			diffs = append(diffs, Difference{
				Path: path,
				Type: DiffRemoved,
				From: c.mapEntryWrapper(key, fromVal),
				To:   nil,
			})
			continue
		}

		toVal := toN.Content[toPos+1]
		childPath := path.Append(key)
		diffs = append(diffs, c.compareNodes(childPath, fromVal, toVal)...)
	}

	// Additions: iterate toN.Content in source order and report keys absent
	// from fromN. Matches the legacy behavior of using to.Values map lookup.
	for i := 0; i+1 < len(toN.Content); i += 2 {
		key := toN.Content[i].Value
		if _, inFrom := fromIdx[key]; inFrom {
			continue
		}
		// last-write-wins on duplicate to-side keys: pull the value from the
		// recorded last position rather than the current i+1.
		toVal := toN.Content[toIdx[key]+1]
		diffs = append(diffs, Difference{
			Path: path,
			Type: DiffAdded,
			From: nil,
			To:   c.mapEntryWrapper(key, toVal),
		})
	}

	return diffs
}

// indexMappingValues records the index of the key node for each unique key in
// a MappingNode's Content slice, keeping the LAST source-order occurrence so
// last-write-wins lookup matches nodeToInterface / lookupMappingValueNode.
// The value node sits at index+1; callers add 1 to dereference. Callers must
// pass a non-nil node whose Content has even length — compareMappingNodes is
// the sole live caller and reaches here only after the Kind dispatch in
// compareNodes filters nil / non-mapping inputs.
//
// No capacity hint on the map: precise sizing would require a `len(n.Content)/2`
// expression whose ARITHMETIC_BASE mutation (`/` → `*`) is observationally
// equivalent (capacity is invisible to behaviour), so the hint was excised in
// favour of letting the map auto-grow. Mappings in this codebase are small
// enough that the missing pre-allocation does not register in benchmarks.
func indexMappingValues(n *yaml.Node) map[string]int {
	idx := make(map[string]int)
	for i := 0; i+1 < len(n.Content); i += 2 {
		idx[n.Content[i].Value] = i
	}
	return idx
}

// compareSequenceNodes compares two SequenceNodes. Dispatches to identifier-
// matched, unordered, positional, or heterogeneous-unordered strategy with
// the same semantics as the legacy compareLists.
func (c *docComparator) compareSequenceNodes(path DiffPath, fromN, toN *yaml.Node, viaAlias bool) (diffs []Difference) {
	frame, ok := c.cycles.enter(fromN, toN, viaAlias)
	if !ok {
		return nil
	}
	defer func() {
		c.cycles.leave(fromN, toN, frame, len(diffs) == 0)
	}()

	if canMatchByIdentifierNodes(fromN.Content, c.opts) && canMatchByIdentifierNodes(toN.Content, c.opts) {
		return c.compareSequenceNodesByIdentifier(path, fromN, toN)
	}

	if c.opts.IgnoreOrderChanges || areSequenceItemsHeterogeneous(fromN, toN) {
		return c.compareSequenceNodesUnordered(path, fromN, toN)
	}

	return c.compareSequenceNodesPositional(path, fromN, toN)
}

// areSequenceItemsHeterogeneous mirrors areListItemsHeterogeneous on nodes:
// single-key map items with distinct keys across the two lists indicate a
// heterogeneous shape (e.g. {namespaceSelector: ...} vs {ipBlock: ...}).
// Both lists must consist entirely of single-key MappingNodes; the union of
// their first keys must exceed one entry for the shape to qualify as
// heterogeneous.
func areSequenceItemsHeterogeneous(fromN, toN *yaml.Node) bool {
	fromKeys, ok := singleKeyMappingFirstKeys(fromN.Content)
	if !ok {
		return false
	}
	toKeys, ok := singleKeyMappingFirstKeys(toN.Content)
	if !ok {
		return false
	}
	if len(fromKeys) == 0 || len(toKeys) == 0 {
		return false
	}
	for k := range toKeys {
		fromKeys[k] = true
	}
	return len(fromKeys) > 1
}

// singleKeyMappingFirstKeys collects the first-key set across items. The
// second return is true only when every item resolves to a single-key
// MappingNode (Content of length 2). On false the partially-populated key set
// flows back deliberately: areSequenceItemsHeterogeneous tests pass inputs
// like `[{a:1}, scalar]` where the partial `{a}` set, combined with skipping
// the `!ok` early return (mutant), would fold the to-side keys into the
// partial set and mis-classify the shape as heterogeneous. Returning nil here
// would silently neuter those mutation kills by making the downstream
// `len(fromKeys) == 0` guard catch the mutated path. resolveNode handles
// DocumentNode/AliasNode wrappers, including the cycle-collapse-to-nil case.
func singleKeyMappingFirstKeys(items []*yaml.Node) (map[string]bool, bool) {
	keys := make(map[string]bool, len(items))
	for _, item := range items {
		item = resolveNode(item)
		if item == nil || item.Kind != yaml.MappingNode {
			return keys, false
		}
		if len(item.Content) != 2 {
			return keys, false
		}
		keys[item.Content[0].Value] = true
	}
	return keys, true
}

// compareSequenceNodesPositional compares sequences by index.
func (c *docComparator) compareSequenceNodesPositional(path DiffPath, fromN, toN *yaml.Node) []Difference {
	var diffs []Difference
	from := fromN.Content
	to := toN.Content
	minLen := min(len(from), len(to))

	for i := range minLen {
		childPath := path.Append(strconv.Itoa(i))
		diffs = append(diffs, c.compareNodes(childPath, from[i], to[i])...)
	}
	for i := minLen; i < len(to); i++ {
		diffs = append(diffs, Difference{
			Path: path.Append(strconv.Itoa(i)),
			Type: DiffAdded,
			From: nil,
			To:   nodeToInterfaceWithBudget(to[i], c.cycles.budget),
		})
	}
	for i := minLen; i < len(from); i++ {
		diffs = append(diffs, Difference{
			Path: path.Append(strconv.Itoa(i)),
			Type: DiffRemoved,
			From: nodeToInterfaceWithBudget(from[i], c.cycles.budget),
			To:   nil,
		})
	}

	return diffs
}

// nodeHasAlias reports whether n contains an AliasNode anywhere in its AST
// subtree (strictly O(subtree AST size)).
func nodeHasAlias(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode {
		return true
	}
	for _, c := range n.Content {
		if nodeHasAlias(c) {
			return true
		}
	}
	return false
}

// iotaIndices returns [0, 1, ..., n-1] for unordered sequence matching.
func iotaIndices(n int) []int {
	idxs := make([]int, n)
	for i := range idxs {
		idxs[i] = i
	}
	return idxs
}

// scalarMatchKey returns a comparable Go map key for n when n resolves to a
// scalar or null that can be matched in O(1) via hash lookup under opts.
// Returns (nil, false) for containers or JSON-like strings when
// opts.FormatStrings is enabled.
func scalarMatchKey(n *yaml.Node, opts *Options) (any, bool) {
	if isNullNode(n) {
		return nil, true
	}
	n = resolveNode(n)
	if n.Kind != yaml.ScalarNode {
		return nil, false
	}
	val := resolveScalar(n)
	if s, ok := val.(string); ok {
		if opts != nil {
			if opts.FormatStrings && couldBeJSON(strings.TrimSpace(s)) {
				return nil, false
			}
			if opts.IgnoreWhitespaceChanges {
				return strings.TrimSpace(s), true
			}
		}
		return s, true
	}
	return val, true
}

// matchUnorderedIndices finds exact matches between from[fromIdxs] and
// to[toIdxs] using O(1) hash bucketing for comparable scalars/nulls and
// cycle-safe node-level deep equality for containers and JSON-formatted strings.
// fromMatch[fi] holds the matched position in toIdxs (tj), or -1 if unmatched;
// toMatched[tj] reports whether toIdxs[tj] was claimed by a match.
func matchUnorderedIndices(from, to []*yaml.Node, fromIdxs, toIdxs []int, opts *Options) (fromMatch []int, toMatched []bool) {
	fromMatch = make([]int, len(fromIdxs))
	toMatched = make([]bool, len(toIdxs))

	var scalarBuckets map[any][]int
	var complexTo []int
	for tj, toIdx := range toIdxs {
		if key, ok := scalarMatchKey(to[toIdx], opts); ok {
			if scalarBuckets == nil {
				scalarBuckets = make(map[any][]int)
			}
			scalarBuckets[key] = append(scalarBuckets[key], tj)
		} else {
			complexTo = append(complexTo, tj)
		}
	}

	var eqVisited nodeVisitedSet
	for fi, fromIdx := range fromIdxs {
		fromMatch[fi] = -1
		if key, ok := scalarMatchKey(from[fromIdx], opts); ok {
			if bucket := scalarBuckets[key]; len(bucket) > 0 {
				tj := bucket[0]
				scalarBuckets[key] = bucket[1:]
				fromMatch[fi] = tj
				toMatched[tj] = true
			}
			continue
		}
		for _, tj := range complexTo {
			if toMatched[tj] {
				continue
			}
			eqVisited.reset()
			if eqVisited.equalNodes(from[fromIdx], to[toIdxs[tj]], opts) {
				fromMatch[fi] = tj
				toMatched[tj] = true
				break
			}
		}
	}
	return fromMatch, toMatched
}

// compareSequenceNodesUnordered compares sequences ignoring order. Exact
// matches drop out first regardless of position, then remaining items are
// paired positionally via compareNodes for precise nested diffs.
func (c *docComparator) compareSequenceNodesUnordered(path DiffPath, fromN, toN *yaml.Node) []Difference {
	return c.compareUnidentifiedItems(path, fromN.Content, toN.Content, iotaIndices(len(fromN.Content)), iotaIndices(len(toN.Content)))
}

// seqIDIndex holds the identifier index built for one side of an
// identifier-matched sequence, shared by normal diff and inverse walks.
type seqIDIndex struct {
	byID   map[any]int // comparable identifier -> last source-order index
	itemID []any       // itemID[i] is items[i]'s comparable identifier, or nil
	noID   []int       // indices of items without a comparable identifier
}

func (idx seqIDIndex) idCount() int {
	return len(idx.itemID) - len(idx.noID)
}

func indexSequenceByID(items []*yaml.Node, opts *Options) seqIDIndex {
	idx := seqIDIndex{
		byID:   make(map[any]int, len(items)),
		itemID: make([]any, len(items)),
	}
	for i, item := range items {
		id := getIdentifierNode(item, opts)
		if isComparableIdentifier(id) {
			idx.byID[id] = i
			idx.itemID[i] = id
			continue
		}
		idx.noID = append(idx.noID, i)
	}
	return idx
}

// detectListOrderChanges detects order changes among matched list identifiers.
// Kept on the identifier-any view since identifiers are scalar Go values.
// The < 2 short-circuit is intentionally omitted: with 0 or 1 common entries
// the to-order sort and the slices.Equal comparison both no-op into "no
// change", so the dedicated guard would be a redundant fast path.
func detectListOrderChanges(path DiffPath, from, to seqIDIndex) *Difference {
	hasUniqueIDs := from.idCount() == len(from.byID) && len(to.byID) == to.idCount()
	if !hasUniqueIDs {
		return nil
	}

	var commonFromOrder []any
	for _, id := range from.itemID {
		// Unidentified slots hold nil, which is never inserted into to.byID.
		if _, ok := to.byID[id]; ok {
			commonFromOrder = append(commonFromOrder, id)
		}
	}

	commonToOrder := make([]any, len(commonFromOrder))
	copy(commonToOrder, commonFromOrder)
	slices.SortStableFunc(commonToOrder, func(a, b any) int {
		return cmp.Compare(to.byID[a], to.byID[b])
	})

	if slices.Equal(commonFromOrder, commonToOrder) {
		return nil
	}

	return &Difference{
		Path: path,
		Type: DiffOrderChanged,
		From: commonFromOrder,
		To:   commonToOrder,
	}
}

// compareUnidentifiedItems handles items in an unordered or identifier-matched
// list that don't have a usable identifier. Drops exact matches first then
// pairs remainders positionally.
func (c *docComparator) compareUnidentifiedItems(path DiffPath, from, to []*yaml.Node, fromNoID, toNoID []int) []Difference {
	fromMatch, toMatched := matchUnorderedIndices(from, to, fromNoID, toNoID, c.opts)

	var diffs []Difference
	fi, tj := 0, 0
	for fi < len(fromNoID) && tj < len(toNoID) {
		if fromMatch[fi] >= 0 {
			fi++
			continue
		}
		if toMatched[tj] {
			tj++
			continue
		}
		diffs = append(diffs, c.compareNodes(path.Append(strconv.Itoa(fromNoID[fi])), from[fromNoID[fi]], to[toNoID[tj]])...)
		fi++
		tj++
	}
	for ; fi < len(fromNoID); fi++ {
		if fromMatch[fi] >= 0 {
			continue
		}
		diffs = append(diffs, Difference{
			Path: path.Append(strconv.Itoa(fromNoID[fi])),
			Type: DiffRemoved,
			From: nodeToInterfaceWithBudget(from[fromNoID[fi]], c.cycles.budget),
		})
	}
	for ; tj < len(toNoID); tj++ {
		if toMatched[tj] {
			continue
		}
		diffs = append(diffs, Difference{
			Path: path.Append(strconv.Itoa(toNoID[tj])),
			Type: DiffAdded,
			To:   nodeToInterfaceWithBudget(to[toNoID[tj]], c.cycles.budget),
		})
	}
	return diffs
}

// compareSequenceNodesByIdentifier compares sequences by their identifier
// field (typically "name"/"id" or AdditionalIdentifiers). Items with matching
// identifiers are diffed at the child path (dyff-style); unmatched items are
// reported at the parent path.
func (c *docComparator) compareSequenceNodesByIdentifier(path DiffPath, fromN, toN *yaml.Node) []Difference {
	from := fromN.Content
	to := toN.Content
	fromIdx := indexSequenceByID(from, c.opts)
	toIdx := indexSequenceByID(to, c.opts)

	var diffs []Difference
	if !c.opts.IgnoreOrderChanges {
		if orderDiff := detectListOrderChanges(path, fromIdx, toIdx); orderDiff != nil {
			diffs = append(diffs, *orderDiff)
		}
	}

	// Modified / removed items (preserving from-side source order).
	for _, id := range fromIdx.itemID {
		if id == nil {
			continue
		}
		fromPos := fromIdx.byID[id]
		fromItem := from[fromPos]
		toPos, ok := toIdx.byID[id]
		if !ok {
			diffs = append(diffs, Difference{
				Path:      path,
				patchPath: path.Append(strconv.Itoa(fromPos)),
				Type:      DiffRemoved,
				From:      nodeToInterfaceWithBudget(fromItem, c.cycles.budget),
				To:        nil,
			})
			continue
		}
		childPath := path.Append(sprintIdentifier(id))
		childDiffs := c.compareNodes(childPath, fromItem, to[toPos])
		idxSeg := strconv.Itoa(fromPos)
		for j := range childDiffs {
			if childDiffs[j].patchPath == nil {
				childDiffs[j].patchPath = slices.Clone(childDiffs[j].Path)
			}
			childDiffs[j].patchPath[len(path)] = idxSeg
		}
		diffs = append(diffs, childDiffs...)
	}

	// Added items (unmatched identifier on the to side), preserving to-side order.
	for i, id := range toIdx.itemID {
		if id == nil {
			continue
		}
		if _, inFrom := fromIdx.byID[id]; !inFrom {
			diffs = append(diffs, Difference{
				Path:      path,
				patchPath: path.Append("-"),
				Type:      DiffAdded,
				From:      nil,
				To:        nodeToInterfaceWithBudget(to[i], c.cycles.budget),
			})
		}
	}

	// Fallback for items without usable identifiers.
	diffs = append(diffs, c.compareUnidentifiedItems(path, from, to, fromIdx.noID, toIdx.noID)...)

	return diffs
}

// equalValues compares two scalar values for equality, honoring the relevant
// Options flags (FormatStrings JSON-canonical compare, IgnoreWhitespaceChanges).
func equalValues(from, to any, opts *Options) bool {
	if fromStr, ok := from.(string); ok {
		if toStr, ok := to.(string); ok {
			return equalStrings(fromStr, toStr, opts)
		}
	}

	return from == to
}

func equalStrings(fromStr, toStr string, opts *Options) bool {
	if fromStr == toStr {
		return true
	}
	if opts != nil {
		if opts.FormatStrings && couldBeJSON(fromStr) && couldBeJSON(toStr) {
			if equal, matched := jsonCanonicalEqual(fromStr, toStr); matched {
				return equal
			}
		}
		if opts.IgnoreWhitespaceChanges {
			return strings.TrimSpace(fromStr) == strings.TrimSpace(toStr)
		}
	}
	return false
}

// couldBeJSON returns true if s starts with '{' or '[', indicating it might be
// a JSON object or array. Used as a cheap pre-check to avoid expensive
// json.Unmarshal calls on strings that are clearly not JSON.
func couldBeJSON(s string) bool {
	return len(s) >= 2 && (s[0] == '{' || s[0] == '[')
}

// jsonCanonicalEqual attempts to parse both strings as JSON and compares their
// canonical forms. Returns (equal, true) if both parsed; (false, false) if not.
func jsonCanonicalEqual(a, b string) (bool, bool) {
	var va, vb any
	if err := json.Unmarshal([]byte(a), &va); err != nil {
		return false, false
	}
	if err := json.Unmarshal([]byte(b), &vb); err != nil {
		return false, false
	}
	ca, _ := json.Marshal(va)
	cb, _ := json.Marshal(vb)
	return bytes.Equal(ca, cb), true
}

// equalNodes reports whether two YAML node trees are deeply equal under opts
// without materializing either subtree to an any view. For cyclic inputs it
// checks coinductive structural equality (bisimulation), bounding work via s.
func (s *nodeVisitedSet) equalNodes(fromN, toN *yaml.Node, opts *Options) bool {
	// Match nodeToInterface null semantics: nil / empty-doc / !!null scalar all
	// collapse to nil, so two nulls are equal and a null vs non-null is not.
	fromNull, toNull := isNullNode(fromN), isNullNode(toN)
	if fromNull || toNull {
		return fromNull && toNull
	}
	fromN = resolveNode(fromN)
	toN = resolveNode(toN)

	if fromN.Kind != toN.Kind {
		return false
	}

	switch fromN.Kind {
	case yaml.MappingNode:
		return s.equalMapping(fromN, toN, opts, indexMappingValues(fromN), indexMappingValues(toN))
	case yaml.SequenceNode:
		return s.equalSequence(fromN, toN, opts)
	default:
		// ScalarNode: isNullNode already excluded !!null on both sides.
		// Fast-path !!str scalars directly to avoid boxing into any.
		// gomutants:disable-next-line BRANCH_IF reason="fast-path optimization avoiding any boxing; falling through to equalValues(resolveScalar(...)) returns the same result"
		if fromN.Tag == "!!str" && toN.Tag == "!!str" {
			return equalStrings(fromN.Value, toN.Value, opts)
		}
		return equalValues(resolveScalar(fromN), resolveScalar(toN), opts)
	}
}

// equalMapping compares two MappingNodes for deep equality using value indices
// supplied by the caller, so callers that already built them (e.g. inverse.go)
// do not pay for a second index pass.
func (s *nodeVisitedSet) equalMapping(fromN, toN *yaml.Node, opts *Options, fromIdx, toIdx map[string]int) bool {
	if len(fromIdx) != len(toIdx) {
		return false
	}
	if !s.visit(fromN, toN) {
		return true
	}
	for key, fromPos := range fromIdx {
		toPos, ok := toIdx[key]
		if !ok {
			return false
		}
		if !s.equalNodes(fromN.Content[fromPos+1], toN.Content[toPos+1], opts) {
			return false
		}
	}
	return true
}

// equalSequence checks equal length and positional deep equality on two
// SequenceNodes.
func (s *nodeVisitedSet) equalSequence(fromN, toN *yaml.Node, opts *Options) bool {
	if len(fromN.Content) != len(toN.Content) {
		return false
	}
	if !s.visit(fromN, toN) {
		return true
	}
	for i := range fromN.Content {
		if !s.equalNodes(fromN.Content[i], toN.Content[i], opts) {
			return false
		}
	}
	return true
}

// sprintIdentifier converts an identifier value to a string.
// Fast-paths common types (string, int) to avoid fmt.Sprint overhead.
func sprintIdentifier(id any) string {
	switch v := id.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	default:
		return fmt.Sprint(id)
	}
}
