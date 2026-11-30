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

func runWithTimeout(t *testing.T, label string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(cyclicTestTimeout):
		t.Fatalf("%s timed out after %v (possible infinite loop or exponential blowup)", label, cyclicTestTimeout)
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

// buildAliasedMappingPair constructs a MappingNode with count keys ("k0".."k{count-1}")
// where each value is an AliasNode pointing to a shared scalar target (if aliased)
// or a plain ScalarNode (if !aliased).
func buildAliasedMappingPair(count int, val string, aliased bool) *yaml.Node {
	target := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val}
	content := make([]*yaml.Node, 0, count*2)
	for i := range count {
		k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("k%d", i)}
		var v *yaml.Node
		if aliased {
			v = &yaml.Node{Kind: yaml.AliasNode, Alias: target}
		} else {
			v = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val}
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

	// Direct exercise of the package-internal compareMappingNodes wrapper with a
	// non-empty diff result (pins RETURN_ZERO mutation on the wrapper).
	fromMap := resolveNode(nodeFromYAML(t, string(from))).Content[1]
	toMap := resolveNode(nodeFromYAML(t, string(to))).Content[1]
	directDiffs := compareMappingNodes(DiffPath{"a"}, fromMap, toMap, &Options{})
	if len(directDiffs) != 1 || directDiffs[0].Path.String() != "a.c" {
		t.Fatalf("expected 1 diff from compareMappingNodes at a.c, got %+v", directDiffs)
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

	// Direct exercise of the package-internal unordered wrapper (pins
	// RETURN_ZERO mutation on the wrapper).
	t.Run("unordered-wrapper", func(t *testing.T) {
		fromSeq := resolveNode(nodeFromYAML(t, "a:\n  - 1\n  - 2\n")).Content[1]
		toSeq := resolveNode(nodeFromYAML(t, "a:\n  - 2\n  - 3\n")).Content[1]
		modDiffs := compareSequenceNodesUnordered(DiffPath{"a"}, fromSeq, toSeq, &Options{})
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
	// that happens to look identical after nodeToInterface's cycle truncation.
	t.Run("ignore-order-cyclic-vs-finite-nil-not-equal", func(t *testing.T) {
		from := []byte("items:\n  - a: &a\n      b: 1\n      d: *a\n  - extra: 1\n")
		to := []byte("items:\n  - a:\n      b: 1\n      d:\n        b: 1\n        d: null\n")

		diffs, err := compareWithTimeout(t, from, to, &Options{IgnoreOrderChanges: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) < 2 {
			t.Fatalf("expected diffs for both cyclic-vs-finite mismatch and removed extra, got %+v", diffs)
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
	// inverse.go): a failed equality check between from[0] and to[0] visits
	// shared pair (&m, &n) before returning false; reset() must clear it so
	// from[1] (which aliases *m and matches tag: 2) does not falsely match to[0].
	t.Run("unordered-visited-reset-between-pairs", func(t *testing.T) {
		from := []byte("items:\n  - a: &m\n      x: 1\n      y: 1\n    tag: 1\n  - a: *m\n    tag: 2\n")
		to := []byte("items:\n  - a: &n\n      x: 1\n      y: 2\n    tag: 2\n")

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
		fromMixed := []byte("items:\n  - name: keep\n  - a: &m\n      x: 1\n      y: 1\n    tag: 1\n  - a: *m\n    tag: 2\n")
		toMixed := []byte("items:\n  - name: keep\n  - a: &n\n      x: 1\n      y: 2\n    tag: 2\n")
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
	// explores >32k simple paths and trips maxAliasExpansions. With memoization
	// it finishes in <1ms with 0 diffs and no error.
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

		// Inverse mode collapses wholly-equal clique via non-clearing nodeVisitedSet.
		invDiffs, err := compareWithTimeout(t, doc, doc, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare(--unchanged) returned error: %v", err)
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

		runWithTimeout(t, "deepEqualNodes(sequence-clique)", func() {
			n1 := resolveNode(nodeFromYAML(t, string(doc)))
			n2 := resolveNode(nodeFromYAML(t, string(doc)))
			if !deepEqualNodes(n1, n2, &Options{}) {
				t.Error("expected deepEqualNodes to return true for identical sequence clique")
			}
		})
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

	// Billion-laughs 20-level binary DAG (~500 bytes, 2^20 leaves): extractPathOrder,
	// nodeToInterface, and Compare (default + DetectKubernetes) must all stay
	// bounded in time and memory.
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
	})
}

// TestAliasExpansionCap_ExactBoundaries pins the literal 10_000 cap, `>=`
// boundary, `++` counter, and early-return short-circuit across nodeCycleSet
// (both sides, normal and inverse), pathWalker, and nodeToInterfaceImpl.
func TestAliasExpansionCap_ExactBoundaries(t *testing.T) {
	const (
		wantLimit = 10_000
		overLimit = 10_001
	)

	t.Run("compareDocs-exact-boundary", func(t *testing.T) {
		// Exactly 10,000 aliases on from side (to side unaliased): allowed
		// (pins INTEGER_DECREMENT 10_000 -> 9999).
		fromAt := buildAliasedMappingPair(wantLimit, "a", true)
		toAt := buildAliasedMappingPair(wantLimit, "b", false)
		diffs, err := compareDocs([]*yaml.Node{fromAt}, []*yaml.Node{toAt}, &Options{})
		if err != nil {
			t.Fatalf("expected no error at exact limit %d, got %v", wantLimit, err)
		}
		if len(diffs) != wantLimit {
			t.Fatalf("expected %d diffs at exact limit, got %d", wantLimit, len(diffs))
		}

		// 10,001 aliases on from side only: rejected (pins INTEGER_INCREMENT
		// 10_000 -> 10001, >= vs >, and from-side check).
		fromOver := buildAliasedMappingPair(overLimit, "a", true)
		toPlain := buildAliasedMappingPair(overLimit, "b", false)
		if _, err := compareDocs([]*yaml.Node{fromOver}, []*yaml.Node{toPlain}, &Options{}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit at limit+1 (from aliased), got %v", err)
		}

		// 10,001 aliases on to side only: rejected (pins || vs && and to-side check).
		if _, err := compareDocs([]*yaml.Node{toPlain}, []*yaml.Node{fromOver}, &Options{}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit at limit+1 (to aliased), got %v", err)
		}
	})

	t.Run("collectUnchangedDocsChecked-exact-boundary", func(t *testing.T) {
		// Build two mappings that differ at a trailing key so collectUnchanged
		// descends into all aliased keys instead of collapsing at the root.
		addDiffKey := func(m *yaml.Node, val string) {
			m.Content = append(m.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "diff"},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val},
			)
		}

		fromAt := buildAliasedMappingPair(wantLimit, "same", true)
		toAt := buildAliasedMappingPair(wantLimit, "same", false)
		addDiffKey(fromAt, "1")
		addDiffKey(toAt, "2")
		diffs, err := collectUnchangedDocsChecked([]*yaml.Node{fromAt}, []*yaml.Node{toAt}, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("expected no error at exact limit %d in inverse mode, got %v", wantLimit, err)
		}
		if len(diffs) != wantLimit {
			t.Fatalf("expected %d unchanged entries at exact limit, got %d", wantLimit, len(diffs))
		}

		fromOver := buildAliasedMappingPair(overLimit, "same", true)
		toPlain := buildAliasedMappingPair(overLimit, "same", false)
		addDiffKey(fromOver, "1")
		addDiffKey(toPlain, "2")
		if _, err := collectUnchangedDocsChecked([]*yaml.Node{fromOver}, []*yaml.Node{toPlain}, &Options{Unchanged: true}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit at limit+1 (from aliased, inverse), got %v", err)
		}
		if _, err := collectUnchangedDocsChecked([]*yaml.Node{toPlain}, []*yaml.Node{fromOver}, &Options{Unchanged: true}); !errors.Is(err, ErrAliasExpansionLimit) {
			t.Fatalf("expected ErrAliasExpansionLimit at limit+1 (to aliased, inverse), got %v", err)
		}

		// Directly verify collectUnchangedDocs stops emitting entries once the
		// cap fires (pins BRANCH_IF on `if !cycles.expandAlias() { return nil }`
		// in collectUnchangedWithCycles).
		cappedDiffs := collectUnchangedDocs([]*yaml.Node{fromOver}, []*yaml.Node{toPlain}, &Options{Unchanged: true})
		if len(cappedDiffs) != wantLimit {
			t.Fatalf("expected collectUnchangedDocs to stop at %d entries, got %d", wantLimit, len(cappedDiffs))
		}
	})

	t.Run("pathWalker-exact-boundary", func(t *testing.T) {
		m := buildAliasedMappingPair(overLimit, "v", true)
		order := extractPathOrder([]*yaml.Node{m}, nil, &Options{})
		lastAllowed := fmt.Sprintf("k%d", wantLimit-1)
		firstBlocked := fmt.Sprintf("k%d", wantLimit)
		if _, ok := order[lastAllowed]; !ok {
			t.Errorf("expected %s to be registered in pathOrder at exact limit", lastAllowed)
		}
		if _, ok := order[firstBlocked]; ok {
			t.Errorf("expected %s to be skipped past %d", firstBlocked, wantLimit)
		}
	})

	t.Run("nodeToInterface-exact-boundary-and-cycle-depth", func(t *testing.T) {
		m := buildAliasedMappingPair(overLimit, "v", true)
		om, ok := nodeToInterface(m).(*OrderedMap)
		if !ok {
			t.Fatalf("expected *OrderedMap, got %T", nodeToInterface(m))
		}
		lastAllowed := fmt.Sprintf("k%d", wantLimit-1)
		firstBlocked := fmt.Sprintf("k%d", wantLimit)
		if om.Values[lastAllowed] != "v" {
			t.Errorf("expected %s == \"v\" at exact limit, got %v", lastAllowed, om.Values[lastAllowed])
		}
		if om.Values[firstBlocked] != nil {
			t.Errorf("expected %s == nil past %d, got %v", firstBlocked, wantLimit, om.Values[firstBlocked])
		}

		// A cyclic mapping must break immediately via state.seen (at depth 2)
		// rather than unrolling up to maxAliasExpansions (pins state.seen check
		// and insertion in nodeToInterfaceImpl).
		cyclicRoot := nodeFromYAML(t, "a: &a\n  b: b\n  d: *a\n")
		cyclicOM, ok := nodeToInterface(cyclicRoot).(*OrderedMap)
		if !ok {
			t.Fatalf("expected *OrderedMap for cyclic root")
		}
		aMap, ok := cyclicOM.Values["a"].(*OrderedMap)
		if !ok {
			t.Fatalf("expected *OrderedMap for a, got %T", cyclicOM.Values["a"])
		}
		dMap, ok := aMap.Values["d"].(*OrderedMap)
		if !ok {
			t.Fatalf("expected *OrderedMap for a.d, got %T", aMap.Values["d"])
		}
		if dMap.Values["d"] != nil {
			t.Fatalf("expected cycle to break at a.d.d == nil, got %T", dMap.Values["d"])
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
			var got bool
			runWithTimeout(t, "deepEqualNodes("+tc.name+")", func() {
				got = deepEqualNodes(fromN, toN, opts)
			})
			if got != tc.want {
				t.Errorf("deepEqualNodes() = %v, want %v", got, tc.want)
			}
		})
	}

	// Non-clearing visited set keeps deepEqualNodes polynomial on 16-anchor cliques.
	t.Run("16-anchor cyclic mapping clique", func(t *testing.T) {
		doc := string(generateCyclicMappingClique(16, 0))
		fromN := resolveNode(nodeFromYAML(t, doc))
		toN := resolveNode(nodeFromYAML(t, doc))
		var got bool
		runWithTimeout(t, "deepEqualNodes(16-anchor-clique)", func() {
			got = deepEqualNodes(fromN, toN, opts)
		})
		if !got {
			t.Error("expected deepEqualNodes to return true for identical 16-anchor clique")
		}
	})
}
