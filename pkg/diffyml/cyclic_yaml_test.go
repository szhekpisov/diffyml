package diffyml

import (
	"slices"
	"testing"
)

// TestCompare_CyclicYAML_Issue287 reproduces https://github.com/szhekpisov/diffyml/issues/287:
// comparing identical YAML documents containing a self-referential anchor/alias
// must terminate cleanly and report no differences.
func TestCompare_CyclicYAML_Issue287(t *testing.T) {
	doc := []byte("a: &a\n  b: b\n  c: c\n  d: *a\n")

	diffs, err := Compare(doc, doc, nil)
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

	diffs, err := Compare(from, to, nil)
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
			diffs, err := Compare(same, same, tc.opts)
			if err != nil {
				t.Fatalf("Compare() returned error: %v", err)
			}
			if len(diffs) != 0 {
				t.Fatalf("expected 0 diffs, got %d: %+v", len(diffs), diffs)
			}
		})

		t.Run(tc.name+"/modified", func(t *testing.T) {
			diffs, err := Compare(same, mod, tc.opts)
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
		diffs, err := Compare(from, to, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffModified || diffs[0].Path.String() != "rules.0.a.x" || diffs[0].From != 1 || diffs[0].To != 2 {
			t.Fatalf("expected 1 DiffModified at rules.0.a.x, got %+v", diffs)
		}
	})
}

func TestCompare_CyclicSequence_ByIdentifier(t *testing.T) {
	from := []byte("items: &items\n  - name: first\n    v: 1\n    back: *items\n")
	to := []byte("items: &items\n  - name: first\n    v: 2\n    back: *items\n")

	diffs, err := Compare(from, to, nil)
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
		diffs, err := Compare(cyclic, finite, nil)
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
		diffs, err := Compare(cyclic, finite, nil)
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
		diffs, err := Compare(period1, period2Equal, nil)
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 0 {
			t.Fatalf("expected 0 diffs for equal period-1 vs period-2 cycles, got %d: %+v", len(diffs), diffs)
		}
	})

	t.Run("differing-depth-2-leaf", func(t *testing.T) {
		diffs, err := Compare(period1, period2Diff, nil)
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

	diffs, err := Compare(from, from, nil)
	if err != nil {
		t.Fatalf("Compare() identical returned error: %v", err)
	}
	if len(diffs) != 0 {
		t.Fatalf("expected 0 diffs for identical mutually nested cycles, got %d: %+v", len(diffs), diffs)
	}

	diffs, err = Compare(from, to, nil)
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

func TestCompare_NonCyclicSharedAliasDAG(t *testing.T) {
	t.Run("mapping-dag", func(t *testing.T) {
		from := []byte("base: &b\n  x: 1\nf1: *b\nf2: *b\n")
		to := []byte("base: &b\n  x: 2\nf1: *b\nf2: *b\n")

		diffs, err := Compare(from, to, nil)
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

		diffs, err := Compare(from, to, nil)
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
		diffs, err := Compare(doc, doc, &Options{Unchanged: true})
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
		diffs, err := Compare(from, to, &Options{Unchanged: true})
		if err != nil {
			t.Fatalf("Compare() returned error: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Type != DiffUnchanged || diffs[0].Path.String() != "a.b" {
			t.Fatalf("expected single DiffUnchanged at a.b (no duplicate a.d.b), got %+v", diffs)
		}
	})

	t.Run("identical-cyclic-sequence", func(t *testing.T) {
		doc := []byte("a: &a\n  - 1\n  - *a\n")
		diffs, err := Compare(doc, doc, &Options{Unchanged: true})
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
		diffs, err := Compare(from, to, &Options{Unchanged: true})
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
		diffs, err := Compare(from, to, &Options{Unchanged: true, IgnoreOrderChanges: true})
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
		diffs, err := Compare(from, to, &Options{Unchanged: true, DetectKubernetes: true})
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
		diffs, err := Compare(from, to, &Options{Unchanged: true})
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
			if got := deepEqualNodes(fromN, toN, opts); got != tc.want {
				t.Errorf("deepEqualNodes() = %v, want %v", got, tc.want)
			}
		})
	}
}
