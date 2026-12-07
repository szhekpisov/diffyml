// inverse.go - Inverse ("unchanged") diff collection.
//
// Implements the Options.Unchanged mode requested in issue #183: instead of
// reporting how two YAML documents differ, report the keys/values that are
// EQUAL between them. The normal comparator (comparator.go) discards equal
// subtrees, so this is a dedicated parallel walk rather than a flag threaded
// through the existing branches.
//
// Equal nodes collapse to the highest fully-equal node: a wholly-equal map or
// list yields one DiffUnchanged entry; partially-equal maps/lists are descended
// into so only the matching leaves/subtrees are reported. Keys present on only
// one side, kind mismatches, and unequal scalars emit nothing — they are, by
// definition, not "unchanged". Equality honors the same Options flags as the
// normal compare via nodeVisitedSet/equalValues.
//
// Document and list pairing reuse the normal comparator's helpers so reordered
// or renamed counterparts are recognized: Kubernetes documents are matched by
// resource identifier (and rename detection), and named list items are matched
// by their name/id identifier — both falling back to positional pairing.
package diffyml

import (
	"strconv"

	"go.yaml.in/yaml/v3"
)

// collectUnchangedDocs mirrors compareDocs: Kubernetes documents are paired by
// resource identifier (with rename detection) when detected; otherwise documents
// are paired positionally.
func (c *docComparator) collectUnchangedDocs(from, to []*yaml.Node) ([]Difference, error) {
	var diffs []Difference
	if c.opts.DetectKubernetes && (hasKubernetesDocNode(from) || hasKubernetesDocNode(to)) {
		diffs = c.collectUnchangedK8sDocs(from, to)
	} else {
		diffs = c.walkPositionalDocs(from, to, c.collectUnchangedRoot)
	}
	if c.cycles.budget.exceeded {
		return nil, ErrAliasExpansionLimit
	}
	return diffs, nil
}

// collectUnchangedRoot adapts collectUnchanged for document-level callbacks
// (document roots are not sequence elements, so inList is false).
func (c *docComparator) collectUnchangedRoot(path DiffPath, fromN, toN *yaml.Node) []Difference {
	return c.collectUnchanged(path, fromN, toN, false)
}

// collectUnchangedK8sDocs pairs Kubernetes documents by resource identifier
// (and rename detection) and reports the equal values within each matched pair.
// Mirrors compareK8sDocs' matching, but emits nothing for order changes or for
// documents present on only one side (those are not "unchanged").
func (c *docComparator) collectUnchangedK8sDocs(fromNodes, toNodes []*yaml.Node) []Difference {
	matched, unmatchedFrom, unmatchedTo := matchK8sDocuments(fromNodes, toNodes, c.opts)

	var diffs []Difference
	diffs = append(diffs, c.walkMatchedK8sDocs(matched, fromNodes, toNodes, false, c.collectUnchangedRoot)...)
	// gomutants:disable-next-line BRANCH_IF reason="early-exit optimization; the post-detectRenames budget check returns nil either way"
	if c.cycles.budget.exceeded {
		return nil
	}

	renameMatched, _, _ := detectRenames(fromNodes, toNodes, unmatchedFrom, unmatchedTo, c.opts, c.cycles.budget)
	if c.cycles.budget.exceeded {
		return nil
	}
	diffs = append(diffs, c.walkMatchedK8sDocs(renameMatched, fromNodes, toNodes, true, c.collectUnchangedRoot)...)

	return diffs
}

// collectUnchanged recursively reports values equal between fromN and toN.
// A side that is null/absent, a kind mismatch, or an unequal scalar yields
// nothing; a fully-equal node yields a single collapsed entry; partially-equal
// maps and sequences are descended into.
//
// inList reports whether the node being collected is a direct sequence element,
// so a collapsed entry is tagged for isListEntryDiff to render it with the "- "
// list prefix. Map children and document roots pass false.
func (c *docComparator) collectUnchanged(path DiffPath, fromN, toN *yaml.Node, inList bool) []Difference {
	if c.cycles.budget.exceeded {
		return nil
	}
	viaAlias := isAliasNode(fromN) || isAliasNode(toN)
	// Only-one-side (or both-null) means "different" for inverse purposes.
	if isNullNode(fromN) || isNullNode(toN) {
		return nil
	}
	fromN = resolveNode(fromN)
	toN = resolveNode(toN)

	// Different kinds can never be equal.
	if fromN.Kind != toN.Kind {
		return nil
	}

	// Highest-equal-node collapse: if the whole subtree matches, emit one entry
	// and stop descending; otherwise descend into common children only. Top-down
	// coinductive checks via nodeVisitedSet keep cyclic bisimulation sound,
	// avoid allocating leaf entries on equal subtrees, and preserve non-collapse
	// semantics for reordered sequences.
	switch fromN.Kind {
	case yaml.MappingNode:
		frame, ok := c.cycles.enter(fromN, toN, viaAlias)
		if !ok {
			return nil
		}
		defer c.cycles.leave(fromN, toN, frame, false)
		fromIdx := indexMappingValues(fromN)
		toIdx := indexMappingValues(toN)
		if (&nodeVisitedSet{}).equalMapping(fromN, toN, c.opts, fromIdx, toIdx) {
			return []Difference{c.unchangedEntry(path, fromN, toN, inList)}
		}
		return c.descendUnchangedMapping(path, fromN, toN, fromIdx, toIdx)
	case yaml.SequenceNode:
		frame, ok := c.cycles.enter(fromN, toN, viaAlias)
		if !ok {
			return nil
		}
		defer c.cycles.leave(fromN, toN, frame, false)
		if (&nodeVisitedSet{}).equalSequence(fromN, toN, c.opts) {
			return []Difference{c.unchangedEntry(path, fromN, toN, inList)}
		}
		return c.collectUnchangedSequence(path, fromN, toN)
	default:
		// Scalar: isNullNode already excluded !!null on both sides.
		if equalValues(resolveScalar(fromN), resolveScalar(toN), c.opts) {
			return []Difference{c.unchangedEntry(path, fromN, toN, inList)}
		}
		return nil
	}
}

// unchangedEntry builds a collapsed DiffUnchanged entry for a fully-equal node,
// materializing both sides once. inList tags a collapse whose container is a
// sequence so isListEntryDiff renders it with the "- " list prefix.
func (c *docComparator) unchangedEntry(path DiffPath, fromN, toN *yaml.Node, inList bool) Difference {
	return Difference{
		Path:      path,
		Type:      DiffUnchanged,
		From:      nodeToInterfaceWithBudget(fromN, c.cycles.budget),
		To:        nodeToInterfaceWithBudget(toN, c.cycles.budget),
		listEntry: inList,
	}
}

// descendUnchangedMapping recurses on keys present in BOTH mappings, preserving
// the from-side source order and reusing the caller's last-write-wins indices.
func (c *docComparator) descendUnchangedMapping(path DiffPath, fromN, toN *yaml.Node, fromIdx, toIdx map[string]int) []Difference {
	var diffs []Difference
	for i := 0; i+1 < len(fromN.Content); i += 2 {
		key := fromN.Content[i].Value
		toPos, inTo := toIdx[key]
		if !inTo {
			continue
		}
		fromVal := fromN.Content[fromIdx[key]+1]
		toVal := toN.Content[toPos+1]
		// Map child: a collapse here is a map entry, not a list item.
		diffs = append(diffs, c.collectUnchanged(path.Append(key), fromVal, toVal, false)...)
	}

	return diffs
}

// collectUnchangedSequence mirrors compareSequenceNodes' dispatch so the
// inverse walk recognizes the same equalities the normal comparator does:
// identifier-matched, order-independent (under --ignore-order-changes or for
// heterogeneous single-key-map lists), otherwise positional.
func (c *docComparator) collectUnchangedSequence(path DiffPath, fromN, toN *yaml.Node) []Difference {
	if canMatchByIdentifierNodes(fromN.Content, c.opts) && canMatchByIdentifierNodes(toN.Content, c.opts) {
		return c.collectUnchangedSequenceByIdentifier(path, fromN, toN)
	}

	if c.opts.IgnoreOrderChanges || areSequenceItemsHeterogeneous(fromN, toN) {
		return c.collectUnchangedSequenceUnordered(path, fromN, toN)
	}

	from := fromN.Content
	to := toN.Content
	minLen := min(len(from), len(to))

	var diffs []Difference
	for i := range minLen {
		// Sequence element: a collapse here is a list item.
		diffs = append(diffs, c.collectUnchanged(path.Append(strconv.Itoa(i)), from[i], to[i], true)...)
	}

	return diffs
}

// collectUnchangedSequenceUnordered reports the unchanged values of a sequence
// order-independently, mirroring compareSequenceNodesUnordered's matching.
func (c *docComparator) collectUnchangedSequenceUnordered(path DiffPath, fromN, toN *yaml.Node) []Difference {
	return c.collectUnchangedUnorderedItems(path, fromN.Content, toN.Content, iotaIndices(len(fromN.Content)), iotaIndices(len(toN.Content)))
}

// collectUnchangedUnorderedItems pairs the given from/to item indices order-
// independently using matchUnorderedIndices. Exact matches emit collapsed list
// entries keyed by their from-side index; remaining unmatched items are paired
// positionally and descended into so equal leaves are still reported.
func (c *docComparator) collectUnchangedUnorderedItems(path DiffPath, from, to []*yaml.Node, fromIdxs, toIdxs []int) []Difference {
	fromMatch, toMatched := matchUnorderedIndices(from, to, fromIdxs, toIdxs, c.opts)

	var diffs []Difference
	for fi, fromIdx := range fromIdxs {
		if tj := fromMatch[fi]; tj >= 0 {
			diffs = append(diffs, c.unchangedEntry(path.Append(strconv.Itoa(fromIdx)), from[fromIdx], to[toIdxs[tj]], true))
		}
	}

	// Pair unmatched leftovers positionally and descend so partial equality
	// within an unmatched pair is still reported, keyed by the from-side index.
	fi, tj := 0, 0
	for fi < len(fromIdxs) && tj < len(toIdxs) {
		if fromMatch[fi] >= 0 {
			fi++
			continue
		}
		if toMatched[tj] {
			tj++
			continue
		}
		diffs = append(diffs, c.collectUnchanged(path.Append(strconv.Itoa(fromIdxs[fi])), from[fromIdxs[fi]], to[toIdxs[tj]], true)...)
		fi++
		tj++
	}

	return diffs
}

// collectUnchangedSequenceByIdentifier pairs items sharing an identifier
// (reusing indexSequenceByID) and reports the equal values within each pair at
// the identifier-keyed child path. Items lacking a usable identifier fall back
// to order-independent pairing among themselves.
func (c *docComparator) collectUnchangedSequenceByIdentifier(path DiffPath, fromN, toN *yaml.Node) []Difference {
	from := fromN.Content
	to := toN.Content
	fromIdx := indexSequenceByID(from, c.opts)
	toIdx := indexSequenceByID(to, c.opts)

	var diffs []Difference
	for i, id := range fromIdx.itemID {
		toPos, ok := toIdx.byID[id]
		if !ok || fromIdx.byID[id] != i {
			continue
		}
		// Identifier-matched sequence element: a collapse here is a list item.
		diffs = append(diffs, c.collectUnchanged(path.Append(sprintIdentifier(id)), from[i], to[toPos], true)...)
	}

	// Order-independent fallback for items without a usable identifier, mirroring
	// compareUnidentifiedItems (exact matches first, then positional remainder).
	diffs = append(diffs, c.collectUnchangedUnorderedItems(path, from, to, fromIdx.noID, toIdx.noID)...)

	return diffs
}
