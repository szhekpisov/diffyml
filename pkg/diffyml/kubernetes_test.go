package diffyml

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Tests for Kubernetes resource detection (Task 2.5)

func TestIsKubernetesResource_Deployment(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "my-app",
			"namespace": "default",
		},
	}
	if !IsKubernetesResource(doc) {
		t.Error("expected Deployment to be detected as Kubernetes resource")
	}
}

func TestIsKubernetesResource_ConfigMap(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name": "my-config",
		},
	}
	if !IsKubernetesResource(doc) {
		t.Error("expected ConfigMap to be detected as Kubernetes resource")
	}
}

func TestIsKubernetesResource_NotK8s_MissingApiVersion(t *testing.T) {
	doc := map[string]any{
		"kind": "SomeThing",
		"metadata": map[string]any{
			"name": "test",
		},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected document without apiVersion to NOT be detected as K8s")
	}
}

func TestIsKubernetesResource_NotK8s_MissingKind(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"metadata": map[string]any{
			"name": "test",
		},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected document without kind to NOT be detected as K8s")
	}
}

func TestIsKubernetesResource_GenerateName(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"generateName": "my-job-",
		},
	}
	if !IsKubernetesResource(doc) {
		t.Error("expected resource with generateName to be detected as Kubernetes resource")
	}
}

func TestIsKubernetesResource_GenerateName_OrderedMap(t *testing.T) {
	meta := NewOrderedMap()
	meta.Keys = append(meta.Keys, "generateName")
	meta.Values["generateName"] = "my-job-"

	doc := NewOrderedMap()
	doc.Keys = append(doc.Keys, "apiVersion", "kind", "metadata")
	doc.Values["apiVersion"] = "batch/v1"
	doc.Values["kind"] = "Job"
	doc.Values["metadata"] = meta

	if !IsKubernetesResource(doc) {
		t.Error("expected OrderedMap resource with generateName to be detected as Kubernetes resource")
	}
}

func TestIsKubernetesResource_NoNameNorGenerateName(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"labels": map[string]any{"app": "test"}},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected resource with neither name nor generateName to NOT be detected as K8s")
	}
}

func TestIsKubernetesResource_NotK8s_MissingMetadata(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
	}
	if IsKubernetesResource(doc) {
		t.Error("expected document without metadata to NOT be detected as K8s")
	}
}

func TestIsKubernetesResource_NotK8s_MetadataNotMap(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   "not-a-map",
	}
	if IsKubernetesResource(doc) {
		t.Error("expected document with invalid metadata to NOT be detected as K8s")
	}
}

func TestIsKubernetesResource_NotMap(t *testing.T) {
	doc := []any{"item1", "item2"}
	if IsKubernetesResource(doc) {
		t.Error("expected non-map document to NOT be detected as K8s")
	}
}

func TestK8sResourceIdentifier_WithNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "my-app",
			"namespace": "production",
		},
	}
	id := K8sResourceIdentifier(doc, false)
	expected := "apps/v1:Deployment:production/my-app"
	if id != expected {
		t.Errorf("expected identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_WithoutNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name": "my-config",
		},
	}
	id := K8sResourceIdentifier(doc, false)
	expected := "v1:ConfigMap:my-config"
	if id != expected {
		t.Errorf("expected identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_ClusterScoped(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "Namespace",
		"metadata": map[string]any{
			"name": "my-namespace",
		},
	}
	id := K8sResourceIdentifier(doc, false)
	expected := "v1:Namespace:my-namespace"
	if id != expected {
		t.Errorf("expected identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_NotK8s(t *testing.T) {
	doc := map[string]any{
		"key": "value",
	}
	id := K8sResourceIdentifier(doc, false)
	if id != "" {
		t.Errorf("expected empty identifier for non-K8s doc, got %q", id)
	}
}

func TestK8sResourceIdentifier_IgnoreApiVersion_WithNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "my-app",
			"namespace": "production",
		},
	}
	id := K8sResourceIdentifier(doc, true)
	expected := "Deployment:production/my-app"
	if id != expected {
		t.Errorf("expected agnostic identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_IgnoreApiVersion_WithoutNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name": "my-config",
		},
	}
	id := K8sResourceIdentifier(doc, true)
	expected := "ConfigMap:my-config"
	if id != expected {
		t.Errorf("expected agnostic identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_IgnoreApiVersion_NotK8s(t *testing.T) {
	doc := map[string]any{
		"key": "value",
	}
	id := K8sResourceIdentifier(doc, true)
	if id != "" {
		t.Errorf("expected empty identifier for non-K8s doc with ignoreApiVersion, got %q", id)
	}
}

func TestCompare_K8sMultiDoc_MatchByIdentifier(t *testing.T) {
	from := `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value1
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value2
`
	to := `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value2-modified
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value1
`
	opts := &Options{
		DetectKubernetes: true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// With K8s detection, config-a should match config-a (even though order changed)
	// and config-b should show modification
	hasConfigBChange := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "value2" && d.To == "value2-modified" {
			hasConfigBChange = true
		}
	}
	if !hasConfigBChange {
		t.Error("expected config-b data.key modification to be detected")
	}
}

func TestCompare_K8sDetectionDisabled_PositionalMatch(t *testing.T) {
	from := `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value1
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value2
`
	to := `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value2
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value1
`
	opts := &Options{
		DetectKubernetes: false,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Without K8s detection, documents are compared positionally
	// doc[0] (config-a) vs doc[0] (config-b) should show name difference
	hasNameDiff := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "config-a" && d.To == "config-b" {
			hasNameDiff = true
		}
	}
	if !hasNameDiff {
		t.Error("expected name difference when K8s detection disabled")
	}
}

func TestIdentifierWithAdditional_DefaultFields(t *testing.T) {
	m := map[string]any{
		"name": "test-name",
		"id":   "test-id",
	}
	id := IdentifierWithAdditional(m, nil)
	if id != "test-name" {
		t.Errorf("expected 'test-name', got %q", id)
	}
}

func TestIdentifierWithAdditional_CustomField(t *testing.T) {
	m := map[string]any{
		"key":      "my-key",
		"otherKey": "ignored",
	}
	id := IdentifierWithAdditional(m, []string{"key"})
	if id != "my-key" {
		t.Errorf("expected 'my-key', got %q", id)
	}
}

func TestIdentifierWithAdditional_NoMatch(t *testing.T) {
	m := map[string]any{
		"foo": "bar",
	}
	id := IdentifierWithAdditional(m, nil)
	if id != nil {
		t.Errorf("expected nil, got %v", id)
	}
}

func TestCanMatchByIdentifierWithAdditional_CustomFields(t *testing.T) {
	list := []any{
		map[string]any{"key": "a", "value": 1},
		map[string]any{"key": "b", "value": 2},
	}
	if !CanMatchByIdentifierWithAdditional(list, []string{"key"}) {
		t.Error("expected list to be matchable by custom 'key' field")
	}
}

func TestCanMatchByIdentifierWithAdditional_NoMatchingField(t *testing.T) {
	list := []any{
		map[string]any{"foo": "a"},
		map[string]any{"foo": "b"},
	}
	if CanMatchByIdentifierWithAdditional(list, nil) {
		t.Error("expected list without name/id to NOT be matchable")
	}
}

func TestCanMatchByIdentifierWithAdditional_NonComparableIdentifier(t *testing.T) {
	list := []any{
		map[string]any{"name": []any{"x"}},
	}
	if CanMatchByIdentifierWithAdditional(list, nil) {
		t.Error("expected list with non-comparable identifier to NOT be matchable")
	}
}

func TestCompareK8sDocs_RemovedDocument(t *testing.T) {
	from := `apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value-a
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value-b
`
	to := `apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value-a
`
	opts := &Options{DetectKubernetes: true}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasRemoved := false
	for _, d := range diffs {
		if d.Type == DiffRemoved {
			hasRemoved = true
			break
		}
	}
	if !hasRemoved {
		t.Error("expected DiffRemoved for config-b document")
	}
}

func TestCompareK8sDocs_AddedDocument(t *testing.T) {
	from := `apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value-a
`
	to := `apiVersion: v1
kind: ConfigMap
metadata:
  name: config-a
data:
  key: value-a
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: config-b
data:
  key: value-b
`
	opts := &Options{DetectKubernetes: true}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasAdded := false
	for _, d := range diffs {
		if d.Type == DiffAdded {
			hasAdded = true
			break
		}
	}
	if !hasAdded {
		t.Error("expected DiffAdded for config-b document")
	}
}

func TestMatchK8sDocuments_EmptyIdentifier(t *testing.T) {
	// Non-K8s docs (no kind/apiVersion) should all end up unmatched.
	fromDocs := nodesFromYAMLT(t, "foo: bar\n---\nbaz: qux\n")
	toDocs := nodesFromYAMLT(t, "hello: world\n")

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromDocs, toDocs, &Options{})

	if len(matched) != 0 {
		t.Errorf("expected no matches, got %d", len(matched))
	}
	if len(unmatchedFrom) != 2 {
		t.Errorf("expected 2 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 1 {
		t.Errorf("expected 1 unmatched to, got %d", len(unmatchedTo))
	}
}

func TestMatchK8sDocuments_PartialMatch(t *testing.T) {
	mkDoc := func(name string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\n"
	}

	fromDocs := nodesFromYAMLT(t, mkDoc("shared")+"---\n"+mkDoc("only-from"))
	toDocs := nodesFromYAMLT(t, mkDoc("only-to")+"---\n"+mkDoc("shared"))

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromDocs, toDocs, &Options{})

	if len(matched) != 1 {
		t.Errorf("expected 1 match, got %d", len(matched))
	}
	if len(unmatchedFrom) != 1 {
		t.Errorf("expected 1 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 1 {
		t.Errorf("expected 1 unmatched to, got %d", len(unmatchedTo))
	}
}

func TestIsKubernetesResource_OrderedMap(t *testing.T) {
	meta := NewOrderedMap()
	meta.Keys = append(meta.Keys, "name")
	meta.Values["name"] = "test-resource"

	doc := NewOrderedMap()
	doc.Keys = append(doc.Keys, "apiVersion", "kind", "metadata")
	doc.Values["apiVersion"] = "v1"
	doc.Values["kind"] = "ConfigMap"
	doc.Values["metadata"] = meta

	if !IsKubernetesResource(doc) {
		t.Error("expected OrderedMap-based K8s resource to be detected")
	}
}

func TestK8sResourceIdentifier_OrderedMap(t *testing.T) {
	meta := NewOrderedMap()
	meta.Keys = append(meta.Keys, "name", "namespace")
	meta.Values["name"] = "my-app"
	meta.Values["namespace"] = "production"

	doc := NewOrderedMap()
	doc.Keys = append(doc.Keys, "apiVersion", "kind", "metadata")
	doc.Values["apiVersion"] = "apps/v1"
	doc.Values["kind"] = "Deployment"
	doc.Values["metadata"] = meta

	id := K8sResourceIdentifier(doc, false)
	expected := "apps/v1:Deployment:production/my-app"
	if id != expected {
		t.Errorf("expected %q, got %q", expected, id)
	}
}

func TestIsKubernetesResource_NonStringApiVersion(t *testing.T) {
	doc := map[string]any{
		"apiVersion": 123,
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"name": "test"},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected false for non-string apiVersion")
	}
}

func TestIsKubernetesResource_NonStringKind(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       42,
		"metadata":   map[string]any{"name": "test"},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected false for non-string kind")
	}
}

func TestIdentifierWithAdditional_FallbackToId(t *testing.T) {
	m := map[string]any{
		"id":  "my-id",
		"foo": "bar",
	}
	id := IdentifierWithAdditional(m, nil)
	if id != "my-id" {
		t.Errorf("expected 'my-id', got %v", id)
	}
}

func TestCanMatchByIdentifierWithAdditional_OrderedMapWithId(t *testing.T) {
	om := NewOrderedMap()
	om.Keys = append(om.Keys, "id")
	om.Values["id"] = "item-1"

	list := []any{om}
	if !CanMatchByIdentifierWithAdditional(list, nil) {
		t.Error("expected OrderedMap with 'id' field to be matchable")
	}
}

func TestK8sResourceIdentifier_GenerateName(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"generateName": "my-job-",
		},
	}
	id := K8sResourceIdentifier(doc, false)
	expected := "batch/v1:Job:my-job-"
	if id != expected {
		t.Errorf("expected identifier %q, got %q", expected, id)
	}
}

func TestK8sResourceIdentifier_NameOverGenerateName(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"name":         "my-job-abc123",
			"generateName": "my-job-",
		},
	}
	id := K8sResourceIdentifier(doc, false)
	expected := "batch/v1:Job:my-job-abc123"
	if id != expected {
		t.Errorf("expected name to take priority, got %q", id)
	}
}

func TestMatchK8sDocuments_GenerateName(t *testing.T) {
	mkDoc := func(genName string) string {
		return "apiVersion: batch/v1\nkind: Job\nmetadata:\n  generateName: " + genName + "\n"
	}

	fromDocs := nodesFromYAMLT(t, mkDoc("job-a-")+"---\n"+mkDoc("job-b-"))
	toDocs := nodesFromYAMLT(t, mkDoc("job-b-")+"---\n"+mkDoc("job-a-"))

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromDocs, toDocs, &Options{})

	if len(matched) != 2 {
		t.Errorf("expected 2 matches, got %d", len(matched))
	}
	if len(unmatchedFrom) != 0 {
		t.Errorf("expected 0 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 0 {
		t.Errorf("expected 0 unmatched to, got %d", len(unmatchedTo))
	}
	// job-a- is at index 0 in from and index 1 in to
	if matched[0] != 1 {
		t.Errorf("expected from[0] to match to[1], got to[%d]", matched[0])
	}
	// job-b- is at index 1 in from and index 0 in to
	if matched[1] != 0 {
		t.Errorf("expected from[1] to match to[0], got to[%d]", matched[1])
	}
}

func TestMatchK8sDocuments_FirstOccurrenceWins(t *testing.T) {
	// When two "to" documents produce the same identifier, the first one should be used.
	mkDoc := func(name, data string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata: " + data + "\n"
	}

	fromDocs := nodesFromYAMLT(t, mkDoc("dup", "from-data"))
	toDocs := nodesFromYAMLT(t, mkDoc("dup", "first")+"---\n"+mkDoc("dup", "second"))

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromDocs, toDocs, &Options{})

	if len(matched) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matched))
	}
	// from[0] should match to[0] (first occurrence), not to[1]
	if matched[0] != 0 {
		t.Errorf("expected from[0] to match to[0] (first occurrence), got to[%d]", matched[0])
	}
	if len(unmatchedFrom) != 0 {
		t.Errorf("expected 0 unmatched from, got %d", len(unmatchedFrom))
	}
	// to[1] should be unmatched
	if len(unmatchedTo) != 1 || unmatchedTo[0] != 1 {
		t.Errorf("expected to[1] unmatched, got unmatchedTo=%v", unmatchedTo)
	}
}

func TestMatchK8sDocuments_AgnosticMatching(t *testing.T) {
	// Two documents with same kind/name but different apiVersions should match
	// when IgnoreApiVersion=true.
	fromDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
`)
	toDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
`)

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(
		fromDocs, toDocs,
		&Options{IgnoreApiVersion: true},
	)

	if len(matched) != 1 {
		t.Fatalf("expected 1 match with agnostic matching, got %d", len(matched))
	}
	if matched[0] != 0 {
		t.Errorf("expected from[0] to match to[0], got to[%d]", matched[0])
	}
	if len(unmatchedFrom) != 0 {
		t.Errorf("expected 0 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 0 {
		t.Errorf("expected 0 unmatched to, got %d", len(unmatchedTo))
	}
}

func TestMatchK8sDocuments_AgnosticDuplicateFirstWins(t *testing.T) {
	// When agnostic matching produces duplicate identifiers in "to",
	// first-occurrence-wins.
	mkDoc := func(apiVer, name string) string {
		return "apiVersion: " + apiVer + "\nkind: Deployment\nmetadata:\n  name: " + name + "\n  namespace: default\n"
	}

	fromDocs := nodesFromYAMLT(t, mkDoc("apps/v1", "my-app"))
	// Two "to" documents: same kind/name, different apiVersion → same agnostic identifier.
	toDocs := nodesFromYAMLT(t, mkDoc("apps/v1beta1", "my-app")+"---\n"+mkDoc("apps/v1", "my-app"))

	matched, _, unmatchedTo := matchK8sDocuments(fromDocs, toDocs, &Options{IgnoreApiVersion: true})

	if len(matched) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matched))
	}
	// Should match first occurrence (to[0])
	if matched[0] != 0 {
		t.Errorf("expected from[0] to match to[0] (first occurrence), got to[%d]", matched[0])
	}
	if len(unmatchedTo) != 1 || unmatchedTo[0] != 1 {
		t.Errorf("expected to[1] unmatched, got unmatchedTo=%v", unmatchedTo)
	}
}

func TestMatchK8sDocuments_DefaultNoAgnosticMatch(t *testing.T) {
	// When IgnoreApiVersion=false (default), different apiVersions produce
	// different identifiers → no match.
	fromDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
`)
	toDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
`)

	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(
		fromDocs, toDocs,
		&Options{IgnoreApiVersion: false},
	)

	if len(matched) != 0 {
		t.Errorf("expected 0 matches with default mode, got %d", len(matched))
	}
	if len(unmatchedFrom) != 1 {
		t.Errorf("expected 1 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 1 {
		t.Errorf("expected 1 unmatched to, got %d", len(unmatchedTo))
	}
}

func TestCompareK8sDocs_AgnosticMatch_ReportsApiVersionModified(t *testing.T) {
	// Req 1.3: When agnostic matching pairs resources with different apiVersions,
	// apiVersion should appear as a modified field
	fromDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`)
	toDocs := nodesFromYAMLT(t, `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`)

	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)

	hasApiVersionDiff := false
	hasReplicasDiff := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "apps/v1beta1" && d.To == "apps/v1" {
			hasApiVersionDiff = true
		}
		if d.Type == DiffModified && d.From == 3 && d.To == 5 {
			hasReplicasDiff = true
		}
	}
	if !hasApiVersionDiff {
		t.Error("expected apiVersion to be reported as a modified field (apps/v1beta1 -> apps/v1)")
	}
	if !hasReplicasDiff {
		t.Error("expected spec.replicas to be reported as a modified field (3 -> 5)")
	}
}

func TestCompareK8sDocs_AgnosticDuplicates_ReportedAsAddedRemoved(t *testing.T) {
	// Req 3.2: When duplicate agnostic identifiers produce unmatched documents,
	// they should be reported as added or removed
	mkDoc := func(apiVer, name string, replicas int) string {
		return fmt.Sprintf("apiVersion: %s\nkind: Deployment\nmetadata:\n  name: %s\n  namespace: default\nspec:\n  replicas: %d\n", apiVer, name, replicas)
	}

	// "from" has one my-app, "to" has two my-app with different apiVersions
	// → same agnostic identifier → first-occurrence-wins, second is unmatched (added)
	fromDocs := nodesFromYAMLT(t, mkDoc("apps/v1", "my-app", 3))
	toDocs := nodesFromYAMLT(t, mkDoc("apps/v1", "my-app", 3)+"---\n"+mkDoc("apps/v1beta1", "my-app", 1))

	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)

	hasAdded := false
	for _, d := range diffs {
		if d.Type == DiffAdded {
			hasAdded = true
		}
	}
	if !hasAdded {
		t.Error("expected unmatched duplicate to be reported as DiffAdded")
	}
}

func TestCompareK8sDocs_RenameDetection_SingleDoc(t *testing.T) {
	// Single doc per side: rename-matched pair should have no path prefix.
	fromDocs := nodesFromYAMLT(t, `
apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config-abc123
data:
  key: value
`)
	toDocs := nodesFromYAMLT(t, `
apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config-def456
data:
  key: value
`)

	opts := &Options{
		DetectKubernetes: true,
		DetectRenames:    true,
	}
	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)

	// Should produce field-level diffs (rename matched), not bulk add/remove
	hasNameChange := false
	hasBulkAdd := false
	hasBulkRemove := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "app-config-abc123" && d.To == "app-config-def456" {
			hasNameChange = true
			// Path should not have document index prefix for single-doc
			if strings.HasPrefix(d.Path.String(), "[") {
				t.Errorf("single-doc rename should not have document index prefix, got path %q", d.Path.String())
			}
		}
		if d.Type == DiffAdded && d.Path.String() == "[0]" {
			hasBulkAdd = true
		}
		if d.Type == DiffRemoved && d.Path.String() == "[0]" {
			hasBulkRemove = true
		}
	}
	if !hasNameChange {
		t.Error("expected metadata.name field-level diff (rename detection)")
	}
	if hasBulkAdd || hasBulkRemove {
		t.Error("expected no bulk add/remove for rename-matched single-doc pair")
	}
}

func TestCompareK8sDocs_RenameDetection_MultiDoc(t *testing.T) {
	// Multi-doc: rename-matched pair should have path prefix [toIdx].
	const sharedDoc = `
apiVersion: v1
kind: Service
metadata:
  name: my-service
spec:
  port: 80
`
	fromDocs := nodesFromYAMLT(t, sharedDoc+`---
apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config-abc123
data:
  key: value
`)
	toDocs := nodesFromYAMLT(t, sharedDoc+`---
apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config-def456
data:
  key: value
`)

	opts := &Options{
		DetectKubernetes: true,
		DetectRenames:    true,
	}
	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)

	// Renamed doc should have diffs with [1] prefix (toIdx)
	hasNameChange := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "app-config-abc123" && d.To == "app-config-def456" {
			hasNameChange = true
			if !strings.HasPrefix(d.Path.String(), "[1]") {
				t.Errorf("multi-doc rename should have [1] prefix, got path %q", d.Path.String())
			}
		}
	}
	if !hasNameChange {
		t.Error("expected metadata.name field-level diff for rename-matched pair")
	}
}

func TestCompare_K8sMultiDoc_GenerateNameMatch(t *testing.T) {
	from := `---
apiVersion: batch/v1
kind: Job
metadata:
  generateName: hook-a-
spec:
  template:
    spec:
      containers:
      - name: hook
        image: alpine:3.18
---
apiVersion: batch/v1
kind: Job
metadata:
  generateName: hook-b-
spec:
  template:
    spec:
      containers:
      - name: hook
        image: alpine:3.19
`
	to := `---
apiVersion: batch/v1
kind: Job
metadata:
  generateName: hook-b-
spec:
  template:
    spec:
      containers:
      - name: hook
        image: alpine:3.20
---
apiVersion: batch/v1
kind: Job
metadata:
  generateName: hook-a-
spec:
  template:
    spec:
      containers:
      - name: hook
        image: alpine:3.18
`
	opts := &Options{DetectKubernetes: true}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// hook-a- should match across reorder (no diffs)
	// hook-b- should show image change: alpine:3.19 -> alpine:3.20
	hasImageChange := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "alpine:3.19" && d.To == "alpine:3.20" {
			hasImageChange = true
		}
	}
	if !hasImageChange {
		t.Error("expected hook-b- image modification to be detected")
	}
	// 2 diffs: 1 order change (documents reordered) + 1 image change
	hasOrderChange := false
	for _, d := range diffs {
		if d.Type == DiffOrderChanged {
			hasOrderChange = true
		}
	}
	if !hasOrderChange {
		t.Error("expected order change to be detected for reordered K8s documents")
	}
	if len(diffs) != 2 {
		t.Errorf("expected exactly 2 diffs (order change + image change), got %d", len(diffs))
	}
}

// Integration tests for --ignore-api-version (Task 3.2)

func TestCompare_IgnoreApiVersion_FieldLevelDiff(t *testing.T) {
	// Req 1.3: Full Compare() with IgnoreApiVersion shows apiVersion as modified
	// field alongside other field-level diffs
	from := `apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`
	to := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasApiVersionDiff := false
	hasReplicasDiff := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "apps/v1beta1" && d.To == "apps/v1" {
			hasApiVersionDiff = true
		}
		if d.Type == DiffModified && d.From == 3 && d.To == 5 {
			hasReplicasDiff = true
		}
	}
	if !hasApiVersionDiff {
		t.Error("expected apiVersion to appear as a modified field")
	}
	if !hasReplicasDiff {
		t.Error("expected spec.replicas to appear as a modified field")
	}
	if len(diffs) != 2 {
		t.Errorf("expected exactly 2 diffs (apiVersion + replicas), got %d", len(diffs))
	}
}

func TestCompare_IgnoreApiVersion_WithFilter(t *testing.T) {
	// Req 4.1: --filter combined with --ignore-api-version works correctly
	from := `apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`
	to := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Filter to only spec.replicas
	filterOpts := &FilterOptions{
		IncludePaths: []string{"spec"},
	}
	filtered, err := FilterDiffsWithRegexp(diffs, filterOpts)
	if err != nil {
		t.Fatalf("filter error: %v", err)
	}

	if len(filtered) != 1 {
		t.Fatalf("expected 1 diff after filter, got %d", len(filtered))
	}
	if filtered[0].From != 3 || filtered[0].To != 5 {
		t.Errorf("expected replicas diff (3->5), got %v->%v", filtered[0].From, filtered[0].To)
	}
}

func TestCompare_IgnoreApiVersion_WithExclude(t *testing.T) {
	// Req 4.1: --exclude combined with --ignore-api-version works correctly
	from := `apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`
	to := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Exclude apiVersion
	filterOpts := &FilterOptions{
		ExcludePaths: []string{"apiVersion"},
	}
	filtered, err := FilterDiffsWithRegexp(diffs, filterOpts)
	if err != nil {
		t.Fatalf("filter error: %v", err)
	}

	if len(filtered) != 1 {
		t.Fatalf("expected 1 diff after exclude, got %d", len(filtered))
	}
	if filtered[0].From != 3 || filtered[0].To != 5 {
		t.Errorf("expected replicas diff (3->5), got %v->%v", filtered[0].From, filtered[0].To)
	}
}

func TestCompare_IgnoreApiVersion_KubernetesDisabled(t *testing.T) {
	// Req 2.2, 4.4: Flag has no effect when K8s detection is disabled
	from := `apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`
	to := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`
	// With K8s disabled + IgnoreApiVersion: positional matching is used
	optsNoK8s := &Options{
		DetectKubernetes: false,
		IgnoreApiVersion: true,
	}
	diffsNoK8s, err := Compare([]byte(from), []byte(to), optsNoK8s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Without IgnoreApiVersion (same K8s disabled): should produce identical result
	optsDefault := &Options{
		DetectKubernetes: false,
		IgnoreApiVersion: false,
	}
	diffsDefault, err := Compare([]byte(from), []byte(to), optsDefault)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(diffsNoK8s) != len(diffsDefault) {
		t.Errorf("expected same diff count with K8s disabled, got %d vs %d",
			len(diffsNoK8s), len(diffsDefault))
	}
}

func TestCompare_IgnoreApiVersion_NonK8sUnaffected(t *testing.T) {
	// Req 4.4: Non-K8s documents use positional matching regardless of flag
	from := `name: config-a
value: old
---
name: config-b
value: stable
`
	to := `name: config-b
value: stable
---
name: config-a
value: new
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Non-K8s docs → positional matching:
	// doc[0] config-a vs config-b → name change + value change
	// doc[1] config-b vs config-a → name change + value change
	hasNameDiff := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "config-a" && d.To == "config-b" {
			hasNameDiff = true
		}
	}
	if !hasNameDiff {
		t.Error("expected positional matching for non-K8s documents (name diff config-a→config-b)")
	}
}

func TestCompare_IgnoreApiVersion_WithSwap(t *testing.T) {
	// Req 4.2: --swap is applied before apiVersion-agnostic matching
	from := `apiVersion: apps/v1beta1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 3
`
	to := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: default
spec:
  replicas: 5
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
		Swap:             true,
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// With swap, the direction is reversed: from=to, to=from
	hasSwappedApiVersion := false
	hasSwappedReplicas := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "apps/v1" && d.To == "apps/v1beta1" {
			hasSwappedApiVersion = true
		}
		if d.Type == DiffModified && d.From == 5 && d.To == 3 {
			hasSwappedReplicas = true
		}
	}
	if !hasSwappedApiVersion {
		t.Error("expected swapped apiVersion diff (apps/v1 -> apps/v1beta1)")
	}
	if !hasSwappedReplicas {
		t.Error("expected swapped replicas diff (5 -> 3)")
	}
}

func TestCompare_IgnoreApiVersion_WithChroot(t *testing.T) {
	// Req 4.3: --chroot is applied before K8s detection and matching
	from := `wrapper:
  apiVersion: apps/v1beta1
  kind: Deployment
  metadata:
    name: my-app
    namespace: default
  spec:
    replicas: 3
`
	to := `wrapper:
  apiVersion: apps/v1
  kind: Deployment
  metadata:
    name: my-app
    namespace: default
  spec:
    replicas: 5
`
	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
		Chroot:           "wrapper",
	}
	diffs, err := Compare([]byte(from), []byte(to), opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// After chroot to "wrapper", the docs are K8s resources
	// They should match via agnostic identifiers
	hasApiVersionDiff := false
	hasReplicasDiff := false
	for _, d := range diffs {
		if d.Type == DiffModified && d.From == "apps/v1beta1" && d.To == "apps/v1" {
			hasApiVersionDiff = true
		}
		if d.Type == DiffModified && d.From == 3 && d.To == 5 {
			hasReplicasDiff = true
		}
	}
	if !hasApiVersionDiff {
		t.Error("expected apiVersion diff after chroot")
	}
	if !hasReplicasDiff {
		t.Error("expected replicas diff after chroot")
	}
}

func TestK8sGetVal_Default(t *testing.T) {
	// Exercise the default branch (non-map type returns nil).
	if got := k8sGetVal("not-a-map", "key"); got != nil {
		t.Errorf("expected nil for non-map type, got %v", got)
	}
	if got := k8sGetVal(42, "key"); got != nil {
		t.Errorf("expected nil for int type, got %v", got)
	}
}

func TestCompareK8sDocs_IgnoreApiVersion_OrderChangeIdentifiers(t *testing.T) {
	// Kills CONDITIONALS_NEGATION at kubernetes.go:239
	// (opts != nil && opts.IgnoreApiVersion → opts == nil || !opts.IgnoreApiVersion)
	//
	// The local `ignoreApiVersion` variable is used at lines 257/263 to render
	// K8sResourceIdentifier in the order-change diff. When true, identifiers
	// omit apiVersion (e.g. "Deployment:default/app-a"). When the mutation
	// flips it to false, identifiers include apiVersion (e.g. "apps/v1:Deployment:default/app-a").
	//
	// We need 2+ matched docs in swapped order to trigger order-change detection.
	mkDoc := func(name string) string {
		return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: " + name + "\n  namespace: default\nspec:\n  replicas: 1\n"
	}

	fromDocs := nodesFromYAMLT(t, mkDoc("app-a")+"---\n"+mkDoc("app-b"))
	toDocs := nodesFromYAMLT(t, mkDoc("app-b")+"---\n"+mkDoc("app-a"))

	opts := &Options{
		DetectKubernetes: true,
		IgnoreApiVersion: true,
	}
	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)

	// Find the order-change diff
	var orderDiff *Difference
	for i := range diffs {
		if diffs[i].Type == DiffOrderChanged {
			orderDiff = &diffs[i]
			break
		}
	}
	if orderDiff == nil {
		t.Fatal("expected DiffOrderChanged for reordered documents")
	}

	// With ignoreApiVersion=true: identifiers should NOT contain "apps/v1"
	// With mutation (ignoreApiVersion=false): identifiers WOULD contain "apps/v1"
	fromOrder, ok := orderDiff.From.([]any)
	if !ok {
		t.Fatalf("expected From to be []any, got %T", orderDiff.From)
	}
	for _, id := range fromOrder {
		idStr, ok := id.(string)
		if !ok {
			t.Fatalf("expected string identifier, got %T", id)
		}
		if strings.Contains(idStr, "apps/v1") {
			t.Errorf("with IgnoreApiVersion=true, identifier should not contain apiVersion, got %q", idStr)
		}
	}
}

func TestCompareK8sDocs_NilDocuments(t *testing.T) {
	// nil documents in from/to should be skipped (not reported as added/removed).
	const svcDoc = `apiVersion: v1
kind: Service
metadata:
  name: svc
`
	// Build a 2-doc slice with the second slot as a nil node, matching the
	// parse() padding semantics for empty document positions.
	fromDocs := append(nodesFromYAMLT(t, svcDoc), nil)
	toDocs := append(nodesFromYAMLT(t, svcDoc), nil)
	opts := &Options{DetectKubernetes: true}

	diffs := newDocComparator(opts, nil).compareK8sDocs(fromDocs, toDocs)
	for _, d := range diffs {
		if d.Type == DiffAdded || d.Type == DiffRemoved {
			t.Errorf("unexpected diff for nil doc: %+v", d)
		}
	}
}

func TestK8sResourceDisplayName_NotK8s(t *testing.T) {
	doc := map[string]any{"key": "value"}
	if name := K8sResourceDisplayName(doc); name != "" {
		t.Errorf("expected empty display name for non-K8s doc, got %q", name)
	}
}

func TestK8sResourceKind(t *testing.T) {
	k8s := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata":   map[string]any{"name": "foo"},
	}
	if got := K8sResourceKind(k8s); got != "Secret" {
		t.Errorf("expected 'Secret', got %q", got)
	}
	if got := K8sResourceKind(map[string]any{"key": "value"}); got != "" {
		t.Errorf("expected empty string for non-K8s doc, got %q", got)
	}
}

func TestK8sResourceDisplayName_WithNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata":   map[string]any{"name": "web", "namespace": "prod"},
	}
	want := "apps/v1/Deployment/prod/web"
	if got := K8sResourceDisplayName(doc); got != want {
		t.Errorf("K8sResourceDisplayName() = %q, want %q", got, want)
	}
}

func TestK8sResourceDisplayName_WithoutNamespace(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "Namespace",
		"metadata":   map[string]any{"name": "prod"},
	}
	want := "v1/Namespace/prod"
	if got := K8sResourceDisplayName(doc); got != want {
		t.Errorf("K8sResourceDisplayName() = %q, want %q", got, want)
	}
}

// TestIsKubernetesResource_NameExplicitNil covers the path where metadata.name
// exists as a key but holds an explicit nil — without the generateName fallback
// the resource must be rejected. Kills the INVERT_LOGICAL mutant on the first
// `||` in the (!hasName || metaName == nil) && (!hasGenName || metaGenName == nil)
// guard: if `||` becomes `&&`, the left clause flips to false (hasName=true,
// metaName=nil → false && true = false), the whole && is false, and the
// document is wrongly accepted as a K8s resource.
func TestIsKubernetesResource_NameExplicitNil(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"name": nil},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected explicit nil name to NOT be detected as K8s resource")
	}
}

// TestIsKubernetesResource_GenerateNameExplicitNil mirrors the above for the
// second `||` clause: when generateName is present but nil and there is no
// name, the resource must be rejected.
func TestIsKubernetesResource_GenerateNameExplicitNil(t *testing.T) {
	doc := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"generateName": nil},
	}
	if IsKubernetesResource(doc) {
		t.Error("expected explicit nil generateName to NOT be detected as K8s resource")
	}
}

// TestCanMatchByIdentifierWithAdditional_OrderedMapWithoutIdContinuesLoop
// places an OrderedMap with no identifier before a plain map that does have
// one. The function must `continue` past the OM and inspect the map. Kills the
// INVERT_LOOP_CTRL mutant that flips `continue` to `break` — with `break`, the
// map is never inspected and hasIdentifier stays false.
func TestCanMatchByIdentifierWithAdditional_OrderedMapWithoutIdContinuesLoop(t *testing.T) {
	omWithoutId := NewOrderedMap()
	omWithoutId.Keys = append(omWithoutId.Keys, "foo")
	omWithoutId.Values["foo"] = "bar"

	list := []any{
		omWithoutId,
		map[string]any{"name": "real"},
	}
	if !CanMatchByIdentifierWithAdditional(list, nil) {
		t.Error("expected later plain map with name to make the list matchable")
	}
}

// TestCanMatchByIdentifierWithAdditional_NonMapItemRejected ensures a non-map
// element short-circuits to false even when a later element would otherwise
// supply an identifier. Kills the BRANCH_IF mutant that removes the early
// `return false` for non-map items — with the mutation, the non-map is
// silently skipped and the trailing map's identifier wrongly makes the list
// matchable.
func TestCanMatchByIdentifierWithAdditional_NonMapItemRejected(t *testing.T) {
	list := []any{
		"not-a-map",
		map[string]any{"name": "real"},
	}
	if CanMatchByIdentifierWithAdditional(list, nil) {
		t.Error("expected list containing a non-map item to NOT be matchable")
	}
}

// TestMatchK8sDocuments_NilOptsDoesNotPanic exercises the defensive `opts !=
// nil` guard. Kills the EXPRESSION_REMOVE mutant that replaces `opts != nil`
// with `true` — the mutated code then dereferences opts.IgnoreApiVersion and
// panics.
func TestMatchK8sDocuments_NilOptsDoesNotPanic(t *testing.T) {
	docs := nodesFromYAMLT(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n")
	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(docs, docs, nil)
	if len(matched) != 1 || matched[0] != 0 {
		t.Errorf("expected from[0] matched to to[0] with nil opts, got matched=%v", matched)
	}
	if len(unmatchedFrom) != 0 {
		t.Errorf("expected 0 unmatched from, got %d", len(unmatchedFrom))
	}
	if len(unmatchedTo) != 0 {
		t.Errorf("expected 0 unmatched to, got %d", len(unmatchedTo))
	}
}

// TestDetectK8sOrderChanges_PositionalMatchingStaysNil runs detection many
// times against a positional match (no real reorder) to overcome Go's
// randomized map iteration. Kills the STATEMENT_REMOVE mutant on the
// first slices.SortFunc — without sorting pairs by fromIdx, the subsequent
// IsSortedFunc check inspects randomly-ordered pairs and almost always
// reports a false order change.
func TestDetectK8sOrderChanges_PositionalMatchingStaysNil(t *testing.T) {
	mkDoc := func(name string) *yaml.Node {
		return nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: "+name+"\n")
	}
	from := []*yaml.Node{mkDoc("a"), mkDoc("b"), mkDoc("c"), mkDoc("d")}
	matched := map[int]int{0: 0, 1: 1, 2: 2, 3: 3}
	for i := range 200 {
		if diff := detectK8sOrderChanges(matched, from, false); diff != nil {
			t.Fatalf("iteration %d: positional matching must not report order change, got %+v", i, diff)
		}
	}
}

// TestDetectK8sOrderChanges_ToOrderInToSideOrder asserts that the toOrder
// field of the produced Difference reflects the to-side ordering (i.e.,
// pairs sorted by toIdx), distinct from fromOrder. Kills the
// STATEMENT_REMOVE mutant on the second slices.SortFunc — without that
// re-sort, toOrder is rendered in fromIdx order and ends up identical to
// fromOrder.
func TestDetectK8sOrderChanges_ToOrderInToSideOrder(t *testing.T) {
	mkDoc := func(name string) *yaml.Node {
		return nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: "+name+"\n")
	}
	// from = [a, b]; to = [b, a]  => matched = {0:1, 1:0}
	from := []*yaml.Node{mkDoc("a"), mkDoc("b")}
	matched := map[int]int{0: 1, 1: 0}

	diff := detectK8sOrderChanges(matched, from, false)
	if diff == nil {
		t.Fatal("expected order change for swapped pair")
	}
	wantFrom := []any{"v1:ConfigMap:a", "v1:ConfigMap:b"}
	wantTo := []any{"v1:ConfigMap:b", "v1:ConfigMap:a"}
	if !reflect.DeepEqual(diff.From, wantFrom) {
		t.Errorf("fromOrder = %v, want %v", diff.From, wantFrom)
	}
	if !reflect.DeepEqual(diff.To, wantTo) {
		t.Errorf("toOrder = %v, want %v", diff.To, wantTo)
	}
}

// TestCompareMatchedK8sDocs_UseToIdxAffectsPath constructs a matched pair
// where fromIdx (0) differs from toIdx (1) and calls compareMatchedK8sDocs
// with useToIdx=true. The resulting diff's path prefix and DocumentIndex
// must reflect toIdx=1. Kills the BRANCH_IF mutant on `if useToIdx` and the
// STATEMENT_REMOVE mutant on `docIdx = toIdx`.
func TestCompareMatchedK8sDocs_UseToIdxAffectsPath(t *testing.T) {
	mkDoc := func(name, val string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata:\n  k: " + val + "\n"
	}
	from := nodesFromYAMLT(t, mkDoc("cfg", "old")+"---\n"+mkDoc("other", "x"))
	to := nodesFromYAMLT(t, mkDoc("other", "x")+"---\n"+mkDoc("cfg", "new"))
	matched := map[int]int{0: 1}

	comp := newDocComparator(&Options{DetectKubernetes: true}, nil)
	diffs := comp.walkMatchedK8sDocs(matched, from, to, true, comp.compareNodes)

	var mod *Difference
	for i := range diffs {
		if diffs[i].Type == DiffModified && diffs[i].From == "old" && diffs[i].To == "new" {
			mod = &diffs[i]
			break
		}
	}
	if mod == nil {
		t.Fatal("expected data.k modification diff")
	}
	if !strings.HasPrefix(mod.Path.String(), "[1]") {
		t.Errorf("path = %q, want [1] prefix (toIdx)", mod.Path.String())
	}
	if mod.DocumentIndex != 1 {
		t.Errorf("DocumentIndex = %d, want 1 (toIdx)", mod.DocumentIndex)
	}
}

// TestCompareMatchedK8sDocs_PathPrefix_FromHasMore covers the asymmetric
// case where the from side has multiple documents but the to side does
// not. The pathPrefix must still be set (per the original
// `len(from) > 1 || len(to) > 1` guard). Kills the EXPRESSION_REMOVE
// mutant on `len(from) > 1` (→ false) and the INVERT_LOGICAL mutant on
// the `||` (→ &&), both of which would drop the prefix in this shape.
func TestCompareMatchedK8sDocs_PathPrefix_FromHasMore(t *testing.T) {
	mkDoc := func(name, val string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata:\n  k: " + val + "\n"
	}
	from := nodesFromYAMLT(t, mkDoc("cfg", "old")+"---\n"+mkDoc("extra", "x"))
	to := nodesFromYAMLT(t, mkDoc("cfg", "new"))
	matched := map[int]int{0: 0}

	comp := newDocComparator(&Options{DetectKubernetes: true}, nil)
	diffs := comp.walkMatchedK8sDocs(matched, from, to, false, comp.compareNodes)

	var mod *Difference
	for i := range diffs {
		if diffs[i].Type == DiffModified && diffs[i].From == "old" && diffs[i].To == "new" {
			mod = &diffs[i]
			break
		}
	}
	if mod == nil {
		t.Fatal("expected data.k modification diff")
	}
	if !strings.HasPrefix(mod.Path.String(), "[0]") {
		t.Errorf("path = %q, want [0] prefix when from has multiple docs", mod.Path.String())
	}
}

// TestCompareMatchedK8sDocs_PathPrefix_ToHasMore mirrors the above for the
// to side having multiple documents. Kills the EXPRESSION_REMOVE mutant on
// `len(to) > 1` (→ false) and reinforces the INVERT_LOGICAL kill on the
// `||`.
func TestCompareMatchedK8sDocs_PathPrefix_ToHasMore(t *testing.T) {
	mkDoc := func(name, val string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata:\n  k: " + val + "\n"
	}
	from := nodesFromYAMLT(t, mkDoc("cfg", "old"))
	to := nodesFromYAMLT(t, mkDoc("cfg", "new")+"---\n"+mkDoc("extra", "x"))
	matched := map[int]int{0: 0}

	comp := newDocComparator(&Options{DetectKubernetes: true}, nil)
	diffs := comp.walkMatchedK8sDocs(matched, from, to, false, comp.compareNodes)

	var mod *Difference
	for i := range diffs {
		if diffs[i].Type == DiffModified && diffs[i].From == "old" && diffs[i].To == "new" {
			mod = &diffs[i]
			break
		}
	}
	if mod == nil {
		t.Fatal("expected data.k modification diff")
	}
	if !strings.HasPrefix(mod.Path.String(), "[0]") {
		t.Errorf("path = %q, want [0] prefix when to has multiple docs", mod.Path.String())
	}
}

// TestCompareMatchedK8sDocs_SetsDocFields asserts that the document
// metadata is populated on every diff returned from compareMatchedK8sDocs.
// Kills the STATEMENT_REMOVE mutants on lines that:
//   - extract docName/docKind from the to-side document (lines 345, 346),
//   - assign DocumentIndex/Name/Kind onto each nodeDiff (lines 349-351).
func TestCompareMatchedK8sDocs_SetsDocFields(t *testing.T) {
	mkCfg := func(val string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\ndata:\n  k: " + val + "\n"
	}
	const otherDoc = "apiVersion: v1\nkind: Service\nmetadata:\n  name: svc\nspec:\n  port: 80\n"
	from := nodesFromYAMLT(t, otherDoc+"---\n"+mkCfg("old"))
	to := nodesFromYAMLT(t, otherDoc+"---\n"+mkCfg("new"))
	matched := map[int]int{1: 1}

	comp := newDocComparator(&Options{DetectKubernetes: true}, nil)
	diffs := comp.walkMatchedK8sDocs(matched, from, to, false, comp.compareNodes)

	var mod *Difference
	for i := range diffs {
		if diffs[i].Type == DiffModified && diffs[i].From == "old" && diffs[i].To == "new" {
			mod = &diffs[i]
			break
		}
	}
	if mod == nil {
		t.Fatal("expected data.k modification diff")
	}
	if mod.DocumentIndex != 1 {
		t.Errorf("DocumentIndex = %d, want 1", mod.DocumentIndex)
	}
	if mod.DocumentName != "v1/ConfigMap/cfg" {
		t.Errorf("DocumentName = %q, want %q", mod.DocumentName, "v1/ConfigMap/cfg")
	}
	if mod.DocumentKind != "ConfigMap" {
		t.Errorf("DocumentKind = %q, want %q", mod.DocumentKind, "ConfigMap")
	}
}

// TestCompareK8sDocs_OrderChange_FullIdentifiersWhenNotIgnoringApiVersion
// is the dual of TestCompareK8sDocs_IgnoreApiVersion_OrderChangeIdentifiers:
// with IgnoreApiVersion=false the order-change diff's identifiers must
// include the apiVersion. Kills the EXPRESSION_REMOVE mutant on
// `opts.IgnoreApiVersion` (→ true) inside compareK8sDocs, which would
// strip the apiVersion from the rendered identifiers.
func TestCompareK8sDocs_OrderChange_FullIdentifiersWhenNotIgnoringApiVersion(t *testing.T) {
	mkDoc := func(name string) string {
		return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: " + name + "\n  namespace: default\nspec:\n  replicas: 1\n"
	}
	from := nodesFromYAMLT(t, mkDoc("a")+"---\n"+mkDoc("b"))
	to := nodesFromYAMLT(t, mkDoc("b")+"---\n"+mkDoc("a"))

	diffs := newDocComparator(&Options{DetectKubernetes: true}, nil).compareK8sDocs(from, to)

	var orderDiff *Difference
	for i := range diffs {
		if diffs[i].Type == DiffOrderChanged {
			orderDiff = &diffs[i]
			break
		}
	}
	if orderDiff == nil {
		t.Fatal("expected DiffOrderChanged for reordered docs")
	}
	fromOrder, ok := orderDiff.From.([]any)
	if !ok {
		t.Fatalf("expected From to be []any, got %T", orderDiff.From)
	}
	for _, id := range fromOrder {
		idStr, _ := id.(string)
		if !strings.Contains(idStr, "apps/v1") {
			t.Errorf("with IgnoreApiVersion=false, identifier must include apiVersion, got %q", idStr)
		}
	}
}

// TestCompareK8sDocs_RemovedSkipsNilThenReportsReal places a nil entry
// before a real K8s document in the unmatched-from set. The real document
// must still be reported as removed. Kills the INVERT_LOOP_CTRL mutant
// that flips `continue` to `break` on the nil-skip — with `break`, the
// loop exits after the nil and the real removal is never emitted.
func TestCompareK8sDocs_RemovedSkipsNilThenReportsReal(t *testing.T) {
	realNodes := nodesFromYAMLT(t, `
apiVersion: v1
kind: ConfigMap
metadata:
  name: to-remove
data:
  k: v
`)
	// Prefix with a nil document slot, mirroring parse() padding semantics.
	from := append([]*yaml.Node{nil}, realNodes...)
	to := []*yaml.Node{}

	diffs := newDocComparator(&Options{DetectKubernetes: true}, nil).compareK8sDocs(from, to)

	found := false
	for _, d := range diffs {
		if d.Type == DiffRemoved && d.DocumentIndex == 1 {
			found = true
		}
	}
	if !found {
		t.Error("expected the real K8s doc at index 1 to be reported as removed even when index 0 is nil")
	}
}

// TestCompareK8sDocs_AddedSkipsNilThenReportsReal is the to-side analog
// of the test above. Kills the INVERT_LOOP_CTRL mutant on the added-docs
// loop.
func TestCompareK8sDocs_AddedSkipsNilThenReportsReal(t *testing.T) {
	realNodes := nodesFromYAMLT(t, `
apiVersion: v1
kind: ConfigMap
metadata:
  name: to-add
data:
  k: v
`)
	from := []*yaml.Node{}
	to := append([]*yaml.Node{nil}, realNodes...)

	diffs := newDocComparator(&Options{DetectKubernetes: true}, nil).compareK8sDocs(from, to)

	found := false
	for _, d := range diffs {
		if d.Type == DiffAdded && d.DocumentIndex == 1 {
			found = true
		}
	}
	if !found {
		t.Error("expected the real K8s doc at index 1 to be reported as added even when index 0 is nil")
	}
}

// TestCompareK8sDocs_RemovedCarriesDocFields asserts that the removed-doc
// branch populates DocumentName/DocumentKind from the from-side resource.
// Kills the STATEMENT_REMOVE mutants on `docName = f.displayName()` and
// `docKind = f.kind` in the removed branch.
func TestCompareK8sDocs_RemovedCarriesDocFields(t *testing.T) {
	from := nodesFromYAMLT(t, `
apiVersion: v1
kind: Secret
metadata:
  name: creds
  namespace: prod
data:
  k: v
`)
	to := []*yaml.Node{}

	diffs := newDocComparator(&Options{DetectKubernetes: true}, nil).compareK8sDocs(from, to)

	var rem *Difference
	for i := range diffs {
		if diffs[i].Type == DiffRemoved {
			rem = &diffs[i]
			break
		}
	}
	if rem == nil {
		t.Fatal("expected removed diff")
	}
	if rem.DocumentName != "v1/Secret/prod/creds" {
		t.Errorf("DocumentName = %q, want %q", rem.DocumentName, "v1/Secret/prod/creds")
	}
	if rem.DocumentKind != "Secret" {
		t.Errorf("DocumentKind = %q, want %q", rem.DocumentKind, "Secret")
	}
}

// TestCompareK8sDocs_AddedCarriesDocFields is the to-side analog. Kills
// the STATEMENT_REMOVE mutants on `docName = f.displayName()` and
// `docKind = f.kind` in the added branch.
func TestCompareK8sDocs_AddedCarriesDocFields(t *testing.T) {
	to := nodesFromYAMLT(t, `
apiVersion: v1
kind: Secret
metadata:
  name: creds
  namespace: prod
data:
  k: v
`)
	from := []*yaml.Node{}

	diffs := newDocComparator(&Options{DetectKubernetes: true}, nil).compareK8sDocs(from, to)

	var add *Difference
	for i := range diffs {
		if diffs[i].Type == DiffAdded {
			add = &diffs[i]
			break
		}
	}
	if add == nil {
		t.Fatal("expected added diff")
	}
	if add.DocumentName != "v1/Secret/prod/creds" {
		t.Errorf("DocumentName = %q, want %q", add.DocumentName, "v1/Secret/prod/creds")
	}
	if add.DocumentKind != "Secret" {
		t.Errorf("DocumentKind = %q, want %q", add.DocumentKind, "Secret")
	}
}

func TestK8sExtractFieldsNode_NonScalarNameMatchesAnyPath(t *testing.T) {
	node := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name:\n    part: composite\n  namespace: default\n")
	fNode, okNode := k8sExtractFieldsNode(node)
	fAny, okAny := k8sExtractFields(nodeToInterface(node))
	if !okNode || !okAny {
		t.Fatalf("expected both extractors to succeed: okNode=%v okAny=%v", okNode, okAny)
	}
	if fNode != fAny {
		t.Errorf("k8sExtractFieldsNode = %+v, want %+v", fNode, fAny)
	}
}

func TestCompareMatchedK8sDocs_DeterministicOrder(t *testing.T) {
	mkDoc := func(name, val string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata:\n  k: " + val + "\n"
	}
	from := nodesFromYAMLT(t, mkDoc("a", "1")+"---\n"+mkDoc("b", "2")+"---\n"+mkDoc("c", "3")+"---\n"+mkDoc("d", "4"))
	to := nodesFromYAMLT(t, mkDoc("a", "10")+"---\n"+mkDoc("b", "20")+"---\n"+mkDoc("c", "30")+"---\n"+mkDoc("d", "40"))
	matched := map[int]int{0: 0, 1: 1, 2: 2, 3: 3}

	for range 25 {
		comp := newDocComparator(&Options{DetectKubernetes: true}, nil)
		diffs := comp.walkMatchedK8sDocs(matched, from, to, false, comp.compareNodes)
		if len(diffs) != 4 {
			t.Fatalf("expected 4 diffs, got %d", len(diffs))
		}
		for i, d := range diffs {
			if d.DocumentIndex != i {
				t.Fatalf("diffs[%d].DocumentIndex = %d, want deterministic sorted fromIdx order %d", i, d.DocumentIndex, i)
			}
		}
	}
}

func TestK8sAliasBudgetExhaustionMidPipeline(t *testing.T) {
	k8sAliasedA := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-a\ndata:\n  m: &m\n    x: 1\n  a: *m\n  b: *m\n")
	k8sAliasedB := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-b\ndata:\n  m: &m\n    x: 2\n  a: *m\n  b: *m\n")
	k8sMatchedA := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-same\ndata:\n  m: &m\n    x: 1\n  a: *m\n  b: *m\n")
	k8sMatchedB := nodeFromYAML(t, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-same\ndata:\n  m: &m\n    x: 2\n  a: *m\n  b: *m\n")

	// Budget trips during matched K8s comparison
	b1 := &aliasBudget{limit: 1}
	if diffs := newDocComparator(&Options{DetectKubernetes: true}, b1).compareK8sDocs([]*yaml.Node{k8sMatchedA}, []*yaml.Node{k8sMatchedB}); len(diffs) != 0 || !b1.exceeded {
		t.Errorf("expected nil diffs and exceeded=true on matched K8s comparison, got diffs=%+v exceeded=%v", diffs, b1.exceeded)
	}

	// Budget trips during rename detection inside compareK8sDocs
	b2 := &aliasBudget{limit: 1}
	if diffs := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: true}, b2).compareK8sDocs([]*yaml.Node{k8sAliasedA}, []*yaml.Node{k8sAliasedB}); len(diffs) != 0 || !b2.exceeded {
		t.Errorf("expected nil diffs and exceeded=true during K8s rename detection, got diffs=%+v exceeded=%v", diffs, b2.exceeded)
	}

	// Budget trips during remainingTo materialization (unmatched added K8s doc)
	b3 := &aliasBudget{limit: 1}
	if diffs := newDocComparator(&Options{DetectKubernetes: true}, b3).compareK8sDocs(nil, []*yaml.Node{k8sAliasedA}); len(diffs) != 0 || !b3.exceeded {
		t.Errorf("expected nil diffs and exceeded=true on remainingTo materialization, got diffs=%+v exceeded=%v", diffs, b3.exceeded)
	}

	// Inverse mode: budget trips during rename detection
	b4 := &aliasBudget{limit: 1}
	if diffs := newDocComparator(&Options{DetectKubernetes: true, DetectRenames: true, Unchanged: true}, b4).collectUnchangedK8sDocs([]*yaml.Node{k8sAliasedA}, []*yaml.Node{k8sAliasedB}); len(diffs) != 0 || !b4.exceeded {
		t.Errorf("expected nil diffs and exceeded=true during inverse K8s rename detection, got diffs=%+v exceeded=%v", diffs, b4.exceeded)
	}

	// Inverse mode: budget trips during matched K8s unchanged collection
	b5 := &aliasBudget{limit: 1}
	if diffs := newDocComparator(&Options{DetectKubernetes: true, Unchanged: true}, b5).collectUnchangedK8sDocs([]*yaml.Node{k8sMatchedA}, []*yaml.Node{k8sMatchedB}); len(diffs) != 0 || !b5.exceeded {
		t.Errorf("expected nil diffs and exceeded=true during inverse matched K8s collection, got diffs=%+v exceeded=%v", diffs, b5.exceeded)
	}
}
