// node_merge.go - YAML merge-key resolution at parse time.
//
// YAML merge keys ("<<: *anchor") let a mapping inherit entries from another
// mapping. Legacy nodeToInterfaceImpl resolved them on the fly while
// converting nodes to any. With the node pipeline carrying *yaml.Node trees
// through Compare/extractPathOrder/chroot/compareNodes, every downstream
// walker would have to special-case "<<" to remain semantically equivalent.
//
// Instead, resolveMergeKeys rewrites each MappingNode's Content slice once,
// at parse time, replacing "<<" entries with the synthesized key/value pairs
// from the merged map. After resolution no "<<" keys remain in the tree and
// downstream walkers see a flat, regular mapping.
//
// Semantics:
//   - Explicit keys in the host mapping always take precedence over merged
//     keys, whether they appear before or after "<<" in source order, without
//     emitting duplicate key entries.
//   - Both single-mapping merges ("<<: *a") and YAML 1.1 sequence merges
//     ("<<: [*a, *b]") are supported; earlier mappings in the sequence take
//     precedence over later ones.
//   - Merge sources (or sequence elements) that resolve to anything other than
//     a MappingNode (missing anchor, scalar target, etc.) are silently dropped.
//   - Nested merges in the merge source are flattened first, so the same source
//     referenced from multiple "<<" sites stays idempotent.
//   - Alias cycles terminate at a nil target rather than recursing forever.
package diffyml

import (
	"go.yaml.in/yaml/v3"
)

// resolveMergeKeys rewrites every YAML merge key under n in-place. Safe to
// call on any Kind (non-containers are no-ops). The cycle-seen map breaks
// recursion on pathological self-referential anchors like `&a {<<: *a}`.
func resolveMergeKeys(n *yaml.Node) {
	resolveMergeKeysWithCycles(n, make(map[*yaml.Node]bool))
}

func resolveMergeKeysWithCycles(n *yaml.Node, cycles map[*yaml.Node]bool) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			resolveMergeKeysWithCycles(c, cycles)
		}
	case yaml.MappingNode:
		resolveMappingMergeKeys(n, cycles)
	}
}

// resolveMappingMergeKeys rewrites n.Content to inline any "<<: *anchor" or
// "<<: [*a, *b]" entries. Explicit keys in the host mapping take precedence
// over merged keys regardless of source order. cycles tracks MappingNodes
// currently mid-resolution so self-referential anchors terminate cleanly.
func resolveMappingMergeKeys(n *yaml.Node, cycles map[*yaml.Node]bool) {
	if cycles[n] {
		return
	}
	cycles[n] = true
	defer delete(cycles, n)

	var explicit map[string]bool
	seen := make(map[string]bool)
	newContent := make([]*yaml.Node, 0, len(n.Content))

	for i := 0; i+1 < len(n.Content); i += 2 {
		keyNode := n.Content[i]
		valNode := n.Content[i+1]

		if keyNode.Value == "<<" {
			if explicit == nil {
				explicit = make(map[string]bool)
				for j := i + 2; j < len(n.Content); j += 2 {
					if key := n.Content[j].Value; key != "<<" {
						explicit[key] = true
					}
				}
			}
			mergeSourceNode(resolveAlias(valNode), cycles, explicit, seen, &newContent)
			continue
		}

		// Explicit pair: recurse into the value to resolve any merges nested
		// inside it (mapping values, sequence items containing merges, etc.),
		// then preserve the pair in source order.
		resolveMergeKeysWithCycles(valNode, cycles)
		seen[keyNode.Value] = true
		newContent = append(newContent, keyNode, valNode)
	}

	n.Content = newContent
}

// mergeSourceNode expands a resolved "<<" merge target into dst. Supports both
// a single MappingNode ("<<: *a") and a SequenceNode of mappings ("<<: [*a, *b]").
// Non-mapping targets or elements are silently dropped.
func mergeSourceNode(source *yaml.Node, cycles map[*yaml.Node]bool, explicit, seen map[string]bool, dst *[]*yaml.Node) {
	if source == nil {
		return
	}
	switch source.Kind {
	case yaml.MappingNode:
		mergeMappingSource(source, cycles, explicit, seen, dst)
	case yaml.SequenceNode:
		for _, elem := range source.Content {
			target := resolveAlias(elem)
			if target != nil && target.Kind == yaml.MappingNode {
				mergeMappingSource(target, cycles, explicit, seen, dst)
			}
		}
	}
}

// mergeMappingSource flattens nested merges in source and appends any key/value
// pairs not already shadowed by explicit host keys or earlier merges.
func mergeMappingSource(source *yaml.Node, cycles map[*yaml.Node]bool, explicit, seen map[string]bool, dst *[]*yaml.Node) {
	if cycles[source] {
		return
	}
	resolveMappingMergeKeys(source, cycles)
	for j := 0; j < len(source.Content); j += 2 {
		mk := source.Content[j]
		if explicit[mk.Value] || seen[mk.Value] {
			continue
		}
		seen[mk.Value] = true
		*dst = append(*dst, mk, source.Content[j+1])
	}
}

// resolveAlias follows an AliasNode chain to its target, returning nil if the
// chain is broken (missing anchor) or self-referential. Non-alias inputs are
// returned unchanged.
func resolveAlias(n *yaml.Node) *yaml.Node {
	var seen map[*yaml.Node]bool
	for n != nil && n.Kind == yaml.AliasNode {
		if seen[n] {
			return nil
		}
		if seen == nil {
			seen = make(map[*yaml.Node]bool)
		}
		seen[n] = true
		n = n.Alias
	}
	return n
}
