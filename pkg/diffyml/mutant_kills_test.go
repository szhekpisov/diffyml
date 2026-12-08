// Tests in this file target specific surviving mutants discovered by
// gomutants. Each test is annotated with the mutant it pins. Adjacent
// behavioral tests live alongside their feature files; this file collects
// the ones whose purpose is mutation-kill rather than feature coverage.
package diffyml

import (
	"bytes"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// --- chroot.go ---

// TestNavigateToPath_AliasMappingValue exercises the in-loop `resolveNode`
// call in navigateToPath. lookupMappingValueNode returns the AliasNode as-is,
// so without the loop-top resolve the next segment would see Kind=AliasNode
// and bail with "expected map". Kills the loop-top STATEMENT_REMOVE mutant.
func TestNavigateToPath_AliasMappingValue(t *testing.T) {
	doc := nodeFromYAML(t, `
defaults: &d
  port: 80
config: *d
`)
	result, err := navigateToPath(doc, "config.port")
	if err != nil {
		t.Fatalf("navigateToPath(\"config.port\") failed: %v", err)
	}
	if got := nodeToInterface(result); got != 80 {
		t.Errorf("expected port=80, got %v", got)
	}
}

// cyclicAliasMapping returns a synthetic DocumentNode whose top-level mapping
// has one key `key` whose value is a self-referential AliasNode. resolveNode
// will resolve that alias to nil via resolveAlias's cycle guard, exercising
// the nil-current branches of navigateToPath.
func cyclicAliasMapping(key string) *yaml.Node {
	cyclic := &yaml.Node{Kind: yaml.AliasNode}
	cyclic.Alias = cyclic
	return &yaml.Node{
		Kind: yaml.DocumentNode,
		Content: []*yaml.Node{
			{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
				Content: []*yaml.Node{
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
					cyclic,
				},
			},
		},
	}
}

// TestNavigateToPath_CyclicAliasBeforeIndex pins the `current == nil` guard
// on the index branch of navigateToPath: after the loop-top unwrap resolves a
// cyclic alias to nil, the index check must short-circuit instead of
// dereferencing `current.Kind`.
// Kills EXPRESSION_REMOVE `current == nil → false` at chroot.go:52:7.
func TestNavigateToPath_CyclicAliasBeforeIndex(t *testing.T) {
	doc := cyclicAliasMapping("items")
	_, err := navigateToPath(doc, "items[0]")
	if err == nil {
		t.Fatal("expected error navigating index into cyclic-alias value, got nil")
	}
}

// TestNavigateToPath_CyclicAliasBeforeKey is the map-key twin of the above.
// Kills EXPRESSION_REMOVE `current == nil → false` at chroot.go:69:6.
func TestNavigateToPath_CyclicAliasBeforeKey(t *testing.T) {
	doc := cyclicAliasMapping("config")
	_, err := navigateToPath(doc, "config.field")
	if err == nil {
		t.Fatal("expected error navigating key into cyclic-alias value, got nil")
	}
}

// TestApplyChroot_CyclicAliasListToDocuments covers the `target != nil` guard
// in applyChroot's listToDocuments branch. With a chroot that lands on a
// cyclic alias, resolveNode yields nil and the SequenceNode-expand path
// must be skipped — the function falls through to the single-doc wrap.
// Kills the `target != nil → true` EXPRESSION_REMOVE mutant.
func TestApplyChroot_CyclicAliasListToDocuments(t *testing.T) {
	doc := cyclicAliasMapping("items")
	result, err := applyChroot(doc, "items", true)
	if err != nil {
		t.Fatalf("applyChroot on cyclic-alias value failed: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected single-doc wrap (target unwraps to nil, not a sequence), got %d docs", len(result))
	}
}

// --- comparator.go ---

// TestIndexMappingValues_OddContentIgnoresTrailingUnpaired pins the
// `i+1 < len(n.Content)` boundary on indexMappingValues' pair iteration. A
// MappingNode with odd Content (a synthetic shape — yaml.v3 never emits one)
// holds a trailing key with no value; under `<=`, the loop would advance
// once more and add the unpaired key to the index.
// Kills CONDITIONALS_BOUNDARY at comparator.go:i+1<len in indexMappingValues.
func TestIndexMappingValues_OddContentIgnoresTrailingUnpaired(t *testing.T) {
	n := oddContentMapping("dangling")
	idx := indexMappingValues(n)
	if len(idx) != 0 {
		t.Errorf("odd-Content mapping must skip the trailing unpaired key, got idx=%v", idx)
	}
	if _, has := idx["dangling"]; has {
		t.Error("unpaired key 'dangling' must not appear in the index")
	}
}

// TestResolveNode_DocumentScalar pins that a non-empty DocumentNode hands
// back its single Content entry. Locks the `n = n.Content[0]` step against
// STATEMENT_REMOVE / DocumentNode-branch BRANCH_IF mutations.
func TestResolveNode_DocumentScalar(t *testing.T) {
	scalar := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x"}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{scalar}}
	if got := resolveNode(doc); got != scalar {
		t.Errorf("DocumentNode should resolve to its single content entry, got %v", got)
	}
}

// TestResolveNode_DocumentWithNilContentEntry pins the nil-tolerance after
// the `n = n.Content[0]` step when Content[0] is nil.
func TestResolveNode_DocumentWithNilContentEntry(t *testing.T) {
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{nil}}
	if got := resolveNode(doc); got != nil {
		t.Errorf("DocumentNode with nil Content[0] should resolve to nil, got %v", got)
	}
}

// TestIsNullNode_DocumentWrappingNullScalar pins the leading
// `n = resolveNode(n)` step in isNullNode: without it, a DocumentNode wrapper
// would mask the underlying !!null scalar and the function would report false.
// Kills STATEMENT_REMOVE at comparator.go:95:2.
func TestIsNullNode_DocumentWrappingNullScalar(t *testing.T) {
	nullScalar := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "~"}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{nullScalar}}
	if !isNullNode(doc) {
		t.Error("DocumentNode wrapping a !!null scalar should be reported as null")
	}
}

// TestIsNullNode_NonScalarWithNullTag pins the Kind == ScalarNode guard:
// a MappingNode (or any non-scalar) tagged "!!null" must NOT be reported as
// null — only scalars with that tag qualify.
// Kills EXPRESSION_REMOVE `n.Kind == yaml.ScalarNode → true` at comparator.go:99:5.
func TestIsNullNode_NonScalarWithNullTag(t *testing.T) {
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!null"}
	if isNullNode(mapping) {
		t.Error("MappingNode with !!null tag should not be reported as null")
	}
}

// TestIsNullNode_NullScalar pins that a plain ScalarNode tagged !!null reports
// true. Covers the `n.Kind == yaml.ScalarNode` and `n.Tag == "!!null"` halves
// of the conjunct, plus the return-true block.
// Kills CONDITIONALS_NEGATION at 99:12 and BRANCH_IF at 99:52.
func TestIsNullNode_NullScalar(t *testing.T) {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "~"}
	if !isNullNode(n) {
		t.Error("ScalarNode tagged !!null should be reported as null")
	}
}

// oddContentMapping constructs a malformed MappingNode whose Content slice has
// odd length — a single key without a paired value. Real YAML never produces
// this shape, but comparator/lookup loops bound by `i+1 < len(Content)` must
// still tolerate it; the boundary mutant `< → <=` would slip past the end
// of the slice and panic on the implicit value access.
func oddContentMapping(key string) *yaml.Node {
	return &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		},
	}
}

// TestCompareMappingNodes_OddContentFrom pins the `i+1 < len(fromN.Content)`
// boundary in compareMappingNodes' from-iteration loop.
// Kills CONDITIONALS_BOUNDARY at comparator.go:232:18.
func TestCompareMappingNodes_OddContentFrom(t *testing.T) {
	from := oddContentMapping("lonely")
	to := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("compareMappingNodes panicked on odd-Content from: %v", r)
		}
	}()
	diffs := newDocComparator(&Options{}, nil).compareMappingNodes(DiffPath{}, from, to, false)
	if len(diffs) != 0 {
		t.Errorf("expected no diffs from odd-Content trailing key, got %d", len(diffs))
	}
}

// TestCompareMappingNodes_OddContentTo pins the `i+1 < len(toN.Content)`
// boundary in compareMappingNodes' to-iteration loop.
// Kills CONDITIONALS_BOUNDARY at comparator.go:253:18.
func TestCompareMappingNodes_OddContentTo(t *testing.T) {
	from := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	to := oddContentMapping("lonely")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("compareMappingNodes panicked on odd-Content to: %v", r)
		}
	}()
	diffs := newDocComparator(&Options{}, nil).compareMappingNodes(DiffPath{}, from, to, false)
	if len(diffs) != 0 {
		t.Errorf("expected no diffs from odd-Content trailing to-side key, got %d", len(diffs))
	}
}

// TestCompareSequenceNodesByIdentifier_AllRemovedAccumulate pins the
// `continue` in the matched-id loop: with `break` instead, only the first
// removed item would be reported.
// Kills INVERT_LOOP_CTRL at comparator.go:594:4.
func TestCompareSequenceNodesByIdentifier_AllRemovedAccumulate(t *testing.T) {
	from := nodeFromYAML(t, "- name: a\n- name: b\n- name: c\n").Content[0]
	to := nodeFromYAML(t, "- name: d\n").Content[0]
	diffs := newDocComparator(&Options{}, nil).compareSequenceNodes(DiffPath{}, from, to, false)
	removed := 0
	for _, d := range diffs {
		if d.Type == DiffRemoved {
			removed++
		}
	}
	if removed != 3 {
		t.Errorf("expected 3 DiffRemoved entries (a, b, c), got %d (diffs=%+v)", removed, diffs)
	}
}

// TestCompareSequenceNodesByIdentifier_AddedAfterUnidentifiedItem pins the
// `continue` in the to-side added-items loop: with `break`, an added item
// appearing after an item without a usable identifier would be missed.
// Kills INVERT_LOOP_CTRL at comparator.go:606:4.
func TestCompareSequenceNodesByIdentifier_AddedAfterUnidentifiedItem(t *testing.T) {
	from := nodeFromYAML(t, "- name: z\n").Content[0]
	// to[0] has no name/id (just a value field) so its identifier is nil and
	// the matched-id added loop continues past it; to[1] has a name and must
	// still be flagged as added.
	to := nodeFromYAML(t, "- value: 1\n- name: y\n").Content[0]
	diffs := newDocComparator(&Options{}, nil).compareSequenceNodes(DiffPath{}, from, to, false)
	hasAddedY := false
	for _, d := range diffs {
		if d.Type != DiffAdded {
			continue
		}
		om, ok := d.To.(*OrderedMap)
		if !ok {
			continue
		}
		if name, _ := om.Values["name"].(string); name == "y" {
			hasAddedY = true
		}
	}
	if !hasAddedY {
		t.Errorf("expected DiffAdded for {name: y} after the unidentified item, got diffs=%+v", diffs)
	}
}

// TestAreSequenceItemsHeterogeneous_NilItem pins the resolveNode-then-nil
// guard in singleKeyMappingFirstKeys: a cyclic-alias item resolves to nil and
// must short-circuit to a non-heterogeneous result. Also doubles as the
// EXPRESSION_REMOVE kill for the `item == nil` half of the conjunct.
func TestAreSequenceItemsHeterogeneous_NilItem(t *testing.T) {
	cyclic := &yaml.Node{Kind: yaml.AliasNode}
	cyclic.Alias = cyclic
	from := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{cyclic}}
	to := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "k"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "v"},
		}},
	}}
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("a cyclic-alias item should disqualify the heterogeneous-shape check")
	}
}

// TestAreSequenceItemsHeterogeneous_AliasResolvedToMapping pins the
// resolveNode dispatch: alias items pointing at single-key mappings must be
// extracted (post-resolve) and contribute to the distinct-keys union.
func TestAreSequenceItemsHeterogeneous_AliasResolvedToMapping(t *testing.T) {
	doc := nodeFromYAML(t, `
defs:
  - &one
    a: 1
  - &two
    b: 2
from:
  - *one
to:
  - *two
`)
	root := doc.Content[0] // inside DocumentNode
	from := lookupMappingValueNode(root, "from")
	to := lookupMappingValueNode(root, "to")
	if !areSequenceItemsHeterogeneous(from, to) {
		t.Error("alias-to-mapping items with distinct first keys should be heterogeneous")
	}
}

// TestAreSequenceItemsHeterogeneous_MultiKeyDisqualifies pins the
// `len(item.Content) != 2` guard: a mapping with two keys breaks the single-
// key invariant and the function must return false.
func TestAreSequenceItemsHeterogeneous_MultiKeyDisqualifies(t *testing.T) {
	from := nodeFromYAML(t, "- a: 1\n  b: 2\n").Content[0]
	to := nodeFromYAML(t, "- c: 3\n").Content[0]
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("multi-key item must veto the heterogeneous-shape check")
	}
}

// TestAreSequenceItemsHeterogeneous_EmptyFromMultiToKey pins the
// `len(fromKeys) == 0` half of the empty-side guard. With the guard removed
// (mutant), the function would fold to-side keys into an empty from-set and
// report heterogeneous when the from list is in fact silent.
// Kills EXPRESSION_REMOVE / BRANCH_IF at comparator.go:276 (fromKeys half).
func TestAreSequenceItemsHeterogeneous_EmptyFromMultiToKey(t *testing.T) {
	from := &yaml.Node{Kind: yaml.SequenceNode}
	to := nodeFromYAML(t, "- a: 1\n- b: 2\n").Content[0]
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("empty from-side must not be reported as heterogeneous")
	}
}

// TestAreSequenceItemsHeterogeneous_MultiFromKeyEmptyTo mirrors the previous
// test for the toKeys half of the guard. With the to-side check removed, the
// function would inspect from-side distinctness while ignoring the empty
// to-side and mis-classify the shape as heterogeneous.
// Kills EXPRESSION_REMOVE at comparator.go:276:27 and INVERT_LOGICAL at 276:24.
func TestAreSequenceItemsHeterogeneous_MultiFromKeyEmptyTo(t *testing.T) {
	from := nodeFromYAML(t, "- a: 1\n- b: 2\n").Content[0]
	to := &yaml.Node{Kind: yaml.SequenceNode}
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("empty to-side must not be reported as heterogeneous")
	}
}

// TestAreSequenceItemsHeterogeneous_BadItemAfterGoodFrom pins the !ok return
// on the from-side singleKeyMappingFirstKeys call. With the partial-key
// return semantics, the from list `[{a:1}, scalar]` yields keys={a} but
// ok=false; the caller must still bail out on !ok rather than fold a-key
// into a to-side union and falsely report heterogeneous.
// Kills BRANCH_IF at comparator.go:269:9.
func TestAreSequenceItemsHeterogeneous_BadItemAfterGoodFrom(t *testing.T) {
	from := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"},
			{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		}},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "scalar-item"},
	}}
	to := nodeFromYAML(t, "- x: 1\n- y: 2\n").Content[0]
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("from list with a non-mapping tail must disqualify even with partial keys collected")
	}
}

// TestAreSequenceItemsHeterogeneous_BadItemAfterGoodTo is the symmetric kill
// for the to-side !ok return.
// Kills BRANCH_IF at comparator.go:273:9.
func TestAreSequenceItemsHeterogeneous_BadItemAfterGoodTo(t *testing.T) {
	from := nodeFromYAML(t, "- x: 1\n- y: 2\n").Content[0]
	to := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"},
			{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		}},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "scalar-item"},
	}}
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("to list with a non-mapping tail must disqualify even with partial keys collected")
	}
}

// TestAreSequenceItemsHeterogeneous_SequenceItemAsMapping pins the
// `item.Kind != yaml.MappingNode` half of singleKeyMappingFirstKeys' shape
// guard. With the guard removed (mutant), a 2-element SequenceNode would
// slip through and have its first element's Value harvested as a "key".
// Kills EXPRESSION_REMOVE at comparator.go:295:21.
func TestAreSequenceItemsHeterogeneous_SequenceItemAsMapping(t *testing.T) {
	from := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
		{Kind: yaml.SequenceNode, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fromKey"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fromVal"},
		}},
	}}
	to := nodeFromYAML(t, "- toKey: v\n").Content[0]
	if areSequenceItemsHeterogeneous(from, to) {
		t.Error("a 2-element SequenceNode item must not be treated as a single-key mapping")
	}
}

// --- identifier_node.go ---

// TestGetIdentifierNode_NilInput pins the `if n == nil { return nil }` guard
// post-resolveAlias. resolveAlias(nil)=nil, so the guard fires.
// Kills BRANCH_IF / EXPRESSION_REMOVE / CONDITIONALS_NEGATION on the nil
// check at identifier_node.go:37 (post-split).
func TestGetIdentifierNode_NilInput(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("getIdentifierNode(nil) panicked: %v", r)
		}
	}()
	if got := getIdentifierNode(nil, nil); got != nil {
		t.Errorf("expected nil for nil input, got %v", got)
	}
}

// TestGetIdentifierNode_SequenceWithNameKey pins the `Kind != MappingNode`
// guard. A synthetic 2-element SequenceNode whose first child has Value
// "name" would, without the kind guard, look like a mapping with key "name"
// and yield the second child's value. The kind guard must short-circuit
// before lookupMappingValueNode walks the sequence as pairs.
// Kills the kind-half BRANCH_IF/EXPRESSION_REMOVE mutants at
// identifier_node.go:37.
func TestGetIdentifierNode_SequenceWithNameKey(t *testing.T) {
	n := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "matched"},
	}}
	if got := getIdentifierNode(n, nil); got != nil {
		t.Errorf("non-mapping input must yield nil identifier, got %#v", got)
	}
}

// TestGetIdentifierNode_MappingReturnsValue pins the happy path so the
// CONDITIONALS_NEGATION mutants on the nil/Kind guards (which would flip
// them into rejecting valid mappings) are observable.
func TestGetIdentifierNode_MappingReturnsValue(t *testing.T) {
	doc := nodeFromYAML(t, "name: alice\n")
	if got := getIdentifierNode(doc.Content[0], nil); got != "alice" {
		t.Errorf("expected identifier \"alice\", got %#v", got)
	}
}

// TestCanMatchByIdentifierNodes_AliasItemResolved pins the resolveAlias call
// inside canMatchByIdentifierNodes' loop. With the call removed (mutant),
// alias-to-mapping items fall through to the Kind guard as AliasNodes and
// the function reports false even though the list is well-formed.
// Kills STATEMENT_REMOVE at identifier_node.go:66:3.
func TestCanMatchByIdentifierNodes_AliasItemResolved(t *testing.T) {
	doc := nodeFromYAML(t, `
defs:
  - &one
    name: a
list:
  - *one
`)
	root := doc.Content[0]
	list := lookupMappingValueNode(root, "list")
	if !canMatchByIdentifierNodes(list.Content, nil) {
		t.Error("alias-to-mapping list items must be resolved before the kind check")
	}
}

// TestCanMatchByIdentifierNodes_CyclicAliasItem pins the `item == nil` guard
// post-resolveAlias: a cyclic alias resolves to nil and the loop must
// short-circuit to false rather than dereference `item.Kind`.
// Kills EXPRESSION_REMOVE at identifier_node.go:67:6 (post-split).
func TestCanMatchByIdentifierNodes_CyclicAliasItem(t *testing.T) {
	cyclic := &yaml.Node{Kind: yaml.AliasNode}
	cyclic.Alias = cyclic
	items := []*yaml.Node{cyclic}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("canMatchByIdentifierNodes panicked on cyclic alias: %v", r)
		}
	}()
	if canMatchByIdentifierNodes(items, nil) {
		t.Error("cyclic-alias item should disqualify the list")
	}
}

// TestCanMatchByIdentifierNodes_MixedListNonMappingDisqualifies pins the
// `Kind != MappingNode` guard. With the guard removed, a list with one
// good mapping and one sequence item would still report true because the
// good mapping contributes a usable identifier — but the function's
// contract is "every item must be a mapping".
// Kills BRANCH_IF / EXPRESSION_REMOVE on the kind half at
// identifier_node.go:67.
func TestCanMatchByIdentifierNodes_MixedListNonMappingDisqualifies(t *testing.T) {
	items := []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "alice"},
		}},
		{Kind: yaml.SequenceNode, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x"},
		}},
	}
	if canMatchByIdentifierNodes(items, nil) {
		t.Error("a non-mapping item must veto the whole list")
	}
}

// TestCanMatchByIdentifierNodes_AllMappings pins the happy path so that
// CONDITIONALS_NEGATION mutants flipping `Kind != Mapping` to `Kind ==
// Mapping` (which would reject valid mappings) are observable.
func TestCanMatchByIdentifierNodes_AllMappings(t *testing.T) {
	items := []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "alice"},
		}},
	}
	if !canMatchByIdentifierNodes(items, nil) {
		t.Error("a list of mapping items with identifiers must be matchable")
	}
}

// TestLookupMappingValueNode_OddContent pins the `i+1 < len(n.Content)`
// boundary in lookupMappingValueNode. With `<=`, the loop would access
// Content[len] on the trailing dangling key and panic.
// Kills CONDITIONALS_BOUNDARY at identifier_node.go:86:18.
func TestLookupMappingValueNode_OddContent(t *testing.T) {
	n := oddContentMapping("dangling")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("lookupMappingValueNode panicked on odd Content: %v", r)
		}
	}()
	if got := lookupMappingValueNode(n, "dangling"); got != nil {
		t.Errorf("expected nil for trailing dangling key, got %v", got)
	}
}

// --- diffyml.go pathWalker.walk ---

// TestPathWalker_NestedAliasNilTarget pins the `if target == nil { return }`
// short-circuit in pathWalker.walk's AliasNode case when the alias appears
// mid-tree (non-root buf). Without the guard the function would recurse into
// walk(nil), trigger w.register() with the non-empty buf, and pollute
// pathOrder with the parent path of the broken alias.
// Kills BRANCH_IF at diffyml.go:219:20.
func TestPathWalker_NestedAliasNilTarget(t *testing.T) {
	nilAlias := &yaml.Node{Kind: yaml.AliasNode} // Alias == nil
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "broken"},
		nilAlias,
	}}
	w := pathWalker{
		pathOrder: make(map[string]int),
		opts:      &Options{},
		buf:       make([]byte, 0, 32),
	}
	w.walk(mapping)
	if _, ok := w.pathOrder["broken"]; ok {
		t.Errorf("nil-target alias must not register a path for its parent key; pathOrder=%v", w.pathOrder)
	}
}

// TestPathWalker_AliasSeenCleanupAcrossSiblings pins the
// `delete(w.aliasSeen, target)` cleanup. Two sibling mapping values that
// both reference the same anchored mapping must both descend into the
// anchor and register their nested paths. Without the cleanup the second
// reference would be blocked by the aliasSeen entry left over from the
// first descent.
// Kills STATEMENT_REMOVE at diffyml.go:230:3.
func TestPathWalker_AliasSeenCleanupAcrossSiblings(t *testing.T) {
	src := []byte(`
template: &t
  inner: v
a:
  ref: *t
b:
  ref: *t
`)
	nodes, err := parseNodes(src)
	if err != nil {
		t.Fatal(err)
	}
	order := extractPathOrder(nodes, nil, &Options{}, nil, nil)
	if _, ok := order["b.ref.inner"]; !ok {
		t.Errorf("expected b.ref.inner registered after sibling-alias cleanup; pathOrder=%v", order)
	}
}

// TestPathWalker_MappingOddContent pins the `i+1 < len(n.Content)` boundary
// in pathWalker.walk's MappingNode case. With `<=`, the loop would access
// Content[len] on a trailing dangling key and panic.
// Kills CONDITIONALS_BOUNDARY at diffyml.go:233:19.
func TestPathWalker_MappingOddContent(t *testing.T) {
	n := oddContentMapping("dangling")
	w := pathWalker{
		pathOrder: make(map[string]int),
		opts:      &Options{},
		buf:       make([]byte, 0, 32),
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("pathWalker.walk panicked on odd-Content mapping: %v", r)
		}
	}()
	w.walk(n)
}

// --- node_merge.go ---

// TestResolveMappingMergeKeys_OuterOddContent pins the
// `i+1 < len(n.Content)` boundary in resolveMappingMergeKeys' outer pair
// iteration. A malformed mapping with a trailing dangling key would,
// under `<=`, push the loop past the end of Content and panic.
// Kills CONDITIONALS_BOUNDARY at node_merge.go:70:18.
func TestResolveMappingMergeKeys_OuterOddContent(t *testing.T) {
	host := oddContentMapping("dangling")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveMappingMergeKeys panicked on odd Content: %v", r)
		}
	}()
	resolveMappingMergeKeys(host, map[*yaml.Node]bool{})
}

// TestResolveMappingMergeKeys_SourceOddContent pins the matching boundary in
// the inner source-content loop. A merge whose source happens to be a
// malformed mapping with odd Content would index past the end under `<=`.
// Kills CONDITIONALS_BOUNDARY at node_merge.go:89:20.
func TestResolveMappingMergeKeys_SourceOddContent(t *testing.T) {
	source := oddContentMapping("lone")
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		source,
	}}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveMappingMergeKeys panicked on odd-Content source: %v", r)
		}
	}()
	resolveMappingMergeKeys(host, map[*yaml.Node]bool{})
}

// TestResolveMappingMergeKeys_NilSourceFromCyclicAlias pins the
// `source == nil` guard. A self-referential merge alias resolves to nil via
// resolveAlias's cycle break; the loop must `continue` rather than
// dereference `source.Kind`.
// Kills EXPRESSION_REMOVE at node_merge.go:79:7.
func TestResolveMappingMergeKeys_NilSourceFromCyclicAlias(t *testing.T) {
	selfAlias := &yaml.Node{Kind: yaml.AliasNode}
	selfAlias.Alias = selfAlias
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		selfAlias,
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "k"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "v"},
	}}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveMappingMergeKeys panicked on cyclic merge alias: %v", r)
		}
	}()
	resolveMappingMergeKeys(host, map[*yaml.Node]bool{})
	// Even with the broken merge, the explicit pair must survive.
	if got := lookupMappingValueNode(host, "k"); got == nil || got.Value != "v" {
		t.Errorf("explicit k:v should survive a broken merge; got %v", got)
	}
}

// TestResolveMappingMergeKeys_MultipleMergesContinuePastCycle pins the
// `continue` inside the cycles[source] short-circuit. With `break`, a second
// well-formed `<<` entry following a cyclic one would be silently dropped
// and its keys would not be merged into the host.
// Kills INVERT_LOOP_CTRL at node_merge.go:84:5.
func TestResolveMappingMergeKeys_MultipleMergesContinuePastCycle(t *testing.T) {
	target := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
	}}
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	hostAlias := &yaml.Node{Kind: yaml.AliasNode, Alias: host}
	targetAlias := &yaml.Node{Kind: yaml.AliasNode, Alias: target}
	host.Content = []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		hostAlias, // refers back to host → cycles[host]==true → continue
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		targetAlias, // well-formed merge that must still be applied
	}
	resolveMappingMergeKeys(host, map[*yaml.Node]bool{})
	if got := lookupMappingValueNode(host, "a"); got == nil || got.Value != "1" {
		t.Errorf("merge after the cyclic-source entry should still apply; got %v", got)
	}
}

// TestResolveMappingMergeKeys_NestedMergeInSourceFlattens pins the
// recursive `resolveMappingMergeKeys(source, cycles)` call. Without it the
// source's own `<<` entries leak into the host as literal "<<" keys.
// Kills STATEMENT_REMOVE at node_merge.go:88:4.
func TestResolveMappingMergeKeys_NestedMergeInSourceFlattens(t *testing.T) {
	src := []byte(`
inner: &inner
  x: 1
outer: &outer
  <<: *inner
host:
  <<: *outer
  z: 3
`)
	nodes, err := parseNodes(src)
	if err != nil {
		t.Fatal(err)
	}
	root := nodes[0].Content[0]
	host := lookupMappingValueNode(root, "host")
	for i := 0; i+1 < len(host.Content); i += 2 {
		if host.Content[i].Value == "<<" {
			t.Errorf("expected nested merge to be flattened; found leftover \"<<\" in host at index %d", i)
		}
	}
	if got := lookupMappingValueNode(host, "x"); got == nil || got.Value != "1" {
		t.Errorf("expected inner.x=1 merged into host via outer; got %v", got)
	}
}

// TestResolveMappingMergeKeys_DuplicateKeyAcrossMerges pins the
// `seen[mk.Value] = true` bookkeeping. Without it, a key present in
// multiple merge sources would be appended once per source instead of just
// once (first source wins, matching nodeToInterface).
// Kills STATEMENT_REMOVE at node_merge.go:95:5.
func TestResolveMappingMergeKeys_DuplicateKeyAcrossMerges(t *testing.T) {
	s1 := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "shared"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "from-s1"},
	}}
	s2 := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "shared"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "from-s2"},
	}}
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		{Kind: yaml.AliasNode, Alias: s1},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		{Kind: yaml.AliasNode, Alias: s2},
	}}
	resolveMappingMergeKeys(host, map[*yaml.Node]bool{})
	occurrences := 0
	for i := 0; i+1 < len(host.Content); i += 2 {
		if host.Content[i].Value == "shared" {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Errorf("expected \"shared\" to appear exactly once after dedup, got %d", occurrences)
	}
}

// TestResolveMappingMergeKeys_NestedMergeInExplicitValue pins the recursive
// `resolveMergeKeysWithCycles(valNode, cycles)` call for non-merge values.
// Without it, a nested mapping under a regular key keeps its "<<" entries
// instead of having them flattened.
// Kills STATEMENT_REMOVE at node_merge.go:104:3.
func TestResolveMappingMergeKeys_NestedMergeInExplicitValue(t *testing.T) {
	src := []byte(`
inner: &inner
  x: 1
host:
  nested:
    <<: *inner
    z: 3
`)
	nodes, err := parseNodes(src)
	if err != nil {
		t.Fatal(err)
	}
	root := nodes[0].Content[0]
	host := lookupMappingValueNode(root, "host")
	nested := lookupMappingValueNode(host, "nested")
	for i := 0; i+1 < len(nested.Content); i += 2 {
		if nested.Content[i].Value == "<<" {
			t.Errorf("expected nested mapping's merge keys to be flattened; found \"<<\" at index %d", i)
		}
	}
}

// TestResolveAlias_NilInput pins the `n != nil` half of resolveAlias's loop
// condition. With the guard removed (mutant), the loop would dereference a
// nil n and panic.
// Kills EXPRESSION_REMOVE at node_merge.go:117:6.
func TestResolveAlias_NilInput(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveAlias(nil) panicked: %v", r)
		}
	}()
	if got := resolveAlias(nil); got != nil {
		t.Errorf("resolveAlias(nil) should return nil, got %v", got)
	}
}

// TestResolveMappingMergeKeys_OddSourceTailDropped pins the `j+1 < len` pair
// boundary inside resolveMappingMergeKeys's source-flatten loop. A merge
// source with a malformed odd-length Content must drop the trailing dangling
// entry without panicking — the boundary mutant `<=` would push the loop past
// the end and panic on `source.Content[j+1]`. Also locks the (k, v) pairing
// against any reshuffle of the appended entries.
// Kills CONDITIONALS_BOUNDARY and STATEMENT_REMOVE at the inline pair loop.
func TestResolveMappingMergeKeys_OddSourceTailDropped(t *testing.T) {
	src := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "dangling"},
	}}
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		{Kind: yaml.AliasNode, Alias: src},
	}}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveMergeKeys panicked on odd-Content merge source: %v", r)
		}
	}()
	resolveMergeKeys(host)
	if len(host.Content) != 2 {
		t.Fatalf("expected single merged pair after dropping dangling tail, got %d entries", len(host.Content))
	}
	if k, v := host.Content[0], host.Content[1]; k.Value != "a" || v.Value != "1" {
		t.Errorf("expected merged pair a=1 in order, got %s=%s", k.Value, v.Value)
	}
}

// TestResolveMappingMergeKeys_SourceFlattenViaAliasOnly pins the recursive
// `resolveMappingMergeKeys(source, cycles)` call inside the merge branch.
// In a synthetic tree where the merge source is reachable ONLY via an alias
// (never visited as a direct mapping value), the outer recursion never
// flattens it, so the in-merge recursive call is the sole opportunity. With
// the call removed (mutant), the source's own "<<" entries leak through and
// get appended verbatim into the host's Content.
// Kills STATEMENT_REMOVE at node_merge.go:91 (the in-merge recursive
// flatten).
func TestResolveMappingMergeKeys_SourceFlattenViaAliasOnly(t *testing.T) {
	inner := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x"},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
	}}
	innerAlias := &yaml.Node{Kind: yaml.AliasNode, Alias: inner}
	hidden := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		innerAlias,
	}}
	hiddenAlias := &yaml.Node{Kind: yaml.AliasNode, Alias: hidden}
	host := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
		hiddenAlias,
	}}
	resolveMergeKeys(host)
	for i := 0; i+1 < len(host.Content); i += 2 {
		if host.Content[i].Value == "<<" {
			t.Errorf("hidden source must be flattened in-place; found leftover \"<<\" in host at index %d", i)
		}
	}
	if got := lookupMappingValueNode(host, "x"); got == nil || got.Value != "1" {
		t.Errorf("expected x=1 merged into host via the hidden source; got %v", got)
	}
}

// --- PR #295 simplification mutant kills ---

// TestCompareDocs_K8sOnlyOnToSide pins the `hasKubernetesDocNode(to)` disjunct
// in compareDocs: when only `to` contains a Kubernetes resource and
// DetectKubernetes is true, compareK8sDocs must run and populate DocumentKind.
// Kills EXPRESSION_REMOVE `hasKubernetesDocNode(to) -> false` in comparator.go.
func TestCompareDocs_K8sOnlyOnToSide(t *testing.T) {
	from := []byte("plain: value\n")
	to := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app-cfg\ndata:\n  k: v\n")
	diffs, err := Compare(from, to, &Options{DetectKubernetes: true})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	foundK8s := false
	for _, d := range diffs {
		if d.DocumentKind == "ConfigMap" {
			foundK8s = true
		}
	}
	if !foundK8s {
		t.Errorf("expected K8s DocumentKind=ConfigMap when only to-side is K8s, got diffs=%+v", diffs)
	}
}

// TestMatchUnorderedIndices_UnmatchedSentinelIsMinusOne pins the -1 sentinel
// returned by matchUnorderedIndices for unmatched from-side items.
// Kills INTEGER_INCREMENT `1 -> 2` in comparator.go.
func TestMatchUnorderedIndices_UnmatchedSentinelIsMinusOne(t *testing.T) {
	from := []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"}}
	to := []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "b"}}
	fromMatch, toMatched := matchUnorderedIndices(from, to, []int{0}, []int{0}, &Options{})
	if len(fromMatch) != 1 || fromMatch[0] != -1 {
		t.Errorf("expected fromMatch=[-1], got %v", fromMatch)
	}
	if len(toMatched) != 1 || toMatched[0] {
		t.Errorf("expected toMatched=[false], got %v", toMatched)
	}
}

// TestDetectListOrderChanges_MixedIdentifiedAndUnidentified pins idCount()'s
// subtraction `len(itemID) - len(noID)`. When a list mixes identified and
// unidentified items, `+` would inflate idCount above len(byID) and suppress
// order-change detection.
// Kills ARITHMETIC_BASE and INVERT_NEGATIVES in comparator.go:idCount.
func TestDetectListOrderChanges_MixedIdentifiedAndUnidentified(t *testing.T) {
	from := []byte("items:\n  - name: a\n  - name: b\n  - other: 1\n")
	to := []byte("items:\n  - name: b\n  - name: a\n  - other: 1\n")
	diffs, err := Compare(from, to, &Options{})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	foundOrder := false
	for _, d := range diffs {
		if d.Type == DiffOrderChanged {
			foundOrder = true
		}
	}
	if !foundOrder {
		t.Errorf("expected DiffOrderChanged for reordered identified items alongside unidentified item, got %+v", diffs)
	}
}

// TestEqualStrings_CouldBeJSONPreCheck pins both couldBeJSON(fromStr) and
// couldBeJSON(toStr) guards in equalStrings: leading whitespace disqualifies
// couldBeJSON even though json.Unmarshal would accept it.
// Kills EXPRESSION_REMOVE on both couldBeJSON calls in comparator.go.
func TestEqualStrings_CouldBeJSONPreCheck(t *testing.T) {
	opts := &Options{FormatStrings: true}
	if equalStrings(` {"a":1}`, `{"a":1}`, opts) {
		t.Error("expected leading-space fromStr not to match via JSON canonicalization")
	}
	if equalStrings(`{"a":1}`, ` {"a":1}`, opts) {
		t.Error("expected leading-space toStr not to match via JSON canonicalization")
	}
}

// TestEqualNodes_StrVsIntScalarNotEqual pins `toN.Tag == "!!str"` in
// equalNodes' string fast path: a string "42" must not equal an int 42.
// Kills EXPRESSION_REMOVE and CONDITIONALS_NEGATION on toN.Tag in comparator.go.
func TestEqualNodes_StrVsIntScalarNotEqual(t *testing.T) {
	strNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "42"}
	intNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "42"}
	var visited nodeVisitedSet
	if visited.equalNodes(strNode, intNode, &Options{}) {
		t.Error("expected !!str \"42\" and !!int 42 not to be equal")
	}
}

// TestDetailedFormatter_ColorStartPrefixes pins colorStart writes in
// formatHeader, writeDocLabel, and formatEntryBatch.
// Kills STATEMENT_REMOVE mutants in detailed_formatter.go.
func TestDetailedFormatter_ColorStartPrefixes(t *testing.T) {
	f := &DetailedFormatter{}
	opts := &FormatOptions{Color: true, TrueColor: false}
	diffs := []Difference{{
		Path:         DiffPath{"spec"},
		Type:         DiffAdded,
		To:           map[string]any{"k": "v"},
		DocumentName: "ConfigMap/app",
	}}
	out := f.Format(diffs, opts)

	modPrefix := colorStart(opts, f.color(ColorRoleModified, opts))
	docPrefix := colorStart(opts, f.color(ColorRoleDocName, opts))

	if !strings.Contains(out, modPrefix+"Found ") {
		t.Errorf("header missing modified color prefix; got %q", out)
	}
	if !strings.Contains(out, docPrefix+"(ConfigMap/app)") {
		t.Errorf("doc label missing doc-name color prefix; got %q", out)
	}
	if !strings.Contains(out, modPrefix+"+ one map entry added:") {
		t.Errorf("entry batch missing modified color prefix; got %q", out)
	}
}

// TestBuildNeededPaths_PrefixTrueLeafFalse pins that strict path prefixes are
// marked true (must descend) while leaf paths are marked false.
// Kills CONDITIONALS_BOUNDARY, ARITHMETIC_BASE, INVERT_NEGATIVES, INTEGER_DECREMENT
// at diffyml.go:buildNeededPaths.
func TestBuildNeededPaths_PrefixTrueLeafFalse(t *testing.T) {
	needed := buildNeededPaths([]Difference{{Path: DiffPath{"a", "b"}}})
	if !needed["a"] {
		t.Errorf("expected prefix \"a\" to be true, got %v", needed)
	}
	leaf, ok := needed["a.b"]
	if !ok || leaf {
		t.Errorf("expected leaf \"a.b\" to be present with false, got ok=%v val=%v", ok, leaf)
	}
}

// TestPathWalker_ShouldDescendPrunesLeafContainers pins shouldDescend() and
// its early-return guards in both MappingNode and SequenceNode branches.
// Kills RETURN_TRUE on shouldDescend and BRANCH_IF on MappingNode/SequenceNode.
func TestPathWalker_ShouldDescendPrunesLeafContainers(t *testing.T) {
	mapDoc := nodeFromYAML(t, "m:\n  x: 1\n")
	mw := &pathWalker{
		pathOrder: make(map[string]int),
		needed:    map[string]bool{"m": false, "m.x": false},
	}
	mw.walk(mapDoc)
	if _, ok := mw.pathOrder["m"]; !ok {
		t.Fatal("expected leaf mapping \"m\" to be registered")
	}
	if _, ok := mw.pathOrder["m.x"]; ok {
		t.Error("expected child \"m.x\" not to be walked when \"m\" is marked leaf (false)")
	}

	seqDoc := nodeFromYAML(t, "s:\n  - name: x\n")
	sw := &pathWalker{
		pathOrder: make(map[string]int),
		needed:    map[string]bool{"s": false, "s.x": false},
	}
	sw.walk(seqDoc)
	if _, ok := sw.pathOrder["s"]; !ok {
		t.Fatal("expected leaf sequence \"s\" to be registered")
	}
	if _, ok := sw.pathOrder["s.x"]; ok {
		t.Error("expected child \"s.x\" not to be walked when \"s\" is marked leaf (false)")
	}
}

// TestPathWalker_NilAliasTargetSkipsAliasSeenInit pins the `target == nil`
// guard in pathWalker.walk so a broken alias returns before allocating aliasSeen.
// Kills EXPRESSION_REMOVE `target == nil -> false` in diffyml.go.
func TestPathWalker_NilAliasTargetSkipsAliasSeenInit(t *testing.T) {
	w := &pathWalker{pathOrder: make(map[string]int)}
	w.walk(&yaml.Node{Kind: yaml.AliasNode})
	if w.aliasSeen != nil {
		t.Errorf("expected nil aliasSeen for broken alias target, got %v", w.aliasSeen)
	}
}

// TestCompareDiffSortKeys_MutantKills pins root-presence, exact-presence,
// exact-order, and parent-presence comparisons in compareDiffSortKeys.
// Kills all 6 surviving mutants in diffyml.go:compareDiffSortKeys.
func TestCompareDiffSortKeys_MutantKills(t *testing.T) {
	// b.hasRoot == false must fall back to lexical root comparison ("a" < "z"),
	// not rootOrder (10 > 0).
	if got := compareDiffSortKeys(
		diffSortKey{root: "a", hasRoot: true, rootOrder: 10},
		diffSortKey{root: "z", hasRoot: false, rootOrder: 0},
	); got >= 0 {
		t.Errorf("expected < 0 when b.hasRoot is false, got %d", got)
	}

	// Exact -1 return value when a.hasExact && !b.hasExact.
	if got := compareDiffSortKeys(
		diffSortKey{root: "r", hasExact: true},
		diffSortKey{root: "r", hasExact: false},
	); got != -1 {
		t.Errorf("expected -1 when only a.hasExact is true, got %d", got)
	}

	// Both have exactOrder: higher exactOrder sorts after lower even when pathStr is lexically smaller.
	if got := compareDiffSortKeys(
		diffSortKey{root: "r", pathStr: "r.a", hasExact: true, exactOrder: 2},
		diffSortKey{root: "r", pathStr: "r.b", hasExact: true, exactOrder: 1},
	); got <= 0 {
		t.Errorf("expected > 0 when a.exactOrder > b.exactOrder, got %d", got)
	}

	// Only b.hasParent is true: must fall back to pathStr ("r.z" > "r.a"), not parentOrder (0 < 5).
	if got := compareDiffSortKeys(
		diffSortKey{root: "r", pathStr: "r.z", depth: 2, hasParent: false, parentOrder: 0},
		diffSortKey{root: "r", pathStr: "r.a", depth: 2, hasParent: true, parentOrder: 5},
	); got <= 0 {
		t.Errorf("expected > 0 when only b.hasParent is true, got %d", got)
	}

	// Only a.hasParent is true: must fall back to pathStr ("r.a" < "r.z"), not parentOrder (5 > 0).
	if got := compareDiffSortKeys(
		diffSortKey{root: "r", pathStr: "r.a", depth: 2, hasParent: true, parentOrder: 5},
		diffSortKey{root: "r", pathStr: "r.z", depth: 2, hasParent: false, parentOrder: 0},
	); got >= 0 {
		t.Errorf("expected < 0 when only a.hasParent is true, got %d", got)
	}
}

// TestGitLabFormatter_ExactLayoutAndNoHTMLEscape pins enc.SetEscapeHTML(false),
// the 2-space indent, and the trailing newline per entry in GitLabFormatter.
// Kills all 3 STATEMENT_REMOVE mutants in formatter.go.
func TestGitLabFormatter_ExactLayoutAndNoHTMLEscape(t *testing.T) {
	f := &GitLabFormatter{}
	diffs := []Difference{{
		Path: DiffPath{"a&b"},
		Type: DiffModified,
		From: "<old>",
		To:   "<new>",
	}}
	out := f.Format(diffs, &FormatOptions{})
	if !strings.Contains(out, "a&b") || !strings.Contains(out, "<old>") || strings.Contains(out, `\u003c`) || strings.Contains(out, `\u0026`) {
		t.Errorf("expected unescaped HTML characters in GitLab JSON, got %q", out)
	}
	if !strings.HasPrefix(out, "[\n  {") || !strings.HasSuffix(out, "}\n]\n") {
		t.Errorf("expected indented multi-line JSON array layout, got %q", out)
	}
}

// TestCollectUnchangedDocs_KubernetesDetectionGate pins all three terms of the
// K8s dispatch guard in collectUnchangedDocs.
// Kills all 4 mutants at inverse.go:33.
func TestCollectUnchangedDocs_KubernetesDetectionGate(t *testing.T) {
	k8sA := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-a\ndata:\n  k: v\n"
	k8sB := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-b\ndata:\n  k: v\n"
	plain := "data:\n  k: v\n"

	// DetectKubernetes=false: positional pairing must not set DocumentName.
	diffs, err := Compare([]byte(k8sA+"---\n"+k8sB), []byte(k8sB+"---\n"+k8sA), &Options{
		Unchanged:        true,
		DetectKubernetes: false,
	})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	for _, d := range diffs {
		if d.DocumentName != "" {
			t.Errorf("expected empty DocumentName when DetectKubernetes=false, got %q", d.DocumentName)
		}
	}

	// Only from has a K8s doc: K8s mode matches 0 docs (positional mode would report data.k unchanged).
	diffs, err = Compare([]byte(k8sA), []byte(plain), &Options{
		Unchanged:        true,
		DetectKubernetes: true,
	})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	if len(diffs) != 0 {
		t.Errorf("expected 0 unchanged diffs when only from is K8s, got %+v", diffs)
	}

	// Only to has a K8s doc: K8s mode matches 0 docs (positional mode would report data.k unchanged).
	diffs, err = Compare([]byte(plain), []byte(k8sA), &Options{
		Unchanged:        true,
		DetectKubernetes: true,
	})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	if len(diffs) != 0 {
		t.Errorf("expected 0 unchanged diffs when only to is K8s, got %+v", diffs)
	}
}

// TestCollectUnchanged_UnorderedExactAndMultiplePartials pins continue/fi++/tj++
// in collectUnchangedUnorderedItems when exact matches precede multiple partial
// matches.
// Kills INVERT_LOOP_CTRL, STATEMENT_REMOVE (fi++, tj++), INCREMENT_DECREMENT in inverse.go.
func TestCollectUnchanged_UnorderedExactAndMultiplePartials(t *testing.T) {
	from := []byte("items:\n  - k: same\n  - a: 1\n    b: 2\n  - c: 3\n    d: 4\n")
	to := []byte("items:\n  - a: 1\n    b: 9\n  - k: same\n  - c: 3\n    d: 9\n")
	diffs, err := Compare(from, to, &Options{
		Unchanged:          true,
		IgnoreOrderChanges: true,
	})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	gotPaths := make(map[string]bool, len(diffs))
	for _, d := range diffs {
		gotPaths[d.Path.String()] = true
	}
	for _, want := range []string{"items.0", "items.1.a", "items.2.c"} {
		if !gotPaths[want] {
			t.Errorf("expected unchanged path %q, got %v", want, gotPaths)
		}
	}
}

// k8sAliasedDoc builds a parsed K8s ConfigMap containing container aliases so
// alias-budget exhaustion can be triggered deterministically at low limits.
func k8sAliasedDoc(t *testing.T, name, anchorVal, extra string) *yaml.Node {
	t.Helper()
	src := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\n" +
		"anchor: &a\n  x: " + anchorVal + "\n  y: 2\n" +
		"ref1: *a\nref2: *a\n" + extra
	return nodeFromYAML(t, src)
}

// TestCollectUnchangedK8sDocs_BudgetShortCircuits pins the budget-exceeded
// early returns after walkMatchedK8sDocs and detectRenames in collectUnchangedK8sDocs.
// Kills BRANCH_IF mutants in inverse.go:collectUnchangedK8sDocs.
func TestCollectUnchangedK8sDocs_BudgetShortCircuits(t *testing.T) {
	normal := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: ok\ndata:\n  k: v\n")
	aliasedA := k8sAliasedDoc(t, "heavy", "1", "data:\n  k: v\n")
	aliasedB := k8sAliasedDoc(t, "heavy-renamed", "1", "data:\n  k: v\n")

	// 1. Budget exceeded during walkMatchedK8sDocs after normal doc already produced a diff.
	comp := newDocComparator(&Options{DetectKubernetes: true, Unchanged: true}, &aliasBudget{limit: 0})
	if got := comp.collectUnchangedK8sDocs([]*yaml.Node{normal, aliasedA}, []*yaml.Node{normal, aliasedA}); got != nil || !comp.cycles.budget.exceeded {
		t.Errorf("expected nil diffs and exceeded budget after matched walk, got diffs=%+v exceeded=%v", got, comp.cycles.budget.exceeded)
	}

	// 2. Budget exceeded during detectRenames after normal doc already produced a diff.
	comp2 := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: true, Unchanged: true}, &aliasBudget{limit: 0})
	if got := comp2.collectUnchangedK8sDocs([]*yaml.Node{normal, aliasedA}, []*yaml.Node{normal, aliasedB}); got != nil || !comp2.cycles.budget.exceeded {
		t.Errorf("expected nil diffs and exceeded budget after detectRenames, got diffs=%+v exceeded=%v", got, comp2.cycles.budget.exceeded)
	}
}

// TestCompareK8sDocs_BudgetShortCircuits pins the budget-exceeded early
// returns in compareK8sDocs.
// Kills surviving BRANCH_IF mutants in kubernetes.go:compareK8sDocs.
func TestCompareK8sDocs_BudgetShortCircuits(t *testing.T) {
	cm1From := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\ndata:\n  k: v1\n")
	cm1To := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\ndata:\n  k: v2\n")
	aliasedFrom := k8sAliasedDoc(t, "heavy-a", "1", "data:\n  k: v1\n")
	aliasedToSame := k8sAliasedDoc(t, "heavy-a", "99", "data:\n  k: v2\n")
	aliasedToRenamed := k8sAliasedDoc(t, "heavy-b", "99", "data:\n  k: v2\n")

	// 1. Post-matched guard: cm1 emits a diff, aliasedFrom/aliasedToSame exceed budget in walkMatchedK8sDocs.
	c1 := newDocComparator(&Options{DetectKubernetes: true}, &aliasBudget{limit: 0})
	if got := c1.compareK8sDocs([]*yaml.Node{cm1From, aliasedFrom}, []*yaml.Node{cm1To, aliasedToSame}); got != nil || !c1.cycles.budget.exceeded {
		t.Errorf("expected nil after matched walk budget exceed, got diffs=%+v exceeded=%v", got, c1.cycles.budget.exceeded)
	}

	// 2. Post-detectRenames guard: cm1 emits a diff, unmatched aliased docs exceed budget in detectRenames.
	c2 := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: true}, &aliasBudget{limit: 0})
	if got := c2.compareK8sDocs([]*yaml.Node{cm1From, aliasedFrom}, []*yaml.Node{cm1To, aliasedToRenamed}); got != nil || !c2.cycles.budget.exceeded {
		t.Errorf("expected nil after detectRenames budget exceed, got diffs=%+v exceeded=%v", got, c2.cycles.budget.exceeded)
	}

	// 3. Post-renameMatched guard: budget allows detectRenames serialization (4 alias expansions across
	// both docs) so rename succeeds, then exceeds during walkMatchedK8sDocs(renameMatched, ...).
	c3 := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: true}, &aliasBudget{limit: 4})
	if got := c3.compareK8sDocs([]*yaml.Node{cm1From, aliasedFrom}, []*yaml.Node{cm1To, aliasedToRenamed}); got != nil || !c3.cycles.budget.exceeded {
		t.Errorf("expected nil after renameMatched walk budget exceed, got diffs=%+v exceeded=%v", got, c3.cycles.budget.exceeded)
	}

	// 4. remainingFrom loop guard: removed aliased doc exceeds budget during nodeToInterfaceWithBudget.
	c4 := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: false}, &aliasBudget{limit: 0})
	if got := c4.compareK8sDocs([]*yaml.Node{aliasedFrom}, nil); got != nil || !c4.cycles.budget.exceeded {
		t.Errorf("expected nil after remainingFrom budget exceed, got diffs=%+v exceeded=%v", got, c4.cycles.budget.exceeded)
	}
}

// TestForEachMapEntry_NonMapReturnsZeroFalse pins the (0, false) return of
// forEachMapEntry for non-map inputs.
// Kills INTEGER_DECREMENT and INTEGER_INCREMENT in ordered_map.go.
func TestForEachMapEntry_NonMapReturnsZeroFalse(t *testing.T) {
	count, ok := forEachMapEntry(42, func(string, any) {
		t.Error("callback should not be invoked for non-map input")
	})
	if count != 0 || ok {
		t.Errorf("expected (0, false), got (%d, %v)", count, ok)
	}
}

// TestRenameSerializationAndBudgetMutants pins resolveNode, budget-exceeded
// early returns, and alias expansion in serializeDocument, buildRenamePairs,
// and detectRenames.
// Kills all surviving mutants in rename.go.
func TestRenameSerializationAndBudgetMutants(t *testing.T) {
	// serializeDocument: broken alias resolves to nil via resolveNode.
	if got := serializeDocument(&yaml.Node{Kind: yaml.AliasNode}, &aliasBudget{limit: 10}); got != nil {
		t.Errorf("expected nil for broken alias node, got %q", string(got))
	}

	// serializeDocument: budget exceeded returns nil (not "null\n").
	aliased := k8sAliasedDoc(t, "a", "1", "data:\n  k: val\n")
	b := &aliasBudget{limit: 0}
	if got := serializeDocument(aliased, b); got != nil || !b.exceeded {
		t.Errorf("expected nil and exceeded budget, got %q exceeded=%v", string(got), b.exceeded)
	}

	// serializeDocument: aliases are expanded via valueToYAMLNode (no "*a" marker).
	expanded := serializeDocument(aliased, &aliasBudget{limit: 100})
	if bytes.Contains(expanded, []byte("*a")) || !bytes.Contains(expanded, []byte("val")) {
		t.Errorf("expected expanded YAML without alias markers, got %q", string(expanded))
	}

	// buildRenamePairs: budget exceeded on k8sFrom returns nil even if a later doc matches.
	plainA := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: plain-a\ndata:\n  k: same\n")
	plainB := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: plain-b\ndata:\n  k: same\n")
	bFrom := &aliasBudget{limit: 0}
	if pairs := buildRenamePairs([]*yaml.Node{aliased, plainA}, []*yaml.Node{plainB}, []int{0, 1}, []int{0}, bFrom); pairs != nil || !bFrom.exceeded {
		t.Errorf("expected nil pairs when k8sFrom exceeds budget, got pairs=%+v exceeded=%v", pairs, bFrom.exceeded)
	}

	// buildRenamePairs: budget exceeded on k8sTo returns nil even if a later doc matches.
	bTo := &aliasBudget{limit: 0}
	if pairs := buildRenamePairs([]*yaml.Node{plainA}, []*yaml.Node{aliased, plainB}, []int{0}, []int{0, 1}, bTo); pairs != nil || !bTo.exceeded {
		t.Errorf("expected nil pairs when k8sTo exceeds budget, got pairs=%+v exceeded=%v", pairs, bTo.exceeded)
	}

	// detectRenames: budget exceeded returns (nil, nil, nil).
	bDetect := &aliasBudget{limit: 0}
	matched, remFrom, remTo := detectRenames([]*yaml.Node{aliased}, []*yaml.Node{plainB}, []int{0}, []int{0}, &Options{DetectRenames: true}, bDetect)
	if !bDetect.exceeded || matched != nil || remFrom != nil || remTo != nil {
		t.Errorf("expected all-nil return on budget exceed, got matched=%v remFrom=%v remTo=%v exceeded=%v", matched, remFrom, remTo, bDetect.exceeded)
	}
}

// TestSerializeValue_SliceContainingOrderedMapPreservesOrder pins the []any
// branch of valueToYAMLNode so nested *OrderedMap values serialize as YAML
// mappings rather than Go structs via yaml.Node.Encode.
// Kills BRANCH_IF in serialize.go:valueToYAMLNode.
func TestSerializeValue_SliceContainingOrderedMapPreservesOrder(t *testing.T) {
	om := NewOrderedMap()
	om.Keys = []string{"z", "a"}
	om.Values["z"] = 1
	om.Values["a"] = 2

	got := SerializeValue([]any{om})
	want := "- z: 1\n  a: 2"
	if got != want {
		t.Errorf("SerializeValue([]any{*OrderedMap}) = %q, want %q", got, want)
	}
}

// TestScalarMatchKey pins every return branch of scalarMatchKey directly
// because returning ok=false falls back to equalNodes (behaviorally equivalent
// at the Compare level).
func TestScalarMatchKey(t *testing.T) {
	strNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: " hello "}
	intNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "42"}
	nullNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	jsonNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: `{"a":1}`}
	paddedJSONNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ` {"a":1} `}
	aliasToInt := &yaml.Node{Kind: yaml.AliasNode, Alias: intNode}
	mapNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}

	tests := []struct {
		name    string
		node    *yaml.Node
		opts    *Options
		wantKey any
		wantOK  bool
	}{
		{"nil_node", nil, nil, nil, true},
		{"null_scalar", nullNode, nil, nil, true},
		{"alias_to_scalar", aliasToInt, nil, 42, true},
		{"mapping_container", mapNode, nil, nil, false},
		{"plain_string", strNode, nil, " hello ", true},
		{"int_scalar", intNode, nil, 42, true},
		{"ignore_whitespace", strNode, &Options{IgnoreWhitespaceChanges: true}, "hello", true},
		{"format_strings_plain", strNode, &Options{FormatStrings: true}, " hello ", true},
		{"format_strings_json", jsonNode, &Options{FormatStrings: true}, nil, false},
		{"format_strings_padded_json", paddedJSONNode, &Options{FormatStrings: true}, nil, false},
		{"no_format_strings_json", jsonNode, &Options{FormatStrings: false}, `{"a":1}`, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotKey, gotOK := scalarMatchKey(tc.node, tc.opts)
			if gotOK != tc.wantOK || gotKey != tc.wantKey {
				t.Errorf("scalarMatchKey() = (%#v, %v), want (%#v, %v)", gotKey, gotOK, tc.wantKey, tc.wantOK)
			}
		})
	}
}
