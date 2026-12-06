package diffyml

import (
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Test helpers supplying default alias budgets for white-box rename tests.
func testSerializeDoc(node *yaml.Node) []byte {
	return serializeDocument(node, newAliasBudget([]*yaml.Node{node}))
}

func testBuildRenamePairs(from, to []*yaml.Node, k8sFrom, k8sTo []int) []renamePair {
	return buildRenamePairs(from, to, k8sFrom, k8sTo, newAliasBudget(from, to))
}

func testDetectRenames(from, to []*yaml.Node, unmatchedFrom, unmatchedTo []int, opts *Options) (map[int]int, []int, []int) {
	return detectRenames(from, to, unmatchedFrom, unmatchedTo, opts, newAliasBudget(from, to))
}

// Task 1.1: Document serialization tests

func TestSerializeDocument_MappingNode(t *testing.T) {
	doc := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: my-config\n  namespace: default\n")

	data := testSerializeDoc(doc)

	result := string(data)

	// Verify key order is preserved
	apiIdx := strings.Index(result, "apiVersion")
	kindIdx := strings.Index(result, "kind")
	metaIdx := strings.Index(result, "metadata")
	if apiIdx >= kindIdx || kindIdx >= metaIdx {
		t.Errorf("expected key order apiVersion < kind < metadata, got positions %d, %d, %d",
			apiIdx, kindIdx, metaIdx)
	}

	// Verify values present
	if !strings.Contains(result, "my-config") {
		t.Error("expected 'my-config' in output")
	}
	if !strings.Contains(result, "default") {
		t.Error("expected 'default' in output")
	}
}

func TestSerializeDocument_Scalars(t *testing.T) {
	doc := nodeFromYAML(t, "str: hello\nnum: 42\nfloat: 3.14\nflag: true\nempty: null\n")

	data := testSerializeDoc(doc)

	result := string(data)
	if !strings.Contains(result, "hello") {
		t.Error("expected string value")
	}
	if !strings.Contains(result, "42") {
		t.Error("expected int value")
	}
	if !strings.Contains(result, "3.14") {
		t.Error("expected float value")
	}
	if !strings.Contains(result, "true") {
		t.Error("expected bool value")
	}
}

func TestSerializeDocument_NestedSequence(t *testing.T) {
	doc := nodeFromYAML(t, "items:\n  - name: item-a\n  - name: item-b\n")

	data := testSerializeDoc(doc)

	result := string(data)
	if !strings.Contains(result, "item-a") || !strings.Contains(result, "item-b") {
		t.Errorf("expected both items in output, got:\n%s", result)
	}
}

func TestSerializeDocument_NilAndEmptyDocument(t *testing.T) {
	if got := testSerializeDoc(nil); got != nil {
		t.Errorf("expected nil for nil node, got %q", got)
	}
	if got := testSerializeDoc(&yaml.Node{Kind: yaml.DocumentNode}); got != nil {
		t.Errorf("expected nil for empty DocumentNode, got %q", got)
	}
}

func TestSerializeDocument_AliasedAndCyclic(t *testing.T) {
	// Non-cyclic alias expands so it matches inline YAML.
	aliased := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-a\ndefs: &d\n  k1: v1\n  k2: v2\ndata: *d\n")
	data := testSerializeDoc(aliased)
	if !strings.Contains(string(data), "k1: v1") || !strings.Contains(string(data), "k2: v2") {
		t.Errorf("expected aliased data to be expanded, got:\n%s", data)
	}

	// Cyclic anchor must terminate safely without hanging or panicking.
	cyclic := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-cyclic\ndata: &self\n  k1: v1\n  loop: *self\n")
	cyclicData := testSerializeDoc(cyclic)
	if !strings.Contains(string(cyclicData), "cm-cyclic") || !strings.Contains(string(cyclicData), "k1: v1") {
		t.Errorf("expected cyclic K8s doc to serialize safely, got:\n%s", cyclicData)
	}
}

// Task 1.2: Similarity index tests

func TestSimilarityIndex_IdenticalDocs(t *testing.T) {
	data := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test\n")
	idx1 := newSimilarityIndex(data)
	idx2 := newSimilarityIndex(data)

	score := idx1.score(idx2)
	if score != 100 {
		t.Errorf("expected score 100 for identical docs, got %d", score)
	}
}

func TestSimilarityIndex_CompletelyDifferent(t *testing.T) {
	data1 := []byte("aaa bbb ccc\nddd eee fff\n")
	data2 := []byte("xxx yyy zzz\nwww vvv uuu\n")
	idx1 := newSimilarityIndex(data1)
	idx2 := newSimilarityIndex(data2)

	score := idx1.score(idx2)
	if score != 0 {
		t.Errorf("expected score 0 for completely different docs, got %d", score)
	}
}

func TestSimilarityIndex_PartialMatch(t *testing.T) {
	data1 := []byte("line1\nline2\nline3\nline4\n")
	data2 := []byte("line1\nline2\nlineX\nlineY\n")
	idx1 := newSimilarityIndex(data1)
	idx2 := newSimilarityIndex(data2)

	score := idx1.score(idx2)
	if score <= 0 || score >= 100 {
		t.Errorf("expected score between 0 and 100, got %d", score)
	}
	// 2 out of 4 lines match = 50%
	if score != 50 {
		t.Errorf("expected score 50, got %d", score)
	}
}

func TestSimilarityIndex_EmptyDocs(t *testing.T) {
	idx1 := newSimilarityIndex([]byte(""))
	idx2 := newSimilarityIndex([]byte(""))

	score := idx1.score(idx2)
	if score != 0 {
		t.Errorf("expected score 0 for empty docs, got %d", score)
	}
}

// Task 1.3: Rename detection orchestrator tests

func mkScalarNode(val string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val}
}

func mkMappingNode(kv ...[2]string) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, p := range kv {
		m.Content = append(m.Content, mkScalarNode(p[0]), mkScalarNode(p[1]))
	}
	return m
}

func mkMinK8sDocNode(name string) *yaml.Node {
	meta := mkMappingNode([2]string{"name", name})
	return &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			mkScalarNode("apiVersion"), mkScalarNode("v1"),
			mkScalarNode("kind"), mkScalarNode("ConfigMap"),
			mkScalarNode("metadata"), meta,
		},
	}
}

func mkK8sConfigMapNode(name string, dataKeys []string) *yaml.Node {
	doc := mkMinK8sDocNode(name)

	dataMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, k := range dataKeys {
		dataMap.Content = append(dataMap.Content, mkScalarNode(k), mkScalarNode("value"))
	}

	doc.Content = append(doc.Content, mkScalarNode("data"), dataMap)
	return doc
}

func TestDetectRenames_BasicMatch(t *testing.T) {
	fromDoc := mkK8sConfigMapNode("app-config-abc123", []string{"key1"})
	toDoc := mkK8sConfigMapNode("app-config-def456", []string{"key1"})

	from := []*yaml.Node{fromDoc}
	to := []*yaml.Node{toDoc}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matched))
	}
	if matched[0] != 0 {
		t.Errorf("expected from[0]→to[0], got from[0]→to[%d]", matched[0])
	}
	if len(remainFrom) != 0 {
		t.Errorf("expected 0 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 0 {
		t.Errorf("expected 0 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_GreedyMatching(t *testing.T) {
	// from[0] has data keys a,b,c
	// from[1] has data keys a,b,d
	// to[0] has data keys a,b,d → most similar to from[1] (87%) and from[0] (75%)
	// to[1] has data keys x,y,z → dissimilar to both (below threshold)
	// Greedy: from[1]→to[0] wins (87% > 75%), from[0] stays unmatched
	from := []*yaml.Node{
		mkK8sConfigMapNode("from-0", []string{"a", "b", "c"}),
		mkK8sConfigMapNode("from-1", []string{"a", "b", "d"}),
	}
	to := []*yaml.Node{
		mkK8sConfigMapNode("to-0", []string{"a", "b", "d"}),
		mkK8sConfigMapNode("to-1", []string{"x", "y", "z"}),
	}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0, 1}, []int{0, 1}, opts)

	// from[1]→to[0] should be the greedy winner
	if toIdx, ok := matched[1]; !ok || toIdx != 0 {
		t.Errorf("expected from[1]→to[0] (greedy), got matched[1]=%v ok=%v", toIdx, ok)
	}
	// from[0] should NOT be matched (to[0] taken, to[1] below threshold)
	if _, ok := matched[0]; ok {
		t.Error("expected from[0] to NOT be matched")
	}
	if len(remainFrom) != 1 || remainFrom[0] != 0 {
		t.Errorf("expected remainFrom=[0], got %v", remainFrom)
	}
	if len(remainTo) != 1 || remainTo[0] != 1 {
		t.Errorf("expected remainTo=[1], got %v", remainTo)
	}
}

func TestDetectRenames_BelowThreshold(t *testing.T) {
	// Documents with mostly different content should not match
	from := []*yaml.Node{mkK8sConfigMapNode("from-config", []string{
		"key1", "key2", "key3", "key4", "key5", "key6", "key7", "key8",
	})}
	to := []*yaml.Node{mkK8sConfigMapNode("to-config", []string{
		"x1", "x2", "x3", "x4", "x5", "x6", "x7", "x8",
	})}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches for dissimilar docs, got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 1 {
		t.Errorf("expected 1 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_ExceedsLimit(t *testing.T) {
	// 51 documents exceeds rename limit of 50
	from := make([]*yaml.Node, 51)
	to := make([]*yaml.Node, 51)
	unmatchedFrom := make([]int, 51)
	unmatchedTo := make([]int, 51)
	for i := 0; i < 51; i++ {
		from[i] = mkMinK8sDocNode(fmt.Sprintf("from-%d", i))
		to[i] = mkMinK8sDocNode(fmt.Sprintf("to-%d", i))
		unmatchedFrom[i] = i
		unmatchedTo[i] = i
	}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, unmatchedFrom, unmatchedTo, opts)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches when exceeding limit, got %d", len(matched))
	}
	if len(remainFrom) != 51 {
		t.Errorf("expected 51 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 51 {
		t.Errorf("expected 51 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_Disabled(t *testing.T) {
	from := []*yaml.Node{mkK8sConfigMapNode("a", nil)}
	to := []*yaml.Node{mkK8sConfigMapNode("b", nil)}

	opts := &Options{DetectRenames: false}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches when disabled, got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 1 {
		t.Errorf("expected 1 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_EmptyUnmatched(t *testing.T) {
	from := []*yaml.Node{mkK8sConfigMapNode("a", nil)}
	to := []*yaml.Node{mkK8sConfigMapNode("b", nil)}
	opts := &Options{DetectRenames: true}

	// Empty from side
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{}, []int{0}, opts)
	if len(matched) != 0 {
		t.Errorf("expected 0 matches with empty from, got %d", len(matched))
	}
	if len(remainFrom) != 0 {
		t.Errorf("expected 0 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 1 {
		t.Errorf("expected 1 remaining to, got %d", len(remainTo))
	}

	// Empty to side
	matched, remainFrom, remainTo = testDetectRenames(from, to, []int{0}, []int{}, opts)
	if len(matched) != 0 {
		t.Errorf("expected 0 matches with empty to, got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 0 {
		t.Errorf("expected 0 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_NonK8sFiltered(t *testing.T) {
	k8sDoc := mkK8sConfigMapNode("my-config", []string{"key1"})
	nonK8sDoc := mkMappingNode([2]string{"someKey", "someValue"})

	// Index 0 = non-K8s, Index 1 = K8s
	from := []*yaml.Node{nonK8sDoc, k8sDoc}
	to := []*yaml.Node{nonK8sDoc, k8sDoc}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0, 1}, []int{0, 1}, opts)

	// K8s docs (index 1) should match each other
	if len(matched) != 1 {
		t.Fatalf("expected 1 match (K8s doc), got %d", len(matched))
	}
	if matched[1] != 1 {
		t.Errorf("expected from[1]→to[1], got from[1]→to[%d]", matched[1])
	}

	// Non-K8s doc (index 0) should be in remaining
	foundNonK8sFrom := false
	for _, idx := range remainFrom {
		if idx == 0 {
			foundNonK8sFrom = true
		}
	}
	if !foundNonK8sFrom {
		t.Errorf("expected non-K8s doc (index 0) in remainingFrom, got %v", remainFrom)
	}

	foundNonK8sTo := false
	for _, idx := range remainTo {
		if idx == 0 {
			foundNonK8sTo = true
		}
	}
	if !foundNonK8sTo {
		t.Errorf("expected non-K8s doc (index 0) in remainingTo, got %v", remainTo)
	}
}

func TestValueToYAMLNode_MapStringInterface(t *testing.T) {
	doc := map[string]any{
		"beta":  "two",
		"alpha": "one",
	}
	data, err := yaml.Marshal(valueToYAMLNode(doc))
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	result := string(data)
	// Keys should be sorted alphabetically
	alphaIdx := strings.Index(result, "alpha")
	betaIdx := strings.Index(result, "beta")
	if alphaIdx >= betaIdx {
		t.Errorf("expected sorted key order alpha < beta, got positions %d, %d", alphaIdx, betaIdx)
	}
}

func TestValueToYAMLNode_UnknownType(t *testing.T) {
	// Pass a type not in the switch (e.g., struct) — should fall through to Encode
	type custom struct{ X int }
	data, err := yaml.Marshal(valueToYAMLNode(custom{X: 42}))
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	result := string(data)
	if !strings.Contains(result, "42") {
		t.Errorf("expected encoded output containing 42, got: %s", result)
	}
}

func TestSimilarityIndex_AsymmetricLineCounts(t *testing.T) {
	// self has fewer lines than other → exercises other.numLines > maxLines branch
	data1 := []byte("line1\n")
	data2 := []byte("line1\nline2\nline3\n")
	idx1 := newSimilarityIndex(data1)
	idx2 := newSimilarityIndex(data2)

	score := idx1.score(idx2)
	// 1 matching out of max(1,3) = 3 → 33%
	if score != 33 {
		t.Errorf("expected score 33, got %d", score)
	}
}

func TestSimilarityIndex_DuplicateLines(t *testing.T) {
	// self has 1 occurrence but other has 2 → exercises selfCount < count branch
	data1 := []byte("aaa\nbbb\n")
	data2 := []byte("aaa\naaa\nbbb\n")
	idx1 := newSimilarityIndex(data1)
	idx2 := newSimilarityIndex(data2)

	score := idx1.score(idx2)
	// matching: min(1,2)=1 for "aaa" + min(1,1)=1 for "bbb" = 2
	// max lines = 3 → 2*100/3 = 66
	if score != 66 {
		t.Errorf("expected score 66, got %d", score)
	}
}

func TestDetectRenames_SizeRatioRejection(t *testing.T) {
	// Create two K8s docs with very different sizes so size ratio < 60%
	smallDoc := mkK8sConfigMapNode("small", []string{"a"})
	largeDoc := mkK8sConfigMapNode("large", []string{
		"a", "b", "c", "d", "e", "f", "g", "h", "i", "j",
		"k", "l", "m", "n", "o", "p", "q", "r", "s", "t",
	})

	from := []*yaml.Node{smallDoc}
	to := []*yaml.Node{largeDoc}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches due to size ratio rejection, got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 1 {
		t.Errorf("expected 1 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_SortTiebreaker(t *testing.T) {
	// All pairs have the same high score, so tiebreaker (ascending fromIdx, toIdx) decides.
	from := []*yaml.Node{
		mkK8sConfigMapNode("from-0", []string{"shared1", "shared2", "shared3"}),
		mkK8sConfigMapNode("from-1", []string{"shared1", "shared2", "shared3"}),
	}
	to := []*yaml.Node{
		mkK8sConfigMapNode("to-0", []string{"shared1", "shared2", "shared3"}),
		mkK8sConfigMapNode("to-1", []string{"shared1", "shared2", "shared3"}),
	}

	opts := &Options{DetectRenames: true}
	matched, _, _ := testDetectRenames(from, to, []int{0, 1}, []int{0, 1}, opts)

	// With tiebreaker: from[0]→to[0] is assigned first, then from[1]→to[1]
	if len(matched) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matched))
	}
	if matched[0] != 0 {
		t.Errorf("expected from[0]→to[0], got from[0]→to[%d]", matched[0])
	}
	if matched[1] != 1 {
		t.Errorf("expected from[1]→to[1], got from[1]→to[%d]", matched[1])
	}
}

func TestNewSimilarityIndex_NoTrailingNewline(t *testing.T) {
	// Data without trailing newline — last line must still be hashed
	withNewline := newSimilarityIndex([]byte("line1\nline2\n"))
	withoutNewline := newSimilarityIndex([]byte("line1\nline2"))

	if withNewline.numLines != withoutNewline.numLines {
		t.Errorf("expected same line count, got %d vs %d", withNewline.numLines, withoutNewline.numLines)
	}
	if withNewline.score(withoutNewline) != 100 {
		t.Errorf("expected score 100, got %d", withNewline.score(withoutNewline))
	}
}

func TestDetectRenames_ExactlyAtLimit(t *testing.T) {
	// Exactly 50 documents should be allowed (limit is >50, not >=50)
	from := make([]*yaml.Node, 50)
	to := make([]*yaml.Node, 50)
	unmatchedFrom := make([]int, 50)
	unmatchedTo := make([]int, 50)
	for i := 0; i < 50; i++ {
		from[i] = mkMinK8sDocNode(fmt.Sprintf("config-%d", i))
		to[i] = mkMinK8sDocNode(fmt.Sprintf("config-%d", i))
		unmatchedFrom[i] = i
		unmatchedTo[i] = i
	}

	opts := &Options{DetectRenames: true}
	matched, _, _ := testDetectRenames(from, to, unmatchedFrom, unmatchedTo, opts)

	// With 50 identical docs, all should be matched
	if len(matched) != 50 {
		t.Errorf("expected 50 matches at limit, got %d", len(matched))
	}
}

func TestDetectRenames_AsymmetricLimitFromSmall(t *testing.T) {
	// k8sFrom=1, k8sTo=51 — max is 51, exceeds limit
	from := make([]*yaml.Node, 1)
	to := make([]*yaml.Node, 51)
	from[0] = mkMinK8sDocNode("from-0")
	for i := 0; i < 51; i++ {
		to[i] = mkMinK8sDocNode(fmt.Sprintf("to-%d", i))
	}

	unmatchedTo := make([]int, 51)
	for i := 0; i < 51; i++ {
		unmatchedTo[i] = i
	}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, unmatchedTo, opts)

	// Should be skipped because max(1, 51) > 50
	if len(matched) != 0 {
		t.Errorf("expected 0 matches when to-side exceeds limit, got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 51 {
		t.Errorf("expected 51 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_ScoreExactlyAtThreshold(t *testing.T) {
	// Build two K8s docs with controlled content. Each has:
	// apiVersion: v1          (match)
	// kind: ConfigMap         (match)
	// metadata:               (match)
	//   name: xxx             (differ)
	//   namespace: yyy        (differ)
	// That's 5 non-empty lines, 3 matching → score = 60%
	mkDoc := func(name, ns string) *yaml.Node {
		meta := mkMappingNode([2]string{"name", name}, [2]string{"namespace", ns})
		return &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				mkScalarNode("apiVersion"), mkScalarNode("v1"),
				mkScalarNode("kind"), mkScalarNode("ConfigMap"),
				mkScalarNode("metadata"), meta,
			},
		}
	}

	from := []*yaml.Node{mkDoc("aaa-from", "ns-from")}
	to := []*yaml.Node{mkDoc("bbb-to", "ns-to")}

	// Verify the score is indeed 60
	fromData := testSerializeDoc(from[0])
	toData := testSerializeDoc(to[0])
	fromIdx := newSimilarityIndex(fromData)
	toIdx := newSimilarityIndex(toData)
	actualScore := fromIdx.score(toIdx)
	if actualScore != 60 {
		t.Fatalf("precondition: expected score 60, got %d (from lines=%d, to lines=%d)\nfrom:\n%s\nto:\n%s",
			actualScore, fromIdx.numLines, toIdx.numLines, string(fromData), string(toData))
	}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	// Score 60 == threshold → should match (>= 60, not > 60)
	if len(matched) != 1 {
		t.Errorf("expected 1 match at score exactly 60%%, got %d", len(matched))
	}
	if len(remainFrom) != 0 {
		t.Errorf("expected 0 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 0 {
		t.Errorf("expected 0 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_SizeRatioSwapOrder(t *testing.T) {
	// Ensure size ratio check works correctly when from is larger than to
	largeDoc := mkK8sConfigMapNode("large", []string{
		"a", "b", "c", "d", "e", "f", "g", "h", "i", "j",
		"k", "l", "m", "n", "o", "p", "q", "r", "s", "t",
	})
	smallDoc := mkK8sConfigMapNode("small", []string{"a"})

	// from=large, to=small (opposite order from SizeRatioRejection test)
	from := []*yaml.Node{largeDoc}
	to := []*yaml.Node{smallDoc}

	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches due to size ratio rejection (from larger), got %d", len(matched))
	}
	if len(remainFrom) != 1 {
		t.Errorf("expected 1 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 1 {
		t.Errorf("expected 1 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_SizeRatioBypassGuard(t *testing.T) {
	// Targets mutations that disable the size-ratio early rejection.
	smallDoc := mkK8sConfigMapNode("small-cfg", []string{"k1", "k2", "k3", "k4", "k5"})

	// Large doc: same shared keys + extra entries with very long values
	largeDoc := mkMinK8sDocNode("large-cfg")
	dataMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, k := range []string{"k1", "k2", "k3", "k4", "k5"} {
		dataMap.Content = append(dataMap.Content, mkScalarNode(k), mkScalarNode("value"))
	}
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("long%d", i)
		dataMap.Content = append(dataMap.Content, mkScalarNode(key), mkScalarNode(strings.Repeat("x", 300)))
	}
	largeDoc.Content = append(largeDoc.Content, mkScalarNode("data"), dataMap)

	// Verify preconditions: size ratio < 60% but similarity >= 60%
	fromData := testSerializeDoc(smallDoc)
	toData := testSerializeDoc(largeDoc)
	fromIdx := newSimilarityIndex(fromData)
	toIdx := newSimilarityIndex(toData)

	sizeRatio := min(len(fromData), len(toData)) * 100 / max(len(fromData), len(toData))
	similarity := fromIdx.score(toIdx)

	if sizeRatio >= renameScoreThreshold {
		t.Fatalf("precondition failed: size ratio %d%% >= threshold %d%%, need < threshold",
			sizeRatio, renameScoreThreshold)
	}
	if similarity < renameScoreThreshold {
		t.Fatalf("precondition failed: similarity %d%% < threshold %d%%, need >= threshold",
			similarity, renameScoreThreshold)
	}

	from := []*yaml.Node{smallDoc}
	to := []*yaml.Node{largeDoc}
	opts := &Options{DetectRenames: true}
	matched, _, _ := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	// Size-ratio check should reject this pair despite high similarity
	if len(matched) != 0 {
		t.Errorf("expected 0 matches (size-ratio rejection), got %d; "+
			"size ratio=%d%%, similarity=%d%%", len(matched), sizeRatio, similarity)
	}
}

func TestDetectRenames_SortTiebreaker_LargeInput(t *testing.T) {
	n := 5
	from := make([]*yaml.Node, n)
	to := make([]*yaml.Node, n)
	unmatchedFrom := make([]int, n)
	unmatchedTo := make([]int, n)

	sharedKeys := []string{"shared1", "shared2", "shared3", "shared4", "shared5"}
	for i := 0; i < n; i++ {
		from[i] = mkK8sConfigMapNode(fmt.Sprintf("from-%d", i), sharedKeys)
		to[i] = mkK8sConfigMapNode(fmt.Sprintf("to-%d", i), sharedKeys)
		unmatchedFrom[i] = i
		unmatchedTo[i] = i
	}

	opts := &Options{DetectRenames: true}
	matched, _, _ := testDetectRenames(from, to, unmatchedFrom, unmatchedTo, opts)

	if len(matched) != n {
		t.Fatalf("expected %d matches, got %d", n, len(matched))
	}
	// With ascending fromIdx/toIdx tiebreaker: from[i]→to[i]
	for i := 0; i < n; i++ {
		if matched[i] != i {
			t.Errorf("expected from[%d]→to[%d], got from[%d]→to[%d]", i, i, i, matched[i])
		}
	}
}

func TestNewSimilarityIndex_WhitespaceOnlyLinesSkipped(t *testing.T) {
	cases := map[string]string{
		"spaces only":      "   ",
		"tabs only":        "\t\t",
		"carriage returns": "\r\r",
		"mixed whitespace": " \t\r",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			idx := newSimilarityIndex([]byte(in))
			if idx.numLines != 0 {
				t.Errorf("whitespace-only line %q: numLines=%d, want 0", in, idx.numLines)
			}
		})
	}
}

func TestNewSimilarityIndex_BlankLineBeforeContent(t *testing.T) {
	idx := newSimilarityIndex([]byte("   \nfoo\nbar"))
	if idx.numLines != 2 {
		t.Errorf("expected 2 content lines after a leading blank line, got %d", idx.numLines)
	}
}

func TestDetectRenames_SizeRatioSkipThenMatch(t *testing.T) {
	from := []*yaml.Node{mkK8sConfigMapNode("cfg-a", []string{"k1"})}
	to := []*yaml.Node{
		mkK8sConfigMapNode("cfg-huge", []string{
			"a", "b", "c", "d", "e", "f", "g", "h", "i", "j",
			"k", "l", "m", "n", "o", "p", "q", "r", "s", "t",
		}),
		mkK8sConfigMapNode("cfg-a", []string{"k1"}),
	}

	opts := &Options{DetectRenames: true}
	matched, _, _ := testDetectRenames(from, to, []int{0}, []int{0, 1}, opts)

	if toIdx, ok := matched[0]; !ok || toIdx != 1 {
		t.Errorf("expected from[0]→to[1] (to[0] skipped by size ratio), got matched[0]=%v ok=%v", toIdx, ok)
	}
}

func TestDetectRenames_DisabledReturnsNonNilMap(t *testing.T) {
	from := []*yaml.Node{mkK8sConfigMapNode("a", nil)}
	to := []*yaml.Node{mkK8sConfigMapNode("b", nil)}

	opts := &Options{DetectRenames: false}
	matched, _, _ := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if matched == nil {
		t.Error("expected a non-nil (initialized) match map on the early-return path, got nil")
	}
}

func TestDetectRenames_EmptyFromPreservesToOrder(t *testing.T) {
	nonK8s := mkMappingNode([2]string{"someKey", "someValue"})
	to := []*yaml.Node{mkK8sConfigMapNode("k8s-cfg", []string{"k1"}), nonK8s} // index 0 = K8s, 1 = non-K8s

	opts := &Options{DetectRenames: true}
	_, _, remainTo := testDetectRenames([]*yaml.Node{}, to, []int{}, []int{0, 1}, opts)

	if len(remainTo) != 2 || remainTo[0] != 0 || remainTo[1] != 1 {
		t.Errorf("expected remainingTo to preserve input order [0 1], got %v", remainTo)
	}
}

func TestDetectRenames_EmptyToPreservesFromOrder(t *testing.T) {
	nonK8s := mkMappingNode([2]string{"someKey", "someValue"})
	from := []*yaml.Node{mkK8sConfigMapNode("k8s-cfg", []string{"k1"}), nonK8s} // index 0 = K8s, 1 = non-K8s

	opts := &Options{DetectRenames: true}
	_, remainFrom, _ := testDetectRenames(from, []*yaml.Node{}, []int{0, 1}, []int{}, opts)

	if len(remainFrom) != 2 || remainFrom[0] != 0 || remainFrom[1] != 1 {
		t.Errorf("expected remainingFrom to preserve input order [0 1], got %v", remainFrom)
	}
}

func TestNewSimilarityIndex_LeadingNewline(t *testing.T) {
	withLeading := newSimilarityIndex([]byte("\nfoo\n"))
	plain := newSimilarityIndex([]byte("foo\n"))
	if got := withLeading.score(plain); got != 100 {
		t.Errorf("leading-newline line must hash identically to a plain line: score=%d, want 100", got)
	}
}

func TestBuildRenamePairs_ScoreJustBelowThreshold(t *testing.T) {
	a := mkMappingNode()
	b := mkMappingNode()
	for i := 0; i < 13; i++ { // shared lines
		k := fmt.Sprintf("shared%02d", i)
		a.Content = append(a.Content, mkScalarNode(k), mkScalarNode("v"))
		b.Content = append(b.Content, mkScalarNode(k), mkScalarNode("v"))
	}
	for i := 0; i < 9; i++ { // unique lines per side
		ka, kb := fmt.Sprintf("aonly%02d", i), fmt.Sprintf("bonly%02d", i)
		a.Content = append(a.Content, mkScalarNode(ka), mkScalarNode("v"))
		b.Content = append(b.Content, mkScalarNode(kb), mkScalarNode("v"))
	}

	aData, bData := testSerializeDoc(a), testSerializeDoc(b)
	score := newSimilarityIndex(aData).score(newSimilarityIndex(bData))
	if score != renameScoreThreshold-1 {
		t.Fatalf("precondition: score=%d, want %d (threshold-1)", score, renameScoreThreshold-1)
	}
	if ratio := min(len(aData), len(bData)) * 100 / max(len(aData), len(bData)); ratio < renameScoreThreshold {
		t.Fatalf("precondition: size ratio=%d must be >= threshold so the size guard stays neutral", ratio)
	}

	pairs := testBuildRenamePairs([]*yaml.Node{a}, []*yaml.Node{b}, []int{0}, []int{0})
	if len(pairs) != 0 {
		t.Errorf("score %d is below threshold %d; expected no pair, got %d", score, renameScoreThreshold, len(pairs))
	}
}

func TestBuildRenamePairs_SizeRatioMultiplierLower(t *testing.T) {
	small := mkMappingNode([2]string{"s0", "v"}, [2]string{"s1", "v"}, [2]string{"s2", "v"})
	large := mkMappingNode([2]string{"s0", "v"}, [2]string{"s1", "v"}, [2]string{"s2", "v"},
		[2]string{"p", strings.Repeat("x", 8)})

	sData, lData := testSerializeDoc(small), testSerializeDoc(large)
	minLen, maxLen := min(len(sData), len(lData)), max(len(sData), len(lData))
	if minLen*100/maxLen != renameScoreThreshold || minLen*99/maxLen != renameScoreThreshold-1 {
		t.Fatalf("precondition: want ratio*100=%d and ratio*99=%d, got *100=%d *99=%d",
			renameScoreThreshold, renameScoreThreshold-1, minLen*100/maxLen, minLen*99/maxLen)
	}
	if sim := newSimilarityIndex(sData).score(newSimilarityIndex(lData)); sim < renameScoreThreshold {
		t.Fatalf("precondition: similarity %d must be >= threshold so a pair forms when the guard passes", sim)
	}

	pairs := testBuildRenamePairs([]*yaml.Node{small}, []*yaml.Node{large}, []int{0}, []int{0})
	if len(pairs) != 1 {
		t.Errorf("byte ratio 60 passes the size guard (60 < 60 is false); expected 1 pair, got %d", len(pairs))
	}
}

func TestBuildRenamePairs_SizeRatioMultiplierHigher(t *testing.T) {
	small := mkMappingNode([2]string{"s0", "v"}, [2]string{"s1", "v"}, [2]string{"s2", "v"},
		[2]string{"f", "yyy"})
	large := mkMappingNode([2]string{"s0", "v"}, [2]string{"s1", "v"}, [2]string{"s2", "v"},
		[2]string{"f", "yyy"}, [2]string{"p", strings.Repeat("x", 13)})

	sData, lData := testSerializeDoc(small), testSerializeDoc(large)
	minLen, maxLen := min(len(sData), len(lData)), max(len(sData), len(lData))
	if minLen*100/maxLen != renameScoreThreshold-1 || minLen*101/maxLen < renameScoreThreshold {
		t.Fatalf("precondition: want ratio*100=%d and ratio*101>=%d, got *100=%d *101=%d",
			renameScoreThreshold-1, renameScoreThreshold, minLen*100/maxLen, minLen*101/maxLen)
	}
	if sim := newSimilarityIndex(sData).score(newSimilarityIndex(lData)); sim < renameScoreThreshold {
		t.Fatalf("precondition: similarity %d must be >= threshold so a pair would form if the guard passed", sim)
	}

	pairs := testBuildRenamePairs([]*yaml.Node{small}, []*yaml.Node{large}, []int{0}, []int{0})
	if len(pairs) != 0 {
		t.Errorf("byte ratio 59 fails the size guard (59 < 60 is true); expected no pair, got %d", len(pairs))
	}
}

func TestDetectRenames_SizeRatioBoundaryExact(t *testing.T) {
	smallDoc := mkMinK8sDocNode("cfg-small")
	smallData := mkMappingNode([2]string{"key1", "val"})
	smallDoc.Content = append(smallDoc.Content, mkScalarNode("data"), smallData)

	smallBytes := testSerializeDoc(smallDoc)
	smallLen := len(smallBytes)
	targetMaxLen := smallLen * 100 / 60

	largeDoc := mkMinK8sDocNode("cfg-large")
	padNode := mkScalarNode("")
	largeData := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			mkScalarNode("key1"), mkScalarNode("val"),
			mkScalarNode("pad"), padNode,
		},
	}
	largeDoc.Content = append(largeDoc.Content, mkScalarNode("data"), largeData)

	// Binary search for the right padding length
	lo, hi := 0, 1000
	for lo < hi {
		mid := (lo + hi) / 2
		padNode.Value = strings.Repeat("x", mid)
		largeBytes := testSerializeDoc(largeDoc)
		if len(largeBytes) < targetMaxLen {
			lo = mid + 1
		} else {
			hi = mid
		}
	}

	// Fine-tune: try values around lo to find exact ratio=60
	found := false
	for delta := -2; delta <= 2; delta++ {
		padLen := lo + delta
		if padLen < 0 {
			continue
		}
		padNode.Value = strings.Repeat("x", padLen)
		largeBytes := testSerializeDoc(largeDoc)
		ratio := smallLen * 100 / len(largeBytes)
		if ratio == renameScoreThreshold {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("could not construct docs with byte-size ratio exactly %d%%; smallLen=%d, targetMaxLen=%d",
			renameScoreThreshold, smallLen, targetMaxLen)
	}

	// Verify preconditions
	largeBytes := testSerializeDoc(largeDoc)
	minLen := min(smallLen, len(largeBytes))
	maxLen := max(smallLen, len(largeBytes))
	sizeRatio := minLen * 100 / maxLen
	if sizeRatio != renameScoreThreshold {
		t.Fatalf("precondition: size ratio = %d%%, want exactly %d%%", sizeRatio, renameScoreThreshold)
	}

	fromIdx := newSimilarityIndex(smallBytes)
	toIdx := newSimilarityIndex(largeBytes)
	similarity := fromIdx.score(toIdx)
	if similarity < renameScoreThreshold {
		t.Fatalf("precondition: similarity %d%% < %d%%, need >= threshold", similarity, renameScoreThreshold)
	}

	from := []*yaml.Node{smallDoc}
	to := []*yaml.Node{largeDoc}
	opts := &Options{DetectRenames: true}
	matched, remainFrom, remainTo := testDetectRenames(from, to, []int{0}, []int{0}, opts)

	if len(matched) != 1 {
		t.Errorf("expected 1 match at size ratio exactly %d%% (passes < check), got %d; "+
			"sizeRatio=%d%%, similarity=%d%%", renameScoreThreshold, len(matched), sizeRatio, similarity)
	}
	if len(remainFrom) != 0 {
		t.Errorf("expected 0 remaining from, got %d", len(remainFrom))
	}
	if len(remainTo) != 0 {
		t.Errorf("expected 0 remaining to, got %d", len(remainTo))
	}
}

func TestDetectRenames_CyclicK8sYAML(t *testing.T) {
	fromYAML := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-old\ndata: &self\n  k1: v1\n  k2: v2\n  k3: v3\n  loop: *self\n")
	toYAML := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-new\ndata: &self\n  k1: v1\n  k2: v2\n  k3: v3\n  loop: *self\n")

	diffs, err := compareWithTimeout(t, fromYAML, toYAML, &Options{DetectKubernetes: true, DetectRenames: true})
	if err != nil {
		t.Fatalf("Compare on cyclic renamed K8s YAML returned error: %v", err)
	}
	if len(diffs) != 1 || diffs[0].Type != DiffModified || diffs[0].Path.String() != "metadata.name" {
		t.Fatalf("expected single metadata.name DiffModified after rename match, got %+v", diffs)
	}
}

func TestDetectRenames_AliasBudgetExceeded(t *testing.T) {
	aliased := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-a\ndata:\n  m: &m\n    x: 1\n  a: *m\n  b: *m\n")
	plain := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-b\ndata:\n  x: 1\n")

	// Exceeded on from-side serialization
	bFrom := &aliasBudget{limit: 1}
	matched, _, _ := detectRenames([]*yaml.Node{aliased}, []*yaml.Node{plain}, []int{0}, []int{0}, &Options{DetectRenames: true}, bFrom)
	if !bFrom.exceeded || len(matched) != 0 {
		t.Errorf("expected budget exceeded on from-side rename serialization, got exceeded=%v matched=%v", bFrom.exceeded, matched)
	}

	// Exceeded on to-side serialization
	bTo := &aliasBudget{limit: 1}
	matched, _, _ = detectRenames([]*yaml.Node{plain}, []*yaml.Node{aliased}, []int{0}, []int{0}, &Options{DetectRenames: true}, bTo)
	if !bTo.exceeded || len(matched) != 0 {
		t.Errorf("expected budget exceeded on to-side rename serialization, got exceeded=%v matched=%v", bTo.exceeded, matched)
	}
}
