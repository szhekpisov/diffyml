// ordered_map.go - OrderedMap preserves YAML field order during parsing.
//
// Standard Go maps do not preserve insertion order, but YAML documents
// have a defined key order. OrderedMap stores both Keys (in order) and
// Values (for fast lookup) so that formatters can reproduce the original
// field ordering.
package diffyml

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// OrderedMap is a map that preserves insertion order of keys.
type OrderedMap struct {
	Keys   []string
	Values map[string]any
}

// NewOrderedMap creates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{
		Keys:   nil,
		Values: make(map[string]any),
	}
}

// ParseWithOrder parses YAML content into documents using OrderedMap for mappings
// so that field order from the source document is preserved.
func ParseWithOrder(content []byte) ([]any, error) {
	nodes, err := parseNodes(content)
	if err != nil {
		return nil, err
	}
	budget := newAliasBudget(nodes)
	docs := make([]any, len(nodes))
	for i, n := range nodes {
		docs[i] = nodeToInterfaceWithBudget(n, budget)
		if budget.exceeded {
			return nil, ErrAliasExpansionLimit
		}
	}
	return docs, nil
}

// parseNodes decodes YAML content into per-document *yaml.Node trees, preserving
// source line/column information. Returns an empty slice for empty input; callers
// that need a guaranteed single-document slot (the internal compare pipeline)
// pad with a nil node themselves.
//
// YAML merge keys ("<<: *anchor") are resolved in-place by resolveMergeKeys so
// every downstream walker sees a flat tree free of "<<" entries. See
// node_merge.go for the precise semantics (legacy-equivalent).
func parseNodes(content []byte) ([]*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var nodes []*yaml.Node
	for {
		node := new(yaml.Node)
		err := decoder.Decode(node)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, wrapParseError(err)
		}
		resolveMergeKeys(node)
		nodes = append(nodes, node)
	}
	return nodes, nil
}

type materializeState struct {
	seen   map[*yaml.Node]bool
	budget *aliasBudget
}

func isContainerNode(n *yaml.Node) bool {
	return n != nil && (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode)
}

// nodeToInterface converts a yaml.Node tree into Go values,
// using *OrderedMap for mapping nodes to preserve key order.
func nodeToInterface(node *yaml.Node) any {
	return nodeToInterfaceWithBudget(node, newAliasBudget([]*yaml.Node{node}))
}

func nodeToInterfaceWithBudget(node *yaml.Node, budget *aliasBudget) any {
	state := materializeState{budget: budget}
	return nodeToInterfaceImpl(node, &state)
}

// nodeToInterfaceImpl is the recursive implementation of nodeToInterface.
// state.seen tracks alias targets along the active path to break cycles, while
// state.budget caps total container-alias dereferences across the shared walk
// to bound memory on cross-linked cyclic anchors and alias bombs. state.seen
// is nil until the first AliasNode is encountered, avoiding map allocation in
// the common case.
func nodeToInterfaceImpl(node *yaml.Node, state *materializeState) any {
	if node == nil || state.budget.exceeded {
		return nil
	}

	// A document node wraps a single content node.
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return nil
		}
		return nodeToInterfaceImpl(node.Content[0], state)
	}

	switch node.Kind {
	case yaml.MappingNode:
		nKeys := len(node.Content) / 2
		om := &OrderedMap{
			Keys:   make([]string, 0, nKeys),
			Values: make(map[string]any, nKeys),
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i].Value
			if key == "<<" {
				// YAML merge key fallback. The internal pipeline pre-resolves
				// merges via resolveMergeKeys (node_merge.go) at parse time,
				// so this branch is unreachable from parseNodes output. It
				// remains for callers that hand-construct *yaml.Node trees
				// and pass them to nodeToInterface / ParseWithOrder directly.
				merged := nodeToInterfaceImpl(node.Content[i+1], state)
				if mergedMap, ok := merged.(*OrderedMap); ok {
					for _, mk := range mergedMap.Keys {
						if _, exists := om.Values[mk]; !exists {
							om.Keys = append(om.Keys, mk)
							om.Values[mk] = mergedMap.Values[mk]
						}
					}
				}
				continue
			}
			val := nodeToInterfaceImpl(node.Content[i+1], state)
			om.Keys = append(om.Keys, key)
			om.Values[key] = val
		}
		return om

	case yaml.SequenceNode:
		list := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			list = append(list, nodeToInterfaceImpl(child, state))
		}
		return list

	case yaml.ScalarNode:
		return resolveScalar(node)

	case yaml.AliasNode:
		target := node.Alias
		if state.seen[target] {
			return nil // break cycle
		}
		// gomutants:disable-next-line BRANCH_IF reason="fast return; consume() sets state.budget.exceeded so nodeToInterfaceImpl(target, state) also immediately returns nil"
		if isContainerNode(target) && !state.budget.consume() {
			return nil
		}
		if state.seen == nil {
			state.seen = make(map[*yaml.Node]bool)
		}
		state.seen[target] = true
		result := nodeToInterfaceImpl(target, state)
		delete(state.seen, target)
		return result

	default:
		return nil
	}
}

// resolveScalar converts a scalar yaml.Node into the appropriate Go type.
// Handles common types directly without going through the yaml.v3 decoder
// for better performance on hot paths.
func resolveScalar(node *yaml.Node) any {
	tag := node.Tag
	value := node.Value

	switch tag {
	case "!!str":
		return value
	case "!!int":
		// Fast path: try Atoi for simple decimal integers (most common).
		// Only call Atoi when the string looks like a plain decimal to avoid
		// error-object allocations on hex/octal/underscore formats.
		if isSimpleDecimal(value) {
			if i, err := strconv.Atoi(value); err == nil {
				return i
			}
		}
	case "!!float":
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			return f
		}
	case "!!bool":
		switch strings.ToLower(value) {
		case "true":
			return true
		case "false":
			return false
		}
	case "!!null":
		return nil
	}

	// Fallback to yaml.v3 decoder for uncommon types (timestamps, binary, etc.)
	var val any
	if err := node.Decode(&val); err != nil {
		return value
	}
	return val
}

// isSimpleDecimal returns true if s consists only of an optional leading '-' followed by ASCII digits.
// This avoids calling strconv.Atoi on hex (0x...), octal (0o...), underscore-separated, or
// oversized integers, which would allocate an error object on failure.
func isSimpleDecimal(s string) bool {
	if len(s) == 0 {
		return false
	}
	start := 0
	if s[0] == '-' || s[0] == '+' {
		start = 1
		if len(s) == 1 {
			return false
		}
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
