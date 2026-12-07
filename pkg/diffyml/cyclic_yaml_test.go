package diffyml

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

const cyclicTestTimeout = 2 * time.Second

// compareWithTimeout runs Compare in a worker goroutine and returns its result
// over a buffered channel so all testing.T assertions stay on the test goroutine.
func compareWithTimeout(t *testing.T, from, to []byte, opts *Options) ([]Difference, error) {
	t.Helper()
	type result struct {
		diffs []Difference
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		d, err := Compare(from, to, opts)
		ch <- result{d, err}
	}()
	select {
	case r := <-ch:
		return r.diffs, r.err
	case <-time.After(cyclicTestTimeout):
		t.Fatalf("Compare() timed out after %v (possible infinite loop or exponential blowup)", cyclicTestTimeout)
		return nil, nil
	}
}

func deepEqualNodesWithTimeout(t *testing.T, fromN, toN *yaml.Node, opts *Options) bool {
	t.Helper()
	ch := make(chan bool, 1)
	go func() {
		ch <- deepEqualNodes(fromN, toN, opts)
	}()
	select {
	case got := <-ch:
		return got
	case <-time.After(cyclicTestTimeout):
		t.Fatalf("deepEqualNodes() timed out after %v (possible infinite loop or exponential blowup)", cyclicTestTimeout)
		return false
	}
}

func parseWithOrderWithTimeout(t *testing.T, content []byte) ([]any, error) {
	t.Helper()
	type result struct {
		docs []any
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		docs, err := ParseWithOrder(content)
		ch <- result{docs, err}
	}()
	select {
	case r := <-ch:
		return r.docs, r.err
	case <-time.After(cyclicTestTimeout):
		t.Fatalf("ParseWithOrder() timed out after %v", cyclicTestTimeout)
		return nil, nil
	}
}

// generateCyclicMappingClique builds a YAML document with n anchors where each
// anchor aliases itself and every earlier anchor, producing exponential simple
// paths without memoization / expansion bounds.
func generateCyclicMappingClique(n int, v0 int) []byte {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "a%d: &a%d\n", i, i)
		v := i
		if i == 0 {
			v = v0
		}
		fmt.Fprintf(&b, "  v: %d\n", v)
		for j := 0; j <= i; j++ {
			fmt.Fprintf(&b, "  r%d: *a%d\n", j, j)
		}
	}
	return []byte(b.String())
}

// generateCyclicSequenceClique builds a YAML document with n sequence anchors
// where each sequence aliases itself and every earlier sequence.
func generateCyclicSequenceClique(n int) []byte {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "s%d: &s%d\n", i, i)
		fmt.Fprintf(&b, "  - %d\n", i)
		for j := 0; j <= i; j++ {
			fmt.Fprintf(&b, "  - *s%d\n", j)
		}
	}
	return []byte(b.String())
}

// generateBillionLaughsYAML builds a non-cyclic binary DAG of depth levels
// whose naive alias expansion produces 2^levels leaves (~500 bytes at depth 20).
func generateBillionLaughsYAML(levels int, leaf int) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "a0: &a0\n  x: %d\n", leaf)
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&b, "a%d: &a%d\n  l: *a%d\n  r: *a%d\n", i, i, i-1, i-1)
	}
	return []byte(b.String())
}

// generateFanoutBombYAML builds a compact (~420-byte) high-fanout alias bomb
// (10x fanout per level) that would blow up memory if repeated nodeToInterface
// calls each received a fresh expansion budget.
func generateFanoutBombYAML(levels int) []byte {
	var b strings.Builder
	b.WriteString("a0: &a0 [1,1,1,1,1,1,1,1,1,1]\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [", i, i)
		for j := range 10 {
			if j > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "*a%d", i-1)
		}
		b.WriteString("]\n")
	}
	return []byte(b.String())
}

// buildContainerAliasedMapping constructs a MappingNode with count keys
// ("k0".."k{count-1}") where each value is an AliasNode pointing to a shared
// MappingNode target (if aliased) or a plain MappingNode (if !aliased).
func buildContainerAliasedMapping(count int, val string, aliased bool) *yaml.Node {
	makeLeafMap := func() *yaml.Node {
		return &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "v"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: val},
			},
		}
	}
	target := makeLeafMap()
	content := make([]*yaml.Node, 0, count*2)
	for i := range count {
		k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("k%d", i)}
		var v *yaml.Node
		if aliased {
			v = &yaml.Node{Kind: yaml.AliasNode, Alias: target}
		} else {
			v = makeLeafMap()
		}
		content = append(content, k, v)
	}
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: content}
}

// TestCompare_CyclicYAML_Issue287 reproduces https://github.com/szhekpisov/diffyml/issues/287:
// comparing identical YAML documents containing a self-referential anchor/alias
// must terminate cleanly and report no differences.
func TestCompare_CyclicYAML_Issue287(t *testing.T) {
	doc := []byte("a: &a\n  b: b\n  c: c\n  d: *a\n")

	diffs, err := compareWithTimeout(t, doc, doc, nil)
	if err != nil {
		t.Fatalf("Compare() returned error: %v", err)
	}
	if len(diffs) != 0 {
		t.Fatalf("expected 0 diffs for identical cyclic YAML, got %d: %+v", len(diffs), diffs)
	}
}

func TestCompare_CyclicMapping_ModifiedValue(t *testing.T) {
	from := []byte("a: &a\n  b: b\n  c: c\n  d: *a\n")
	to := []byte("a: &a\n  b: b\n  c: x\n  d: *a\n")

	diffs, err := compareWithTimeout(t, from, to, nil)
	if err != nil {
		t.Fatalf("Compare() returned error: %v", err)
	}
	if len(diffs) != 1 {
		t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
	}
	if diffs[0].Type != DiffModified || diffs[0].Path.String() != "a.c" || diffs[0].From != "c" || diffs[0].To != "x" {
		t.Errorf("unexpected diff: %+v", diffs[0])
	}

	// Direct exercise of the package-internal compareMappingNodes method with a
	// non-empty diff result.
	fromMap := resolveNode(nodeFromYAML(t, string(from))).Content[1]
	toMap := resolveNode(nodeFromYAML(t, string(to))).Content[1]
	directDiffs := newDocComparator(&Options{}, nil).compareMappingNodes(DiffPath{"a"}, fromMap, toMap, false)
	if len(directDiffs) != 1 || directDiffs[0].Path.String() != "a.c" {
		t.Fatalf("expected 1 diff from compareMappingNodes at a.c, got %+v", directDiffs)
	}
}

// TestCompare_CyclicEqualCache_OrderIndependent verifies that a container pair
// whose comparison returned 0 diffs only because a cycle was cut at a higher
// active ancestor is NOT cached in `equal` — preventing order-dependent missing
// diffs when that ancestor later differs.
func TestCompare_CyclicEqualCache_OrderIndependent(t *testing.T) {
	// Case 1: ChrootListToDocuments with items: [*A, *X] vs [*X, *A] where A
	// has child &X { back: *A } BEFORE its differing key `diff`.
	buildDoc := func(order string, diffVal int) []byte {
		return []byte(fmt.Sprintf(`defs:
  a: &A
    child: &X
      back: *A
    diff: %d
items: %s
`, diffVal, order))
	}

	opts := &Options{Chroot: "items", ChrootListToDocuments: true}
	for _, order := range []string{"[*A, *X]", "[*X, *A]"} {
		t.Run("chroot-order/"+order, func(t *testing.T) {
			diffs, err := compareWithTimeout(t, buildDoc(order, 1), buildDoc(order, 2), opts)
			if err != nil {
				t.Fatalf("Compare() returned error: %v", err)
			}
			docDiffs := make(map[int]int)
			for _, d := range diffs {
				docDiffs[d.DocumentIndex]++
			}
			if docDiffs[0] == 0 || docDiffs[1] == 0 {
				t.Fatalf("order %s: expected diffs in BOTH documents 0 and 1, got %+v", order, diffs)
			}
		})
	}

	// Case 2: 3-level nested cycle (A -> B -> C) where C cuts back to BOTH A
	// (depth 1) and B (depth 2) in either order, and A differs after B.
	// B (depth 2) must inherit C's shallowest cut (depth 1 < 2) and NOT be
	// cached in `equal`, so sibling `extra: *B` still reports the diff.
	for _, tc := range []struct {
		name  string
		cBody string
	}{
		{"cut-A-then-B", "r1: *A\n        r2: *B"},
		{"cut-B-then-A", "r1: *B\n        r2: *A"},
	} {
		t.Run("lowlink-3level/"+tc.name, func(t *testing.T) {
			makeYAML := func(v int) []byte {
				return []byte(fmt.Sprintf(`root:
  a: &A
    b: &B
      c: &C
        %s
      d: &D
        r: *B
    diff: %d
  extra: *B
`, tc.cBody, v))
			}
			diffs, err := compareWithTimeout(t, makeYAML(1), makeYAML(2), nil)
			if err != nil {
				t.Fatalf("Compare() returned error: %v", err)
			}
			var sawA, sawExtra bool
			for _, d := range diffs {
				p := d.Path.String()
				if strings.HasPrefix(p, "root.a.") {
					sawA = true
				}
				if strings.HasPrefix(p, "root.extra.") {
					sawExtra = true
				}
			}
			if !sawA || !sawExtra {
				t.Fatalf("expected diffs under both root.a and root.extra, got %+v", diffs)
			}
		})
	}
}

func TestCompare_CyclicSequence(t *testing.T) {
	same := []byte("a: &a\n  - 1\n  - *a\n")
	mod := []byte("a: &a\n  - 2\n  - *a\n")

	for _, tc := range []struct {
		name string
		opts *Options
	}{
		{"positional", nil},
		{"ignore-order", &Options{IgnoreOrderChanges: true}},
	} {
		t.Run(tc.name+"/identical", func(t *testing.T) {
			diffs, err := compareWithTimeout(t, same, same, tc.opts)
			if err != nil {
				t.Fatalf("Compare() returned error: %v", err)
			}
			if len(diffs) != 0 {
				t.Fatalf("expected 0 diffs, got %d: %+v", len(diffs), diffs)
			}
		})

		t.Run(tc.name+"/modified", func(t *testing.T) {
			diffs, err := compareWithTimeout(t, same, mod, tc.opts)
			if err != nil {
				t.Fatalf("Compare() returned error: %v", err)
			}
			if len(diffs) != 1 {
				t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
			}
			if diffs[0].Type != DiffModified || diffs[0].Path.String() != "a.0" || diffs[0].From != 1 || diffs[0].To != 2 {
				t.Errorf("unexpected diff: %+v", diffs[0])
			}
		})
	}

	// Direct exercise of the package-internal unordered comparison method.
	t.Run("unordered-wrapper", func(t *testing.T) {
		fromSeq := resolveNode(nodeFromYAML(t, "a:\n  - 1\n  - 2\n")).Content[1]
		toSeq := resolveNode(nodeFromYAML(t, "a:\n  - 2\n  - 3\n")).Content[1]
		modDiffs := newDocComparator(&Options{}, nil).compareSequenceNodesUnordered(DiffPath{"a"}, fromSeq, toSeq)
		if len(modDiffs) != 1 || modDiffs[0].Type != DiffModified || modDiffs[0].Path.String() != "a.0" || modDiffs[0].From != 1 || modDiffs[0].To != 3 {
			t.Fatalf("expected 1 DiffModified at a.0 from compareSequenceNodesUnordered, got %+v", modDiffs)
		}
	})

	// Heterogeneous single-key map list containing a cyclic mapping with a diff
	// (exercises the heterogeneous unordered branch with non-empty output).
	t.Run("heterogeneous-modified", func(t *testing.T) {
		from := []byte("rules:\n  - a: &a\n      x: 1\n      self: *a\n  - b: 1\n")
		to := []byte("rules:\n  - b: 1\n  - a: &a\n      x: 2\n      self: *a\n")
		diffs, err := compareWithTimeout(t, from, to, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffModified || diffs[0].Path.String() != "rules.0.a.x" || diffs[0].From != 1 || diffs[0].To != 2 {
			t.Fatalf("expected 1 DiffModified at rules.0.a.x, got %+v", diffs)
		}
	})
}

func TestCompare_CyclicSequence_UnorderedAndUnidentifiedMatching(t *testing.T) {
	// Period-1 and period-2 identical infinite cyclic items must match under
	// IgnoreOrderChanges (agreeing with --unchanged) instead of producing false
	// diffs from nodeToInterface's depth-dependent nil truncation.
	t.Run("ignore-order-period1-vs-period2-equal", func(t *testing.T) {
		from := []byte("items:\n  - a: &a\n      b: 1\n      d: *a\n  - extra: 1\n")
		to := []byte("items:\n  - extra: 1\n  - a: &a\n      b: 1\n      d:\n        b: 1\n        d: *a\n")

		diffs, err := compareWithTimeout(t, from, to, &Options{IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs for equivalent cyclic items with IgnoreOrderChanges, got %+v", diffs)
		}

		unchanged, err := compareWithTimeout(t, from, to, &Options{IgnoreOrderChanges: true, Unchanged: true})
		if err != nil {
			t.Fatalf("Compare(--unchanged) returned error: %v", err)
		}
		if len(unchanged) != 2 {
			t.Fatalf("expected 2 unchanged items, got %+v", unchanged)
		}
	})

	// A cyclic list item must NOT falsely match a finite nil-terminated item
	// on either side (pins both halves of indexedNodesHaveAlias(from) || indexedNodesHaveAlias(to)).
	t.Run("ignore-order-cyclic-vs-finite-nil-not-equal", func(t *testing.T) {
		cyclicSide := []byte("items:\n  - a: &a\n      b: 1\n      d: *a\n  - extra: 1\n")
		finiteSide := []byte("items:\n  - a:\n      b: 1\n      d:\n        b: 1\n        d: null\n")

		diffs, err := compareWithTimeout(t, cyclicSide, finiteSide, &Options{IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare(from cyclic) returned error: %v", err)
		}
		if len(diffs) < 2 {
			t.Fatalf("expected diffs for cyclic-vs-finite mismatch and removed extra, got %+v", diffs)
		}

		revDiffs, err := compareWithTimeout(t, finiteSide, cyclicSide, &Options{IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare(to cyclic) returned error: %v", err)
		}
		if len(revDiffs) < 2 {
			t.Fatalf("expected diffs for finite-vs-cyclic mismatch and added extra, got %+v", revDiffs)
		}

		// Both sides consist solely of top-level AliasNode items (pins
		// `n.Kind == yaml.AliasNode` against `!=` in nodeHasAlias).
		aliasOnlyCyclic := []byte("def: &a\n  b: 1\n  d: *a\nitems:\n  - *a\n")
		aliasOnlyFinite := []byte("def: &f\n  b: 1\n  d:\n    b: 1\n    d: null\nitems:\n  - *f\n")
		aliasDiffs, err := compareWithTimeout(t, aliasOnlyCyclic, aliasOnlyFinite, &Options{IgnoreOrderChanges: true, Chroot: "items"})
		if err != nil {
			t.Fatalf("Compare(alias-only items) returned error: %v", err)
		}
		if len(aliasDiffs) == 0 {
			t.Fatalf("expected diffs for alias-only cyclic vs finite list items, got 0")
		}
	})

	// Same check routed through compareUnidentifiedItems (default options,
	// mixed identifier-matched list with unidentified cyclic item).
	t.Run("unidentified-cyclic-vs-finite-nil-not-equal", func(t *testing.T) {
		from := []byte("items:\n  - name: keep\n  - a: &a\n      b: 1\n      d: *a\n  - extra: 1\n")
		to := []byte("items:\n  - name: keep\n  - a:\n      b: 1\n      d:\n        b: 1\n        d: null\n")

		diffs, err := compareWithTimeout(t, from, to, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		var sawMod, sawRem bool
		for _, d := range diffs {
			if d.Type == DiffModified {
				sawMod = true
			}
			if d.Type == DiffRemoved {
				sawRem = true
			}
		}
		if !sawMod || !sawRem {
			t.Fatalf("expected both DiffModified (cyclic vs nil) and DiffRemoved (extra), got %+v", diffs)
		}
	})

	// Pins eqVisited.reset() in unordered matching loops (comparator.go and
	// inverse.go): single-key outer maps guarantee deterministic key order so
	// from[0] vs to[0] always visits (&m, &n) before failing on y (1 vs 2);
	// reset() must clear it so from[1] (which aliases *m) cannot falsely match to[0].
	t.Run("unordered-visited-reset-between-pairs", func(t *testing.T) {
		from := []byte("items:\n  - a: &m\n      x: 1\n      y: 1\n  - a: *m\n")
		to := []byte("items:\n  - a: &n\n      x: 1\n      y: 2\n")

		diffs, err := compareWithTimeout(t, from, to, &Options{IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		var sawYDiff bool
		for _, d := range diffs {
			if d.Type == DiffModified && strings.HasSuffix(d.Path.String(), ".a.y") {
				sawYDiff = true
			}
		}
		if !sawYDiff {
			t.Fatalf("expected a.y modification (eqVisited must reset between pairs), got %+v", diffs)
		}

		// Same shape in unidentified fallback (default options).
		fromMixed := []byte("items:\n  - name: keep\n  - a: &m\n      x: 1\n      y: 1\n  - a: *m\n")
		toMixed := []byte("items:\n  - name: keep\n  - a: &n\n      x: 1\n      y: 2\n")
		mixedDiffs, err := compareWithTimeout(t, fromMixed, toMixed, nil)
		if err != nil {
			t.Fatalf("Compare(mixed) returned error: %v", err)
		}
		sawYDiff = false
		for _, d := range mixedDiffs {
			if d.Type == DiffModified && strings.HasSuffix(d.Path.String(), ".a.y") {
				sawYDiff = true
			}
		}
		if !sawYDiff {
			t.Fatalf("expected a.y modification in unidentified fallback, got %+v", mixedDiffs)
		}

		// Same shape in inverse mode (--unchanged --ignore-order-changes):
		// items.1 must NOT collapse as wholly unchanged because y differs (1 vs 2).
		invDiffs, err := compareWithTimeout(t, from, to, &Options{IgnoreOrderChanges: true, Unchanged: true})
		if err != nil {
			t.Fatalf("Compare(--unchanged) returned error: %v", err)
		}
		for _, d := range invDiffs {
			if d.Path.String() == "items.1" {
				t.Fatalf("items.1 must not falsely match as wholly unchanged, got %+v", invDiffs)
			}
		}
	})
}

func TestCompare_CyclicSequence_ByIdentifier(t *testing.T) {
	from := []byte("items: &items\n  - name: first\n    v: 1\n    back: *items\n")
	to := []byte("items: &items\n  - name: first\n    v: 2\n    back: *items\n")

	diffs, err := compareWithTimeout(t, from, to, nil)
	if err != nil {
		t.Fatalf("Compare() returned error: %v", err)
	}
	if len(diffs) != 1 {
		t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
	}
	if diffs[0].Type != DiffModified || diffs[0].Path.String() != "items.first.v" || diffs[0].From != 1 || diffs[0].To != 2 {
		t.Errorf("unexpected diff: %+v", diffs[0])
	}
}

func TestCompare_CyclicYAML_Asymmetric(t *testing.T) {
	cyclic := []byte("a: &a\n  b: 1\n  d: *a\n")

	t.Run("finite-unrolled-missing-d", func(t *testing.T) {
		finite := []byte("a:\n  b: 1\n  d:\n    b: 1\n")
		diffs, err := compareWithTimeout(t, cyclic, finite, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 {
			t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
		}
		if diffs[0].Type != DiffRemoved || diffs[0].Path.String() != "a.d" {
			t.Errorf("expected DiffRemoved at a.d, got %+v", diffs[0])
		}
	})

	t.Run("finite-unrolled-modified-and-missing-d", func(t *testing.T) {
		finite := []byte("a:\n  b: 1\n  d:\n    b: 2\n")
		diffs, err := compareWithTimeout(t, cyclic, finite, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 2 {
			t.Fatalf("expected 2 diffs, got %d: %+v", len(diffs), diffs)
		}
		var sawMod, sawRem bool
		for _, d := range diffs {
			if d.Type == DiffModified && d.Path.String() == "a.d.b" && d.From == 1 && d.To == 2 {
				sawMod = true
			}
			if d.Type == DiffRemoved && d.Path.String() == "a.d" {
				sawRem = true
			}
		}
		if !sawMod || !sawRem {
			t.Errorf("expected DiffModified at a.d.b and DiffRemoved at a.d, got %+v", diffs)
		}
	})
}

func TestCompare_CyclicYAML_DifferentPeriods(t *testing.T) {
	period1 := []byte("a: &a\n  b: 1\n  d: *a\n")
	period2Equal := []byte("a: &a\n  b: 1\n  d:\n    b: 1\n    d: *a\n")
	period2Diff := []byte("a: &a\n  b: 1\n  d:\n    b: 2\n    d: *a\n")

	t.Run("equal-infinite-trees", func(t *testing.T) {
		diffs, err := compareWithTimeout(t, period1, period2Equal, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs for equal period-1 vs period-2 cycles, got %d: %+v", len(diffs), diffs)
		}
	})

	t.Run("differing-depth-2-leaf", func(t *testing.T) {
		diffs, err := compareWithTimeout(t, period1, period2Diff, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 {
			t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
		}
		if diffs[0].Type != DiffModified || diffs[0].Path.String() != "a.d.b" || diffs[0].From != 1 || diffs[0].To != 2 {
			t.Errorf("unexpected diff: %+v", diffs[0])
		}
	})
}

func TestCompare_CyclicYAML_MutuallyNested(t *testing.T) {
	from := []byte("a: &a\n  b: &b\n    x: *a\n    y: *b\n    v: 1\n")
	to := []byte("a: &a\n  b: &b\n    x: *a\n    y: *b\n    v: 2\n")

	diffs, err := compareWithTimeout(t, from, from, nil)
	if err != nil {
		t.Fatalf("Compare() identical returned error: %v", err)
	}
	if len(diffs) != 0 {
		t.Fatalf("expected 0 diffs for identical mutually nested cycles, got %d: %+v", len(diffs), diffs)
	}

	diffs, err = compareWithTimeout(t, from, to, nil)
	if err != nil {
		t.Fatalf("Compare() modified returned error: %v", err)
	}
	if len(diffs) != 1 {
		t.Fatalf("expected 1 diff, got %d: %+v", len(diffs), diffs)
	}
	if diffs[0].Type != DiffModified || diffs[0].Path.String() != "a.b.v" {
		t.Errorf("unexpected diff: %+v", diffs[0])
	}
}

func TestCompare_CrossLinkedCyclicCliquesAndAliasBombs(t *testing.T) {
	// Identical 16-anchor mapping clique: without equal-pair memoization this
	// explores >32k simple paths and trips the budget. With memoization (and
	// node-level K8s pre-check) it finishes in <1ms with 0 diffs and no error.
	t.Run("identical-mapping-clique", func(t *testing.T) {
		doc := generateCyclicMappingClique(16, 0)
		for _, tc := range []struct {
			name string
			opts *Options
		}{
			{"default", nil},
			{"detect-k8s", &Options{DetectKubernetes: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				diffs, err := compareWithTimeout(t, doc, doc, tc.opts)
				if err != nil {
					t.Fatalf("Compare() returned error: %v", err)
				}
				if len(diffs) != 0 {
					t.Fatalf("expected 0 diffs for identical clique, got %d", len(diffs))
				}
			})
		}

		// Inverse mode must materialize the collapsed value into From/To:
		// a 16-anchor clique cannot be materialized within the shared budget, so
		// it returns ErrAliasExpansionLimit rather than silent nils (Finding #3),
		// while a smaller 8-anchor identical clique collapses cleanly.
		if _, err := compareWithTimeout(t, doc, doc, &Options{Unchanged: true}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit when materializing 16-anchor clique in --unchanged, got %v", err)
		}
		smallClique := generateCyclicMappingClique(8, 0)
		invDiffs, err := compareWithTimeout(t, smallClique, smallClique, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare(--unchanged, 8-anchor clique) returned error: %v", err)
		}
		if len(invDiffs) != 1 || invDiffs[0].Type != DiffUnchanged || invDiffs[0].Path.String() != "" {
			t.Fatalf("expected 1 collapsed root DiffUnchanged, got %d", len(invDiffs))
		}
	})

	// Identical 16-anchor sequence clique pins equal-pair memoization in
	// compareSequenceNodesWithCycles as well as non-clearing deepEqualSequenceNodes.
	t.Run("identical-sequence-clique", func(t *testing.T) {
		doc := generateCyclicSequenceClique(16)
		diffs, err := compareWithTimeout(t, doc, doc, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs for identical sequence clique, got %d", len(diffs))
		}

		n1 := resolveNode(nodeFromYAML(t, string(doc)))
		n2 := resolveNode(nodeFromYAML(t, string(doc)))
		if !deepEqualNodesWithTimeout(t, n1, n2, &Options{}) {
			t.Error("expected deepEqualNodes to return true for identical sequence clique")
		}
	})

	// Modified 16-anchor clique would emit >65k diffs without an alias expansion
	// cap; Compare must fail fast with ErrAliasExpansionLimit in both normal and
	// inverse modes (and under DetectKubernetes).
	t.Run("modified-clique-returns-limit-error", func(t *testing.T) {
		from := generateCyclicMappingClique(16, 0)
		to := generateCyclicMappingClique(16, 999)

		for _, tc := range []struct {
			name string
			opts *Options
		}{
			{"default", nil},
			{"unchanged", &Options{Unchanged: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := compareWithTimeout(t, from, to, tc.opts)
				if !errors.Is(err, ErrAliasExpansionLimit) {
					t.Fatalf("expected ErrAliasExpansionLimit, got %v", err)
				}
			})
		}

		// Kubernetes-detected document containing a modified cyclic clique.
		k8sHeader := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cyclic\n"
		fromK8s := append([]byte(k8sHeader), from...)
		toK8s := append([]byte(k8sHeader), to...)
		_, err := compareWithTimeout(t, fromK8s, toK8s, &Options{DetectKubernetes: true})
		if !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit under DetectKubernetes, got %v", err)
		}
		_, err = compareWithTimeout(t, fromK8s, toK8s, &Options{DetectKubernetes: true, Unchanged: true})
		if !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit under DetectKubernetes+Unchanged, got %v", err)
		}
	})

	// Billion-laughs 20-level binary DAG (~500 bytes, 2^20 leaves): Compare and
	// ParseWithOrder must stay bounded and return ErrAliasExpansionLimit rather
	// than OOMing or returning silent nils.
	t.Run("billion-laughs-bounded", func(t *testing.T) {
		from := generateBillionLaughsYAML(20, 1)
		to := generateBillionLaughsYAML(20, 2)

		diffs, err := compareWithTimeout(t, from, from, &Options{DetectKubernetes: true})
		if err != nil {
			t.Fatalf("Compare(identical billion-laughs) returned error: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs for identical billion-laughs, got %d", len(diffs))
		}

		_, err = compareWithTimeout(t, from, to, &Options{DetectKubernetes: true})
		if !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit for modified billion-laughs, got %v", err)
		}

		if _, err := parseWithOrderWithTimeout(t, from); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ParseWithOrder to return ErrAliasExpansionLimit, got %v", err)
		}
	})

	// Shared budget across repeated nodeToInterface emissions (Finding #3 & #4):
	// a ~420-byte fanout bomb removed across many keys must hit the single
	// shared Compare budget and return ErrAliasExpansionLimit instead of
	// allocating hundreds of megabytes or emitting silent nils.
	t.Run("shared-budget-fanout-bomb-removals", func(t *testing.T) {
		bomb := generateFanoutBombYAML(5)
		_, err := compareWithTimeout(t, bomb, []byte("{}\n"), nil)
		if !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit for removed fanout bomb, got %v", err)
		}
	})
}

// TestCompare_LargeValidAliasFilesSucceed verifies that valid non-cyclic files
// with >10,000 scalar or container alias references succeed and preserve
// document path ordering (Findings #2 & #5).
func TestCompare_LargeValidAliasFilesSucceed(t *testing.T) {
	t.Run("10001-scalar-aliases-and-tail-order", func(t *testing.T) {
		build := func(tailPrefix string) []byte {
			var b strings.Builder
			b.WriteString("s: &s hello\nitems:\n")
			for range 10_001 {
				b.WriteString("  - *s\n")
			}
			b.WriteString("tail:\n")
			for i := 1; i <= 11; i++ {
				fmt.Fprintf(&b, "  \"%d\": %s-%d\n", i, tailPrefix, i)
			}
			return []byte(b.String())
		}
		from := build("old")
		to := build("new")

		// Identical file succeeds.
		diffs, err := compareWithTimeout(t, from, from, nil)
		if err != nil {
			t.Fatalf("Compare(identical 10001 scalar aliases) failed: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs, got %d", len(diffs))
		}

		// Modified tail preserves document order ("1", "2", ..., "10", "11")
		// instead of falling back to lexicographic ("1", "10", "11", "2").
		diffs, err = compareWithTimeout(t, from, to, nil)
		if err != nil {
			t.Fatalf("Compare(modified 10001 scalar aliases) failed: %v", err)
		}
		if len(diffs) != 11 {
			t.Fatalf("expected 11 tail diffs, got %d", len(diffs))
		}
		for i, d := range diffs {
			want := fmt.Sprintf("tail.%d", i+1)
			if d.Path.String() != want {
				t.Fatalf("diff[%d] path = %q, want %q (document order broken)", i, d.Path.String(), want)
			}
		}

		// ParseWithOrder also succeeds without error and returns populated docs.
		docs, err := parseWithOrderWithTimeout(t, from)
		if err != nil {
			t.Fatalf("ParseWithOrder(10001 scalar aliases) failed: %v", err)
		}
		if len(docs) != 1 {
			t.Fatalf("expected 1 parsed doc, got %d", len(docs))
		}
		om, ok := docs[0].(*OrderedMap)
		if !ok || om.Values["s"] != "hello" {
			t.Fatalf("expected populated *OrderedMap with s=hello, got %#v", docs[0])
		}
	})

	t.Run("10001-container-aliases-succeed", func(t *testing.T) {
		from := buildContainerAliasedMapping(10_001, "a", true)
		to := buildContainerAliasedMapping(10_001, "b", false)
		fromDocs, toDocs := []*yaml.Node{from}, []*yaml.Node{to}
		diffs, err := newDocComparator(&Options{}, newAliasBudget(fromDocs, toDocs)).compareDocs(fromDocs, toDocs)
		if err != nil {
			t.Fatalf("expected 10,001 valid container aliases to succeed, got %v", err)
		}
		if len(diffs) != 10_001 {
			t.Fatalf("expected 10,001 diffs, got %d", len(diffs))
		}
	})
}

// TestAliasBudget_UnitAndBoundaries pins aliasBudget sizing (floor 10_000 and
// 4x AST scaling), consume() boundary, short-circuit on exceeded budget, and
// node-level K8s detection branches.
func TestAliasBudget_UnitAndBoundaries(t *testing.T) {
	t.Run("budget-sizing-and-consume-boundary", func(t *testing.T) {
		if got := countASTNodes(nil); got != 0 {
			t.Errorf("countASTNodes(nil) = %d, want 0", got)
		}

		small := nodeFromYAML(t, "a: 1\n")
		if got := countASTNodes(small); got != 4 {
			t.Errorf("countASTNodes(small) = %d, want 4", got)
		}
		if got := newAliasBudget([]*yaml.Node{small}).limit; got != 10_000 {
			t.Errorf("small AST budget limit = %d, want 10000", got)
		}

		// Large AST (>2500 nodes) scales at 4x AST node count, summing across
		// multiple documents / slices (pins `nodes += countASTNodes(doc)`).
		large := buildContainerAliasedMapping(1_500, "x", true) // >3000 nodes
		wantLarge := countASTNodes(large) * 4
		if got := newAliasBudget([]*yaml.Node{large}).limit; got != wantLarge {
			t.Errorf("large AST budget limit = %d, want %d", got, wantLarge)
		}
		halfLarge := buildContainerAliasedMapping(700, "x", true) // ~1400 nodes (<2500 each, >2500 combined)
		wantCombined := (countASTNodes(halfLarge) * 2) * 4
		if got := newAliasBudget([]*yaml.Node{halfLarge}, []*yaml.Node{halfLarge}).limit; got != wantCombined {
			t.Errorf("combined multi-doc budget limit = %d, want %d", got, wantCombined)
		}

		b := &aliasBudget{limit: 2}
		if !b.consume() {
			t.Fatalf("1st consume() call should succeed")
		}
		if !b.consume() || b.exceeded {
			t.Fatalf("2nd consume() call should succeed without exceeded")
		}
		if b.consume() || !b.exceeded {
			t.Fatalf("3rd consume() call should fail and set exceeded")
		}
	})

	t.Run("short-circuit-when-budget-already-exceeded", func(t *testing.T) {
		from := nodeFromYAML(t, "a: 1\n")
		to := nodeFromYAML(t, "a: 2\n")
		exceeded := &aliasBudget{limit: 1, used: 1, exceeded: true}

		if diffs := newDocComparator(&Options{}, exceeded).compareNodes(DiffPath{}, from, to); len(diffs) != 0 {
			t.Errorf("expected nil from compareNodes on exceeded budget, got %+v", diffs)
		}
		if diffs := newDocComparator(&Options{Unchanged: true}, exceeded).collectUnchanged(DiffPath{}, from, from, false); len(diffs) != 0 {
			t.Errorf("expected nil from collectUnchanged on exceeded budget, got %+v", diffs)
		}
		if got := nodeToInterfaceWithBudget(from, exceeded); got != nil {
			t.Errorf("expected nil from nodeToInterfaceWithBudget on exceeded budget, got %v", got)
		}

		// K8s docs whose materialization exceeds the shared budget must short-circuit.
		k8sA := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\ndata:\n  x: 1\n")
		k8sB := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\ndata:\n  x: 2\n")
		if diffs, err := newDocComparator(&Options{DetectKubernetes: true}, exceeded).compareDocs([]*yaml.Node{k8sA}, []*yaml.Node{k8sB}); len(diffs) != 0 || !errors.Is(err, ErrAliasExpansionLimit) {
			t.Errorf("expected ErrAliasExpansionLimit from compareDocs on exceeded K8s budget, got diffs=%+v err=%v", diffs, err)
		}
		if diffs, err := newDocComparator(&Options{DetectKubernetes: true}, exceeded).compareDocs([]*yaml.Node{k8sA}, nil); len(diffs) != 0 || !errors.Is(err, ErrAliasExpansionLimit) {
			t.Errorf("expected ErrAliasExpansionLimit from compareDocs (unmatched K8s doc) on exceeded budget, got diffs=%+v err=%v", diffs, err)
		}
		// Partial materialization of an unmatched K8s doc that trips the budget
		// mid-doc yields a non-nil fromDocs[0]; compareDocs must still
		// short-circuit before emitting DiffRemoved.
		k8sAliased := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\ndata:\n  m: &m\n    x: 1\n  a: *m\n  b: *m\n")
		k8sBudget := &aliasBudget{limit: 1}
		if diffs, err := newDocComparator(&Options{DetectKubernetes: true}, k8sBudget).compareDocs([]*yaml.Node{k8sAliased}, nil); len(diffs) != 0 || !k8sBudget.exceeded || !errors.Is(err, ErrAliasExpansionLimit) {
			t.Errorf("expected ErrAliasExpansionLimit on partial K8s materialization, got diffs=%+v exceeded=%v err=%v", diffs, k8sBudget.exceeded, err)
		}
		if diffs, err := newDocComparator(&Options{DetectKubernetes: true, Unchanged: true}, exceeded).collectUnchangedDocs([]*yaml.Node{k8sA}, []*yaml.Node{k8sA}); len(diffs) != 0 || !errors.Is(err, ErrAliasExpansionLimit) {
			t.Errorf("expected ErrAliasExpansionLimit from collectUnchangedDocs on exceeded K8s budget, got diffs=%+v err=%v", diffs, err)
		}
	})

	t.Run("compareDocs-asymmetric-container-alias-cap", func(t *testing.T) {
		fromOver := buildContainerAliasedMapping(3, "a", true)
		toPlain := buildContainerAliasedMapping(3, "b", false)
		if _, err := newDocComparator(&Options{}, &aliasBudget{limit: 2}).compareDocs([]*yaml.Node{fromOver}, []*yaml.Node{toPlain}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit (from aliased), got %v", err)
		}
		if _, err := newDocComparator(&Options{}, &aliasBudget{limit: 2}).compareDocs([]*yaml.Node{toPlain}, []*yaml.Node{fromOver}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit (to aliased), got %v", err)
		}

		// Inverse mode cap on container aliases (both sides).
		fromSame := buildContainerAliasedMapping(3, "same", true)
		toSame := buildContainerAliasedMapping(3, "same", false)
		fromSame.Content = append(fromSame.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "diff"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "1"},
		)
		toSame.Content = append(toSame.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "diff"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "2"},
		)
		if _, err := newDocComparator(&Options{Unchanged: true}, &aliasBudget{limit: 2}).collectUnchangedDocs([]*yaml.Node{fromSame}, []*yaml.Node{toSame}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit (inverse, from aliased), got %v", err)
		}
		if _, err := newDocComparator(&Options{Unchanged: true}, &aliasBudget{limit: 2}).collectUnchangedDocs([]*yaml.Node{toSame}, []*yaml.Node{fromSame}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit (inverse, to aliased), got %v", err)
		}
	})

	t.Run("pathWalker-and-nodeToInterface-container-alias-cap-and-cycle-depth", func(t *testing.T) {
		m := buildContainerAliasedMapping(3, "v", true)
		w := pathWalker{
			pathOrder: make(map[string]int),
			opts:      &Options{},
			buf:       make([]byte, 0, 64),
			lengths:   make([]int, 0, 8),
			budget:    &aliasBudget{limit: 2},
		}
		w.walk(m)
		if _, ok := w.pathOrder["k1.v"]; !ok {
			t.Errorf("expected k1.v registered within limit=2")
		}
		if _, ok := w.pathOrder["k2.v"]; ok {
			t.Errorf("expected k2.v skipped past limit=2")
		}

		b := &aliasBudget{limit: 2}
		om, ok := nodeToInterfaceWithBudget(m, b).(*OrderedMap)
		if !ok || !b.exceeded {
			t.Fatalf("expected *OrderedMap with budget.exceeded=true, got %T exceeded=%v", om, b.exceeded)
		}
		if om.Values["k1"] == nil || om.Values["k2"] != nil {
			t.Errorf("expected k1 materialized and k2 stopped at limit=2, got k1=%v k2=%v", om.Values["k1"], om.Values["k2"])
		}

		// A cyclic mapping must break immediately via state.seen (at depth 2)
		// rather than unrolling up to budget.limit.
		cyclicRoot := nodeFromYAML(t, "a: &a\n  b: b\n  d: *a\n")
		cyclicOM := nodeToInterface(cyclicRoot).(*OrderedMap)
		aMap := cyclicOM.Values["a"].(*OrderedMap)
		dMap := aMap.Values["d"].(*OrderedMap)
		if dMap.Values["d"] != nil {
			t.Fatalf("expected cycle to break at a.d.d == nil, got %T", dMap.Values["d"])
		}

		// isContainerNode must accept MappingNode and SequenceNode only, and
		// reject nil and ScalarNode. Scalar aliases must not consume budget;
		// sequence aliases must consume budget in both walkers.
		if isContainerNode(nil) || isContainerNode(&yaml.Node{Kind: yaml.ScalarNode}) {
			t.Error("expected nil and ScalarNode to not be container nodes")
		}
		if !isContainerNode(&yaml.Node{Kind: yaml.MappingNode}) || !isContainerNode(&yaml.Node{Kind: yaml.SequenceNode}) {
			t.Error("expected MappingNode and SequenceNode to be container nodes")
		}

		scalarAliased := nodeFromYAML(t, "s: &s hi\na: *s\nb: *s\nc: *s\n")
		zeroBudget := &aliasBudget{limit: 0}
		if got := nodeToInterfaceWithBudget(scalarAliased, zeroBudget); got == nil || zeroBudget.exceeded || zeroBudget.used != 0 {
			t.Errorf("scalar aliases should not consume budget: got=%v exceeded=%v used=%d", got, zeroBudget.exceeded, zeroBudget.used)
		}
		wScalar := pathWalker{
			pathOrder: make(map[string]int),
			opts:      &Options{},
			buf:       make([]byte, 0, 64),
			lengths:   make([]int, 0, 8),
			budget:    &aliasBudget{limit: 0},
		}
		wScalar.walk(scalarAliased)
		if _, hasC := wScalar.pathOrder["c"]; !hasC || wScalar.budget.exceeded {
			t.Errorf("scalar aliases should not trip pathWalker budget: hasC=%v exceeded=%v", hasC, wScalar.budget.exceeded)
		}

		seqAliased := nodeFromYAML(t, "s: &s [1]\nk0: *s\nk1: *s\nk2: *s\n")
		bSeq := &aliasBudget{limit: 2}
		seqOM, seqOK := nodeToInterfaceWithBudget(seqAliased, bSeq).(*OrderedMap)
		if !seqOK || !bSeq.exceeded || seqOM.Values["k1"] == nil || seqOM.Values["k2"] != nil {
			t.Errorf("sequence aliases should enforce budget=2: ok=%v exceeded=%v k1=%v k2=%v", seqOK, bSeq.exceeded, seqOM.Values["k1"], seqOM.Values["k2"])
		}
		wSeq := pathWalker{
			pathOrder: make(map[string]int),
			opts:      &Options{},
			buf:       make([]byte, 0, 64),
			lengths:   make([]int, 0, 8),
			budget:    &aliasBudget{limit: 2},
		}
		wSeq.walk(seqAliased)
		if _, hasK1 := wSeq.pathOrder["k1.0"]; !hasK1 {
			t.Errorf("expected sequence alias k1.0 registered within limit=2")
		}
		if _, hasK2 := wSeq.pathOrder["k2.0"]; hasK2 {
			t.Errorf("expected sequence alias k2.0 skipped past limit=2")
		}
	})

	t.Run("unordered-matching-asymmetric-alias-vs-non-alias", func(t *testing.T) {
		// One side has a cyclic alias; the other side has NO aliases at all
		// and matches nodeToInterface's finite nil-truncated shape. Both
		// directions must take the cycle-safe path and report a diff.
		cyclic := []byte("items:\n  - &a\n    b: 1\n    d: *a\n")
		finiteNoAlias := []byte("items:\n  - b: 1\n    d:\n      b: 1\n      d: null\n")

		diffs, err := compareWithTimeout(t, cyclic, finiteNoAlias, &Options{IgnoreOrderChanges: true})
		if err != nil || len(diffs) == 0 {
			t.Fatalf("cyclic vs finite (from aliased) expected diffs, got diffs=%+v err=%v", diffs, err)
		}
		diffs, err = compareWithTimeout(t, finiteNoAlias, cyclic, &Options{IgnoreOrderChanges: true})
		if err != nil || len(diffs) == 0 {
			t.Fatalf("finite vs cyclic (to aliased) expected diffs, got diffs=%+v err=%v", diffs, err)
		}
	})

	t.Run("nodeCycleSet-enter-budget-and-nested-memoization", func(t *testing.T) {
		// Non-aliased containers must not consume budget (pins viaAlias check
		// in enter and isAliasNode).
		plainFrom := nodeFromYAML(t, "a:\n  b:\n    c: 1\n")
		plainTo := nodeFromYAML(t, "a:\n  b:\n    c: 2\n")
		zeroBudget := &aliasBudget{limit: 0}
		diffs, err := newDocComparator(&Options{}, zeroBudget).compareDocs([]*yaml.Node{plainFrom}, []*yaml.Node{plainTo})
		if err != nil || len(diffs) != 1 || zeroBudget.used != 0 {
			t.Fatalf("non-aliased comparison should succeed with 0 budget used: diffs=%+v err=%v used=%d", diffs, err, zeroBudget.used)
		}

		// When budget is exhausted on a viaAlias entry, enter must return false
		// without inserting into active or emitting diffs from the mapping body.
		m1 := resolveNode(nodeFromYAML(t, "onlyFrom: 1\n"))
		m2 := resolveNode(nodeFromYAML(t, "{}\n"))
		cs := &nodeCycleSet{budget: &aliasBudget{limit: 0}}
		if _, entered := cs.enter(m1, m2, true); entered || len(cs.active) != 0 {
			t.Fatalf("expected enter(viaAlias=true) to refuse on limit=0: entered=%v active=%d", entered, len(cs.active))
		}
		aliasM1 := &yaml.Node{Kind: yaml.AliasNode, Alias: m1}
		if got := newDocComparator(&Options{}, &aliasBudget{limit: 0}).compareNodes(DiffPath{"x"}, aliasM1, m2); len(got) != 0 {
			t.Fatalf("expected 0 diffs when viaAlias hits limit=0, got %+v", got)
		}

		// Nested equal container memoization pins prevMinCut restoration on
		// leave: base (&a) contains nested mapping child; when child leaves,
		// s.minCut must restore to base's ID (not 0) so (&a, &a) is cached in
		// equal and subsequent *a aliases consume 0 budget.
		nestedDoc := nodeFromYAML(t, "base: &a\n  child:\n    x: 1\nr0: *a\nr1: *a\nr2: *a\n")
		nestedDocCopy := nodeFromYAML(t, "base: &a\n  child:\n    x: 1\nr0: *a\nr1: *a\nr2: *a\n")
		tight := &aliasBudget{limit: 1}
		diffs, err = newDocComparator(&Options{}, tight).compareDocs([]*yaml.Node{nestedDoc}, []*yaml.Node{nestedDocCopy})
		if err != nil || len(diffs) != 0 || tight.used != 0 {
			t.Fatalf("nested equal container should be memoized and consume 0 budget: diffs=%+v err=%v used=%d", diffs, err, tight.used)
		}
	})

	t.Run("unordered-matching-and-removed-added-values", func(t *testing.T) {
		// Direct pins for nodeHasAlias / matchUnorderedIndices.
		plainSeq := resolveNode(nodeFromYAML(t, "- a: 1\n- b: 2\n"))
		if nodeHasAlias(plainSeq) {
			t.Fatalf("expected plain sequence to have no aliases")
		}
		fromMatch, toMatched := matchUnorderedIndices(plainSeq.Content, plainSeq.Content, []int{0, 1}, []int{0, 1}, &Options{})
		if fromMatch[0] != 0 || fromMatch[1] != 1 || !toMatched[0] || !toMatched[1] {
			t.Fatalf("expected all items matched for identical plain sequence, got fromMatch=%v toMatched=%v", fromMatch, toMatched)
		}

		// Duplicate aliased items exercise toMatched continue and break inside
		// the aliased unordered matching loop:
		// from=[*a, *b, *b], to=[*a, *a, *b] -> unmatched pair (from[2]=*b, to[1]=*a).
		dupFrom := []byte("defs:\n  a: &a\n    v: 1\n  b: &b\n    v: 2\nitems: [*a, *b, *b]\n")
		dupTo := []byte("defs:\n  a: &a\n    v: 1\n  b: &b\n    v: 2\nitems: [*a, *a, *b]\n")
		dupDiffs, err := compareWithTimeout(t, dupFrom, dupTo, &Options{Chroot: "items", IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare(dup aliased) returned error: %v", err)
		}
		if len(dupDiffs) != 1 || dupDiffs[0].Type != DiffModified || dupDiffs[0].Path.String() != "2.v" || dupDiffs[0].From != 2 || dupDiffs[0].To != 1 {
			t.Fatalf("expected single DiffModified at 2.v (2->1), got %+v", dupDiffs)
		}

		// Removed and added value materialization for BOTH non-aliased
		// (fromVals/toVals) and aliased (nodeToInterfaceWithBudget fallback).
		plainRem, err := compareWithTimeout(t, []byte("items: [1, 2]\n"), []byte("items: [1]\n"), &Options{IgnoreOrderChanges: true})
		if err != nil || len(plainRem) != 1 || plainRem[0].Type != DiffRemoved || plainRem[0].From != 2 {
			t.Fatalf("expected non-aliased DiffRemoved with From=2, got diffs=%+v err=%v", plainRem, err)
		}
		plainAdd, err := compareWithTimeout(t, []byte("items: [1]\n"), []byte("items: [1, 3]\n"), &Options{IgnoreOrderChanges: true})
		if err != nil || len(plainAdd) != 1 || plainAdd[0].Type != DiffAdded || plainAdd[0].To != 3 {
			t.Fatalf("expected non-aliased DiffAdded with To=3, got diffs=%+v err=%v", plainAdd, err)
		}

		aliasBase := []byte("def: &a [1]\nitems: [*a]\n")
		aliasExtra := []byte("def: &a [1]\nitems: [*a, 9]\n")
		aliasRem, err := compareWithTimeout(t, aliasExtra, aliasBase, &Options{Chroot: "items", IgnoreOrderChanges: true})
		if err != nil || len(aliasRem) != 1 || aliasRem[0].Type != DiffRemoved || aliasRem[0].From != 9 {
			t.Fatalf("expected aliased DiffRemoved with From=9, got diffs=%+v err=%v", aliasRem, err)
		}
		aliasAdd, err := compareWithTimeout(t, aliasBase, aliasExtra, &Options{Chroot: "items", IgnoreOrderChanges: true})
		if err != nil || len(aliasAdd) != 1 || aliasAdd[0].Type != DiffAdded || aliasAdd[0].To != 9 {
			t.Fatalf("expected aliased DiffAdded with To=9, got diffs=%+v err=%v", aliasAdd, err)
		}
	})

	t.Run("isKubernetesResourceNode-branches", func(t *testing.T) {
		cases := []struct {
			name string
			node *yaml.Node
			want bool
		}{
			{"nil", nil, false},
			{"scalar-doc", nodeFromYAML(t, "hello\n"), false},
			{"sequence-root-with-k8s-pairs", nodeFromYAML(t, "- apiVersion\n- v1\n- kind\n- Pod\n- metadata\n- name: p\n"), false},
			{"missing-apiVersion", nodeFromYAML(t, "kind: Pod\nmetadata:\n  name: x\n"), false},
			{"non-string-apiVersion", nodeFromYAML(t, "apiVersion: 1\nkind: Pod\nmetadata:\n  name: x\n"), false},
			{"non-scalar-apiVersion", nodeFromYAML(t, "apiVersion: [v1]\nkind: Pod\nmetadata:\n  name: x\n"), false},
			{"missing-kind", nodeFromYAML(t, "apiVersion: v1\nmetadata:\n  name: x\n"), false},
			{"non-string-kind", nodeFromYAML(t, "apiVersion: v1\nkind: true\nmetadata:\n  name: x\n"), false},
			{"missing-metadata", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\n"), false},
			{"non-map-metadata", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\nmetadata: foo\n"), false},
			{"sequence-metadata-with-name-pair", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\nmetadata:\n  - name\n  - p\n"), false},
			{"empty-metadata", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\nmetadata: {}\n"), false},
			{"valid-name", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\nmetadata:\n  name: p\n"), true},
			{"valid-aliased-apiVersion", nodeFromYAML(t, "v: &v v1\napiVersion: *v\nkind: Pod\nmetadata:\n  name: p\n"), true},
			{"valid-generateName", nodeFromYAML(t, "apiVersion: v1\nkind: Pod\nmetadata:\n  generateName: p-\n"), true},
		}
		for _, tc := range cases {
			if got := isKubernetesResourceNode(tc.node); got != tc.want {
				t.Errorf("%s: isKubernetesResourceNode() = %v, want %v", tc.name, got, tc.want)
			}
		}
		if _, ok := stringScalarNodeValue(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!str", Value: "v1"}); ok {
			t.Errorf("stringScalarNodeValue must reject non-ScalarNode even with !!str tag")
		}
	})
}

func TestCompare_NonCyclicSharedAliasDAG(t *testing.T) {
	t.Run("mapping-dag", func(t *testing.T) {
		from := []byte("base: &b\n  x: 1\nf1: *b\nf2: *b\n")
		to := []byte("base: &b\n  x: 2\nf1: *b\nf2: *b\n")

		diffs, err := compareWithTimeout(t, from, to, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		gotPaths := make([]string, len(diffs))
		for i, d := range diffs {
			gotPaths[i] = d.Path.String()
		}
		wantPaths := []string{"base.x", "f1.x", "f2.x"}
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("expected diffs at %v (pins cycles.leave), got %v", wantPaths, gotPaths)
		}
	})

	t.Run("sequence-dag", func(t *testing.T) {
		from := []byte("base: &s\n  - 1\nf1: *s\nf2: *s\n")
		to := []byte("base: &s\n  - 2\nf1: *s\nf2: *s\n")

		diffs, err := compareWithTimeout(t, from, to, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		gotPaths := make([]string, len(diffs))
		for i, d := range diffs {
			gotPaths[i] = d.Path.String()
		}
		wantPaths := []string{"base.0", "f1.0", "f2.0"}
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("expected diffs at %v (pins sequence cycles.leave), got %v", wantPaths, gotPaths)
		}
	})
}

func TestInverse_CyclicYAML(t *testing.T) {
	t.Run("identical-cyclic-mapping", func(t *testing.T) {
		doc := []byte("a: &a\n  b: b\n  c: c\n  d: *a\n")
		diffs, err := compareWithTimeout(t, doc, doc, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "" {
			t.Fatalf("expected 1 collapsed root DiffUnchanged, got %+v", diffs)
		}
	})

	t.Run("partial-cyclic-mapping", func(t *testing.T) {
		from := []byte("a: &a\n  b: b\n  c: c\n  d: *a\n")
		to := []byte("a: &a\n  b: b\n  c: x\n  d: *a\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "a.b" {
			t.Fatalf("expected single DiffUnchanged at a.b (no duplicate a.d.b), got %+v", diffs)
		}
	})

	t.Run("identical-cyclic-sequence", func(t *testing.T) {
		doc := []byte("a: &a\n  - 1\n  - *a\n")
		diffs, err := compareWithTimeout(t, doc, doc, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "" {
			t.Fatalf("expected 1 collapsed root DiffUnchanged, got %+v", diffs)
		}
	})

	t.Run("partial-cyclic-sequence-positional", func(t *testing.T) {
		from := []byte("a: &a\n  - 1\n  - 2\n  - *a\n")
		to := []byte("a: &a\n  - 1\n  - 9\n  - *a\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "a.0" {
			t.Fatalf("expected single DiffUnchanged at a.0, got %+v", diffs)
		}
	})

	t.Run("partial-cyclic-sequence-ignore-order", func(t *testing.T) {
		from := []byte("a: &a\n  - 1\n  - 2\n  - *a\n")
		to := []byte("a: &a\n  - 1\n  - 9\n  - *a\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true, IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "a.0" {
			t.Fatalf("expected single DiffUnchanged at a.0, got %+v", diffs)
		}
	})

	t.Run("partial-cyclic-sequence-by-identifier", func(t *testing.T) {
		from := []byte("items: &items\n  - name: first\n    keep: 1\n    chg: 1\n    back: *items\n")
		to := []byte("items: &items\n  - name: first\n    keep: 1\n    chg: 2\n    back: *items\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true, DetectKubernetes: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		gotPaths := make([]string, len(diffs))
		for i, d := range diffs {
			gotPaths[i] = d.Path.String()
		}
		wantPaths := []string{"items.first.name", "items.first.keep"}
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("expected unchanged paths %v, got %v", wantPaths, gotPaths)
		}
	})

	t.Run("dag-aliases-preserved", func(t *testing.T) {
		from := []byte("base: &b\n  keep: 1\n  chg: 1\nf1: *b\nf2: *b\n")
		to := []byte("base: &b\n  keep: 1\n  chg: 2\nf1: *b\nf2: *b\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		gotPaths := make([]string, len(diffs))
		for i, d := range diffs {
			gotPaths[i] = d.Path.String()
		}
		wantPaths := []string{"base.keep", "f1.keep", "f2.keep"}
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("expected unchanged paths %v (pins inverse cycles.leave), got %v", wantPaths, gotPaths)
		}
	})

	t.Run("sequence-dag-aliases-preserved", func(t *testing.T) {
		from := []byte("base: &s\n  - 1\n  - 2\nf1: *s\nf2: *s\n")
		to := []byte("base: &s\n  - 1\n  - 9\nf1: *s\nf2: *s\n")
		diffs, err := compareWithTimeout(t, from, to, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		gotPaths := make([]string, len(diffs))
		for i, d := range diffs {
			gotPaths[i] = d.Path.String()
		}
		wantPaths := []string{"base.0", "f1.0", "f2.0"}
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("expected unchanged paths %v (pins inverse sequence cycles.leave), got %v", wantPaths, gotPaths)
		}
	})
}

func TestDeepEqualNodes_Cyclic(t *testing.T) {
	opts := &Options{}

	cases := []struct {
		name string
		from string
		to   string
		want bool
	}{
		{
			name: "identical cyclic mapping",
			from: "a: &a\n  b: b\n  c: c\n  d: *a\n",
			to:   "a: &a\n  b: b\n  c: c\n  d: *a\n",
			want: true,
		},
		{
			name: "modified cyclic mapping",
			from: "a: &a\n  b: b\n  c: c\n  d: *a\n",
			to:   "a: &a\n  b: b\n  c: x\n  d: *a\n",
			want: false,
		},
		{
			name: "asymmetric cyclic vs finite mapping",
			from: "a: &a\n  b: 1\n  d: *a\n",
			to:   "a:\n  b: 1\n  d:\n    b: 1\n",
			want: false,
		},
		{
			name: "period-1 vs period-2 equal cyclic mapping",
			from: "a: &a\n  b: 1\n  d: *a\n",
			to:   "a: &a\n  b: 1\n  d:\n    b: 1\n    d: *a\n",
			want: true,
		},
		{
			name: "identical cyclic sequence",
			from: "a: &a\n  - 1\n  - *a\n",
			to:   "a: &a\n  - 1\n  - *a\n",
			want: true,
		},
		{
			name: "modified cyclic sequence",
			from: "a: &a\n  - 1\n  - *a\n",
			to:   "a: &a\n  - 2\n  - *a\n",
			want: false,
		},
		{
			name: "non-cyclic mapping DAG equal",
			from: "base: &b\n  x: 1\nf1: *b\nf2: *b\n",
			to:   "base: &b\n  x: 1\nf1: *b\nf2: *b\n",
			want: true,
		},
		{
			name: "non-cyclic sequence DAG unequal on second reference",
			from: "base: &s\n  - 1\nf1: *s\nf2: *s\n",
			to:   "base: &s\n  - 1\nf1: *s\nf2:\n  - 2\n",
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fromN := resolveNode(nodeFromYAML(t, tc.from))
			toN := resolveNode(nodeFromYAML(t, tc.to))
			if got := deepEqualNodesWithTimeout(t, fromN, toN, opts); got != tc.want {
				t.Errorf("deepEqualNodes() = %v, want %v", got, tc.want)
			}
		})
	}

	// Non-clearing visited set keeps deepEqualNodes polynomial on 16-anchor cliques.
	t.Run("16-anchor cyclic mapping clique", func(t *testing.T) {
		doc := string(generateCyclicMappingClique(16, 0))
		fromN := resolveNode(nodeFromYAML(t, doc))
		toN := resolveNode(nodeFromYAML(t, doc))
		if !deepEqualNodesWithTimeout(t, fromN, toN, opts) {
			t.Error("expected deepEqualNodes to return true for identical 16-anchor clique")
		}
	})
}
