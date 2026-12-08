package diffyml

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// TestResolveMergeKeys_Semantics verifies every merge-key shape against the
// expected materialized *OrderedMap after parse-time resolveMergeKeys.
func TestResolveMergeKeys_Semantics(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want *OrderedMap
	}{
		{
			name: "simple_merge",
			yaml: `
base: &b
  a: 1
  b: 2
host:
  <<: *b
  c: 3
`,
			want: &OrderedMap{
				Keys: []string{"base", "host"},
				Values: map[string]any{
					"base": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 1, "b": 2}},
					"host": &OrderedMap{Keys: []string{"a", "b", "c"}, Values: map[string]any{"a": 1, "b": 2, "c": 3}},
				},
			},
		},
		{
			name: "explicit_key_before_merge_wins",
			yaml: `
base: &b
  a: 1
  b: 2
host:
  a: 99
  <<: *b
`,
			want: &OrderedMap{
				Keys: []string{"base", "host"},
				Values: map[string]any{
					"base": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 1, "b": 2}},
					"host": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 99, "b": 2}},
				},
			},
		},
		{
			name: "explicit_key_after_merge_wins_without_duplicate",
			yaml: `
base: &b
  a: 1
  b: 2
host:
  <<: *b
  b: 99
`,
			want: &OrderedMap{
				Keys: []string{"base", "host"},
				Values: map[string]any{
					"base": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 1, "b": 2}},
					"host": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 1, "b": 99}},
				},
			},
		},
		{
			name: "nested_merge_in_source",
			yaml: `
inner: &inner
  x: 1
outer: &outer
  <<: *inner
  y: 2
host:
  <<: *outer
  z: 3
`,
			want: &OrderedMap{
				Keys: []string{"inner", "outer", "host"},
				Values: map[string]any{
					"inner": &OrderedMap{Keys: []string{"x"}, Values: map[string]any{"x": 1}},
					"outer": &OrderedMap{Keys: []string{"x", "y"}, Values: map[string]any{"x": 1, "y": 2}},
					"host":  &OrderedMap{Keys: []string{"x", "y", "z"}, Values: map[string]any{"x": 1, "y": 2, "z": 3}},
				},
			},
		},
		{
			name: "merge_in_sequence_item",
			yaml: `
defaults: &d
  retries: 3
items:
  - <<: *d
    name: a
  - <<: *d
    name: b
    retries: 9
`,
			want: &OrderedMap{
				Keys: []string{"defaults", "items"},
				Values: map[string]any{
					"defaults": &OrderedMap{Keys: []string{"retries"}, Values: map[string]any{"retries": 3}},
					"items": []any{
						&OrderedMap{Keys: []string{"retries", "name"}, Values: map[string]any{"retries": 3, "name": "a"}},
						&OrderedMap{Keys: []string{"name", "retries"}, Values: map[string]any{"retries": 9, "name": "b"}},
					},
				},
			},
		},
		{
			name: "non_mapping_source_silently_dropped",
			yaml: `
seq: &s
  - 1
  - 2
host:
  <<: *s
  a: 1
`,
			want: &OrderedMap{
				Keys: []string{"seq", "host"},
				Values: map[string]any{
					"seq":  []any{1, 2},
					"host": &OrderedMap{Keys: []string{"a"}, Values: map[string]any{"a": 1}},
				},
			},
		},
		{
			name: "explicit_value_matching_merged_key_not_shadowed",
			yaml: `
base: &b
  foo: 1
host:
  <<: *b
  bar: foo
`,
			want: &OrderedMap{
				Keys: []string{"base", "host"},
				Values: map[string]any{
					"base": &OrderedMap{Keys: []string{"foo"}, Values: map[string]any{"foo": 1}},
					"host": &OrderedMap{Keys: []string{"foo", "bar"}, Values: map[string]any{"foo": 1, "bar": "foo"}},
				},
			},
		},
		{
			name: "no_merge_keys_at_all",
			yaml: `
plain:
  a: 1
  b: 2
list:
  - x
  - y
`,
			want: &OrderedMap{
				Keys: []string{"plain", "list"},
				Values: map[string]any{
					"plain": &OrderedMap{Keys: []string{"a", "b"}, Values: map[string]any{"a": 1, "b": 2}},
					"list":  []any{"x", "y"},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolved := decodeOne(t, tc.yaml)
			resolveMergeKeys(resolved)

			got := nodeToInterface(resolved)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("nodeToInterface mismatch after resolveMergeKeys\n--- got ---\n%#v\n--- want ---\n%#v", got, tc.want)
			}
		})
	}
}

// TestResolveMergeKeys_Idempotent confirms that resolving twice produces the
// same tree as resolving once: a second pass finds no "<<" keys and is a no-op.
func TestResolveMergeKeys_Idempotent(t *testing.T) {
	src := `
base: &b
  a: 1
host:
  <<: *b
  c: 2
`
	n := decodeOne(t, src)
	resolveMergeKeys(n)
	once := nodeToInterface(n)

	resolveMergeKeys(n)
	twice := nodeToInterface(n)

	if !reflect.DeepEqual(once, twice) {
		t.Errorf("resolveMergeKeys is not idempotent\nonce:  %#v\ntwice: %#v", once, twice)
	}
}

// TestResolveMergeKeys_NilSafe pins the nil-input guard so coverage of the
// dispatch's early return is explicit.
func TestResolveMergeKeys_NilSafe(t *testing.T) {
	resolveMergeKeys(nil) // must not panic
}

// TestResolveAlias_Cycle confirms that an alias whose target is itself
// terminates rather than recursing forever. yaml.v3 doesn't construct such
// trees by default, so this exercise is synthetic.
func TestResolveAlias_Cycle(t *testing.T) {
	a := &yaml.Node{Kind: yaml.AliasNode}
	a.Alias = a
	if got := resolveAlias(a); got != nil {
		t.Errorf("self-aliasing chain must terminate at nil, got %v", got)
	}
}

// TestResolveMergeKeys_CyclicAnchorTerminates pins the cycle break for a
// self-referential merge anchor (regression from a fuzz-discovered hang).
// `&a {<<: *a, k: v}` would otherwise recurse forever into the same mapping.
func TestResolveMergeKeys_CyclicAnchorTerminates(t *testing.T) {
	src := []byte("&self\n<<: *self\nk: v\n")
	done := make(chan struct{})
	go func() {
		_, _ = Compare(src, src, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Compare on self-referential merge hung > 2s")
	}
}

// TestResolveMergeKeys_SequenceMerge verifies YAML 1.1 sequence merge keys
// (`<<: [*a, *b]`), where earlier mappings in the sequence take precedence over
// later ones and explicit keys take precedence over merged keys.
func TestResolveMergeKeys_SequenceMerge(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want *OrderedMap
	}{
		{
			name: "multiple_mappings_precedence",
			yaml: `
a: &a
  x: 1
  shared: from_a
b: &b
  y: 2
  shared: from_b
host:
  <<: [*a, *b]
  z: 3
`,
			want: &OrderedMap{
				Keys: []string{"a", "b", "host"},
				Values: map[string]any{
					"a": &OrderedMap{Keys: []string{"x", "shared"}, Values: map[string]any{"x": 1, "shared": "from_a"}},
					"b": &OrderedMap{Keys: []string{"y", "shared"}, Values: map[string]any{"y": 2, "shared": "from_b"}},
					"host": &OrderedMap{
						Keys:   []string{"x", "shared", "y", "z"},
						Values: map[string]any{"x": 1, "shared": "from_a", "y": 2, "z": 3},
					},
				},
			},
		},
		{
			name: "explicit_key_overrides_sequence_merge_without_duplicates",
			yaml: `
a: &a
  x: 1
b: &b
  y: 2
host:
  <<: [*a, *b]
  x: 99
`,
			want: &OrderedMap{
				Keys: []string{"a", "b", "host"},
				Values: map[string]any{
					"a": &OrderedMap{Keys: []string{"x"}, Values: map[string]any{"x": 1}},
					"b": &OrderedMap{Keys: []string{"y"}, Values: map[string]any{"y": 2}},
					"host": &OrderedMap{
						Keys:   []string{"y", "x"},
						Values: map[string]any{"y": 2, "x": 99},
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolved := decodeOne(t, tc.yaml)
			resolveMergeKeys(resolved)

			got := nodeToInterface(resolved)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("nodeToInterface mismatch after resolveMergeKeys\n--- got ---\n%#v\n--- want ---\n%#v", got, tc.want)
			}
		})
	}
}

// TestResolveMergeKeys_CyclicSequenceMergeTerminates ensures a cyclic sequence
// merge (`&self {<<: [*self], k: v}`) terminates without hanging.
func TestResolveMergeKeys_CyclicSequenceMergeTerminates(t *testing.T) {
	src := []byte("&self\n<<: [*self]\nk: v\n")
	done := make(chan struct{})
	go func() {
		_, _ = Compare(src, src, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Compare on cyclic sequence merge hung > 2s")
	}
}

// TestMergeSourceNode_SequenceEdgeCases verifies sequence merges skip broken
// cyclic aliases (nil target) and non-mapping containers (nested sequences),
// and mutual cycles do not leak unresolved "<<" entries into merged mappings.
func TestMergeSourceNode_SequenceEdgeCases(t *testing.T) {
	t.Run("nil_alias_and_nested_sequence_skipped", func(t *testing.T) {
		selfAlias := &yaml.Node{Kind: yaml.AliasNode}
		selfAlias.Alias = selfAlias
		nestedSeq := &yaml.Node{
			Kind: yaml.SequenceNode,
			Tag:  "!!seq",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "badkey"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "badval"},
			},
		}
		validMap := &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "ok"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "yes"},
			},
		}
		host := &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
				{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{selfAlias, nestedSeq, validMap}},
			},
		}
		resolveMergeKeys(host)
		got := nodeToInterface(host)
		want := &OrderedMap{Keys: []string{"ok"}, Values: map[string]any{"ok": "yes"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("mutual_cycle_does_not_leak_merge_key", func(t *testing.T) {
		a := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		b := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		a.Content = []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
			{Kind: yaml.AliasNode, Alias: b},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "ka"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "1"},
		}
		b.Content = []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<<"},
			{Kind: yaml.AliasNode, Alias: a},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "kb"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "2"},
		}
		resolveMergeKeys(a)
		for i := 0; i+1 < len(b.Content); i += 2 {
			if b.Content[i].Value == "<<" {
				t.Errorf("mutual cycle leaked raw '<<' into b: %+v", b.Content)
			}
		}
	})
}

// decodeOne parses a single-document YAML string into its DocumentNode,
// without running resolveMergeKeys.
func decodeOne(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var n yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader([]byte(src))).Decode(&n); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	return &n
}
