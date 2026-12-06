// serialize.go - YAML serialization utilities for structured types.
//
// Converts OrderedMap, map[string]any, and []any to yaml.Node trees
// for serialization. Used by formatValue (formatter.go), serializeDocument
// (rename.go), and SerializeValue (summarizer.go).
package diffyml

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// marshalStructuredYAML marshals structured types (*OrderedMap, map[string]any,
// []any) to a YAML string. Returns the YAML string and true on success,
// or ("", false) if val is not a structured type or marshaling fails.
func marshalStructuredYAML(val any) (string, bool) {
	switch val.(type) {
	case *OrderedMap, map[string]any, []any:
		node := valueToYAMLNode(val)
		out, err := yaml.Marshal(node)
		if err == nil {
			return string(out), true
		}
	}
	return "", false
}

// valueToYAMLNode converts a Go value to a yaml.Node for serialization.
// Recursively handles *OrderedMap, []any, and map[string]any
// so that nested structured values are serialized as proper YAML.
func valueToYAMLNode(val any) *yaml.Node {
	var content []*yaml.Node
	if _, ok := forEachMapEntry(val, func(key string, child any) {
		content = append(content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
			valueToYAMLNode(child),
		)
	}); ok {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: content}
	}
	if v, ok := val.([]any); ok {
		content := make([]*yaml.Node, len(v))
		for i, item := range v {
			content[i] = valueToYAMLNode(item)
		}
		return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: content}
	}
	n := &yaml.Node{}
	_ = n.Encode(val)
	return n
}

// SerializeValue serializes a Difference.From or Difference.To value into a
// human-readable string for prompt inclusion.
func SerializeValue(val any) string {
	if val == nil {
		return "<none>"
	}

	if s, ok := marshalStructuredYAML(val); ok {
		return strings.TrimRight(s, "\n")
	}
	return fmt.Sprintf("%v", val)
}
