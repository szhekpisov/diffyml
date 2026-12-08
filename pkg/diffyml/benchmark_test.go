package diffyml

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// ---------------------------------------------------------------------------
// Data generators
// ---------------------------------------------------------------------------

// generateServiceList generates YAML with n named services (~12 lines each).
func generateServiceList(n int) []byte {
	var b strings.Builder
	b.WriteString("services:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "- name: service-%03d\n", i)
		fmt.Fprintf(&b, "  version: 1.0.%d\n", i%10)
		fmt.Fprintf(&b, "  replicas: %d\n", 1+(i%5))
		fmt.Fprintf(&b, "  memory: %dMi\n", 256+(i%4)*128)
		fmt.Fprintf(&b, "  cpu: %dm\n", 100+(i%4)*50)
		b.WriteString("  enabled: true\n")
		fmt.Fprintf(&b, "  port: %d\n", 8000+i)
		b.WriteString("  protocol: http\n")
		fmt.Fprintf(&b, "  timeout: %d\n", 30+(i%3)*10)
		b.WriteString("  labels:\n")
		b.WriteString("    tier: backend\n")
		fmt.Fprintf(&b, "    team: team-%d\n", i%5)
	}
	return []byte(b.String())
}

// generateServiceListModified generates a modified variant of generateServiceList
// (~20% of values changed, some added/removed).
func generateServiceListModified(n int) []byte {
	var b strings.Builder
	b.WriteString("services:\n")
	// Skip first 2 services (removed), add the rest with modifications
	removed := 2
	added := n / 10
	if added < 1 {
		added = 1
	}
	for i := removed; i < n; i++ {
		fmt.Fprintf(&b, "- name: service-%03d\n", i)
		if i%5 == 0 {
			// ~20% have version changes
			fmt.Fprintf(&b, "  version: 2.0.%d\n", i%10)
		} else {
			fmt.Fprintf(&b, "  version: 1.0.%d\n", i%10)
		}
		if i%5 == 1 {
			fmt.Fprintf(&b, "  replicas: %d\n", 3+(i%3))
		} else {
			fmt.Fprintf(&b, "  replicas: %d\n", 1+(i%5))
		}
		fmt.Fprintf(&b, "  memory: %dMi\n", 256+(i%4)*128)
		fmt.Fprintf(&b, "  cpu: %dm\n", 100+(i%4)*50)
		b.WriteString("  enabled: true\n")
		fmt.Fprintf(&b, "  port: %d\n", 8000+i)
		b.WriteString("  protocol: http\n")
		fmt.Fprintf(&b, "  timeout: %d\n", 30+(i%3)*10)
		b.WriteString("  labels:\n")
		b.WriteString("    tier: backend\n")
		fmt.Fprintf(&b, "    team: team-%d\n", i%5)
	}
	// Add new services
	for i := n; i < n+added; i++ {
		fmt.Fprintf(&b, "- name: service-%03d\n", i)
		fmt.Fprintf(&b, "  version: 1.0.%d\n", i%10)
		fmt.Fprintf(&b, "  replicas: %d\n", 1+(i%5))
		fmt.Fprintf(&b, "  memory: %dMi\n", 256+(i%4)*128)
		fmt.Fprintf(&b, "  cpu: %dm\n", 100+(i%4)*50)
		b.WriteString("  enabled: true\n")
		fmt.Fprintf(&b, "  port: %d\n", 8000+i)
		b.WriteString("  protocol: http\n")
		fmt.Fprintf(&b, "  timeout: %d\n", 30+(i%3)*10)
		b.WriteString("  labels:\n")
		b.WriteString("    tier: backend\n")
		fmt.Fprintf(&b, "    team: team-%d\n", i%5)
	}
	return []byte(b.String())
}

// generateK8sMultiDoc generates multi-document YAML with n K8s Deployments.
func generateK8sMultiDoc(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString("---\n")
		}
		b.WriteString("apiVersion: apps/v1\n")
		b.WriteString("kind: Deployment\n")
		b.WriteString("metadata:\n")
		fmt.Fprintf(&b, "  name: app-%03d\n", i)
		fmt.Fprintf(&b, "  namespace: ns-%d\n", i%3)
		b.WriteString("  labels:\n")
		b.WriteString("    app: myapp\n")
		fmt.Fprintf(&b, "    version: v%d\n", i%5)
		b.WriteString("spec:\n")
		fmt.Fprintf(&b, "  replicas: %d\n", 1+(i%4))
		b.WriteString("  selector:\n")
		b.WriteString("    matchLabels:\n")
		fmt.Fprintf(&b, "      app: app-%03d\n", i)
		b.WriteString("  template:\n")
		b.WriteString("    metadata:\n")
		b.WriteString("      labels:\n")
		fmt.Fprintf(&b, "        app: app-%03d\n", i)
		b.WriteString("    spec:\n")
		b.WriteString("      containers:\n")
		fmt.Fprintf(&b, "      - name: app-%03d\n", i)
		fmt.Fprintf(&b, "        image: myregistry/app-%03d:v1\n", i)
		b.WriteString("        ports:\n")
		fmt.Fprintf(&b, "        - containerPort: %d\n", 8080+i)
		b.WriteString("        resources:\n")
		b.WriteString("          requests:\n")
		b.WriteString("            cpu: 100m\n")
		b.WriteString("            memory: 128Mi\n")
		b.WriteString("          limits:\n")
		b.WriteString("            cpu: 200m\n")
		b.WriteString("            memory: 256Mi\n")
	}
	return []byte(b.String())
}

// generateK8sMultiDocModified generates a modified variant of K8s multi-doc YAML.
func generateK8sMultiDocModified(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString("---\n")
		}
		b.WriteString("apiVersion: apps/v1\n")
		b.WriteString("kind: Deployment\n")
		b.WriteString("metadata:\n")
		fmt.Fprintf(&b, "  name: app-%03d\n", i)
		fmt.Fprintf(&b, "  namespace: ns-%d\n", i%3)
		b.WriteString("  labels:\n")
		b.WriteString("    app: myapp\n")
		if i%3 == 0 {
			fmt.Fprintf(&b, "    version: v%d\n", (i%5)+1) // changed
		} else {
			fmt.Fprintf(&b, "    version: v%d\n", i%5)
		}
		b.WriteString("spec:\n")
		if i%4 == 0 {
			fmt.Fprintf(&b, "  replicas: %d\n", 2+(i%4)) // changed
		} else {
			fmt.Fprintf(&b, "  replicas: %d\n", 1+(i%4))
		}
		b.WriteString("  selector:\n")
		b.WriteString("    matchLabels:\n")
		fmt.Fprintf(&b, "      app: app-%03d\n", i)
		b.WriteString("  template:\n")
		b.WriteString("    metadata:\n")
		b.WriteString("      labels:\n")
		fmt.Fprintf(&b, "        app: app-%03d\n", i)
		b.WriteString("    spec:\n")
		b.WriteString("      containers:\n")
		fmt.Fprintf(&b, "      - name: app-%03d\n", i)
		if i%5 == 0 {
			fmt.Fprintf(&b, "        image: myregistry/app-%03d:v2\n", i) // changed
		} else {
			fmt.Fprintf(&b, "        image: myregistry/app-%03d:v1\n", i)
		}
		b.WriteString("        ports:\n")
		fmt.Fprintf(&b, "        - containerPort: %d\n", 8080+i)
		b.WriteString("        resources:\n")
		b.WriteString("          requests:\n")
		b.WriteString("            cpu: 100m\n")
		b.WriteString("            memory: 128Mi\n")
		b.WriteString("          limits:\n")
		if i%4 == 0 {
			b.WriteString("            cpu: 400m\n") // changed
		} else {
			b.WriteString("            cpu: 200m\n")
		}
		b.WriteString("            memory: 256Mi\n")
	}
	return []byte(b.String())
}

// --- node-pipeline benchmark builders ---

// buildMappingNode produces a flat MappingNode with n keys for the node-pipeline
// comparator benchmarks.
func buildMappingNode(n int) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = make([]*yaml.Node, 0, 2*n)
	for i := 0; i < n; i++ {
		m.Content = append(
			m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("key-%04d", i)},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("value-%d", i)},
		)
	}
	return m
}

// buildMappingNodeModified mirrors buildOrderedMapModified.
func buildMappingNodeModified(n int) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = make([]*yaml.Node, 0, 2*n)
	for i := 0; i < n; i++ {
		val := fmt.Sprintf("value-%d", i)
		if i%5 == 0 {
			val = fmt.Sprintf("modified-value-%d", i)
		}
		m.Content = append(
			m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("key-%04d", i)},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val},
		)
	}
	return m
}

// serviceItemNode builds a MappingNode item with name/version/replicas.
func serviceItemNode(name, version string, replicas int) *yaml.Node {
	return &yaml.Node{
		Kind: yaml.MappingNode, Tag: "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: name},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "version"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: version},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "replicas"},
			{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(replicas)},
		},
	}
}

// buildServiceSequenceNode mirrors buildServiceList for node benchmarks.
func buildServiceSequenceNode(n int) *yaml.Node {
	s := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	s.Content = make([]*yaml.Node, 0, n)
	for i := 0; i < n; i++ {
		s.Content = append(s.Content, serviceItemNode(
			fmt.Sprintf("service-%03d", i),
			fmt.Sprintf("1.0.%d", i%10),
			1+(i%5),
		))
	}
	return s
}

// buildServiceSequenceNodeModified mirrors buildServiceListModified.
func buildServiceSequenceNodeModified(n int) *yaml.Node {
	removed := 2
	added := n / 10
	if added < 1 {
		added = 1
	}
	s := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	s.Content = make([]*yaml.Node, 0, n-removed+added)
	for i := removed; i < n; i++ {
		version := fmt.Sprintf("1.0.%d", i%10)
		if i%5 == 0 {
			version = fmt.Sprintf("2.0.%d", i%10)
		}
		s.Content = append(s.Content, serviceItemNode(fmt.Sprintf("service-%03d", i), version, 1+(i%5)))
	}
	for i := n; i < n+added; i++ {
		s.Content = append(s.Content, serviceItemNode(fmt.Sprintf("service-%03d", i), fmt.Sprintf("1.0.%d", i%10), 1+(i%5)))
	}
	return s
}

// buildScalarSequenceNode mirrors buildScalarList for node benchmarks.
func buildScalarSequenceNode(n int) *yaml.Node {
	s := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	s.Content = make([]*yaml.Node, n)
	for i := 0; i < n; i++ {
		s.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("item-%d", i)}
	}
	return s
}

// buildNestedMappingNode builds a deeply nested MappingNode for deepEqualNodes benchmarks.
func buildNestedMappingNode(depth int) *yaml.Node {
	if depth == 0 {
		return &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "leaf"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "value"},
			},
		}
	}
	return &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("level-%d", depth)},
			buildNestedMappingNode(depth - 1),
		},
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: Parsing
// ---------------------------------------------------------------------------

func BenchmarkParseWithOrder(b *testing.B) {
	sizes := []struct {
		name string
		n    int
	}{
		{"Small", 5},
		{"Medium", 50},
		{"Large", 500},
		{"XLarge", 2000},
	}

	for _, sz := range sizes {
		data := generateServiceList(sz.n)
		b.Run(sz.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, err := ParseWithOrder(data)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: End-to-end Compare
// ---------------------------------------------------------------------------

func BenchmarkCompare(b *testing.B) {
	sizes := []struct {
		name string
		n    int
	}{
		{"Small", 5},
		{"Medium", 50},
		{"Large", 500},
		{"XLarge", 2000},
	}

	for _, sz := range sizes {
		from := generateServiceList(sz.n)
		to := generateServiceListModified(sz.n)
		b.Run(sz.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, err := Compare(from, to, nil)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompare_Identical(b *testing.B) {
	data := generateServiceList(50)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := Compare(data, data, nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompare_PerfTestData(b *testing.B) {
	from, err := os.ReadFile("../../testdata/perf/test1/file1.yaml")
	if err != nil {
		b.Skipf("perf test data not found: %v", err)
	}
	to, err := os.ReadFile("../../testdata/perf/test1/file2.yaml")
	if err != nil {
		b.Skipf("perf test data not found: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := Compare(from, to, nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompare_WithOptions(b *testing.B) {
	from := generateServiceList(50)
	to := generateServiceListModified(50)

	b.Run("Chroot", func(b *testing.B) {
		opts := &Options{Chroot: "services"}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, err := Compare(from, to, opts)
			if err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("IgnoreOrder", func(b *testing.B) {
		opts := &Options{IgnoreOrderChanges: true}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, err := Compare(from, to, opts)
			if err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("K8s", func(b *testing.B) {
		fromK8s := generateK8sMultiDoc(10)
		toK8s := generateK8sMultiDocModified(10)
		opts := &Options{DetectKubernetes: true}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, err := Compare(fromK8s, toK8s, opts)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// Benchmarks: Internal map comparison
// ---------------------------------------------------------------------------

func BenchmarkCompareMappingNodes(b *testing.B) {
	sizes := []int{10, 100, 1000}

	for _, n := range sizes {
		from := buildMappingNode(n)
		to := buildMappingNodeModified(n)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				newDocComparator(&Options{}, nil).compareMappingNodes(DiffPath{"root"}, from, to, false)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: List comparison strategies
// ---------------------------------------------------------------------------

func BenchmarkCompareSequences_ByIdentifier(b *testing.B) {
	sizes := []int{10, 50, 500}

	for _, n := range sizes {
		from := buildServiceSequenceNode(n)
		to := buildServiceSequenceNodeModified(n)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				newDocComparator(&Options{}, nil).compareSequenceNodesByIdentifier(DiffPath{"services"}, from, to)
			}
		})
	}
}

func BenchmarkCompareSequences_Unordered(b *testing.B) {
	sizes := []int{10, 50, 200}

	for _, n := range sizes {
		from := buildScalarSequenceNode(n)
		to := buildScalarSequenceNode(n) // identical scalars; benchmark the matching scan
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				newDocComparator(&Options{}, nil).compareSequenceNodesUnordered(DiffPath{"items"}, from, to)
			}
		})
	}
}

// BenchmarkCompareSequences_Unordered_Reversed tracks worst-case unordered
// sequence matching scaling (reversed order + 1 modified item) where naive
// pairwise scanning degrades quadratically.
func BenchmarkCompareSequences_Unordered_Reversed(b *testing.B) {
	sizes := []int{100, 1000, 4000}

	for _, n := range sizes {
		from := buildScalarSequenceNode(n)
		to := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, n)}
		for i := 0; i < n-1; i++ {
			to.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("item-%d", n-1-i)}
		}
		to.Content[n-1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "item-changed"}

		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				newDocComparator(&Options{IgnoreOrderChanges: true}, nil).compareSequenceNodesUnordered(DiffPath{"items"}, from, to)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: K8s multi-document comparison
// ---------------------------------------------------------------------------

func BenchmarkCompare_K8sMultiDoc(b *testing.B) {
	sizes := []int{3, 10, 50}

	for _, n := range sizes {
		from := generateK8sMultiDoc(n)
		to := generateK8sMultiDocModified(n)
		opts := &Options{DetectKubernetes: true}
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, err := Compare(from, to, opts)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: Deep equality
// ---------------------------------------------------------------------------

func BenchmarkDeepEqualNodes(b *testing.B) {
	b.Run("Identical", func(b *testing.B) {
		n := buildMappingNode(50)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			deepEqualNodes(n, n, &Options{})
		}
	})

	b.Run("Different", func(b *testing.B) {
		n1 := buildMappingNode(50)
		n2 := buildMappingNodeModified(50)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			deepEqualNodes(n1, n2, &Options{})
		}
	})

	b.Run("Nested", func(b *testing.B) {
		nested1 := buildNestedMappingNode(20)
		nested2 := buildNestedMappingNode(20)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			deepEqualNodes(nested1, nested2, &Options{})
		}
	})
}

// ---------------------------------------------------------------------------
// Benchmarks: Path ordering and diff sorting
// ---------------------------------------------------------------------------

func BenchmarkExtractPathOrder(b *testing.B) {
	sizes := []struct {
		name string
		n    int
	}{
		{"Medium", 50},
		{"Large", 500},
	}

	for _, sz := range sizes {
		data := generateServiceList(sz.n)
		nodes, err := parseNodes(data)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(sz.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				extractPathOrder(nodes, nodes, nil, nil, newAliasBudget(nodes, nodes))
			}
		})
	}
}

func BenchmarkSortDiffsWithOrder(b *testing.B) {
	// Generate diffs of known sizes
	makeDiffs := func(n int) ([]Difference, map[string]int) {
		diffs := make([]Difference, n)
		pathOrder := make(map[string]int)
		for i := 0; i < n; i++ {
			pathStr := fmt.Sprintf("root.section-%03d.key-%03d", i%10, i)
			diffs[i] = Difference{
				Path: DiffPath{"root", fmt.Sprintf("section-%03d", i%10), fmt.Sprintf("key-%03d", i)},
				Type: DiffModified,
				From: "old",
				To:   "new",
			}
			pathOrder[pathStr] = i
		}
		return diffs, pathOrder
	}

	sizes := []int{100, 1000}
	for _, n := range sizes {
		diffs, pathOrder := makeDiffs(n)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			// Make a copy to sort each iteration
			buf := make([]Difference, len(diffs))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(buf, diffs)
				sortDiffsWithOrder(buf, pathOrder)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Benchmarks: CI annotation rendering
// ---------------------------------------------------------------------------

// BenchmarkGitHubFormatter_ModifiedMultiline measures what it costs to render
// one changed multiline value as a GitHub annotation. The output is capped at
// gitHubMaxDiffLines, so B/op should track the input size and not the square of
// it; TestGitHubFormatter_MultilineWorkIsNotQuadratic asserts that, and these
// numbers are where a regression shows its shape.
//
// Rewritten is the worst case (no unchanged lines to collapse, so the edit
// distance equals the whole input); SingleChange is the common one.
func BenchmarkGitHubFormatter_ModifiedMultiline(b *testing.B) {
	sizes := []struct {
		name string
		n    int
	}{
		{"Small", 100},
		{"Medium", 500},
		{"Large", 1000},
	}

	shapes := []struct {
		name string
		gen  func(int) (string, string)
	}{
		{"Rewritten", generateRewrittenPair},
		{"SingleChange", generateSingleChangePair},
	}

	for _, shape := range shapes {
		for _, sz := range sizes {
			from, to := shape.gen(sz.n)
			b.Run(shape.name+"/"+sz.name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					perfSink = formatGitHubMultiline(from, to)
				}
			})
		}
	}
}
