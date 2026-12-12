package main

import (
	"cmp"
	"slices"
)

type diagnosis struct {
	Kind   string   `json:"kind"`
	Ring   int      `json:"ring,omitempty"`
	Target *nodeRef `json:"target,omitempty"`
}

// diagnose follows the first successor reported by each peer in this snapshot.
// Each chain either closes a cycle, ends at an empty slot, or leaves the scan.
func diagnose(nodes []*nodeState) int {
	observed := make(map[nodeRef]*nodeState, len(nodes))
	for _, node := range nodes {
		observed[node.Self] = node
	}

	next := make(map[*nodeState]*nodeState, len(observed))
	incoming := make(map[*nodeState]int, len(observed))
	for _, node := range observed {
		node.Diagnosis = diagnosis{}
		if len(node.Successors) == 0 || node.Successors[0].Address == "" || node.Successors[0].ID == "" {
			node.Diagnosis = diagnosis{Kind: "missing", Target: &node.Self}
			continue
		}
		target := &node.Successors[0]
		peer := observed[*target]
		if peer == nil {
			node.Diagnosis = diagnosis{Kind: "unresolved", Target: target}
			continue
		}
		next[node] = peer
		incoming[peer]++
	}

	// Removing peers with no incoming edge leaves exactly the closed cycles.
	var removed []*nodeState
	for _, node := range observed {
		if incoming[node] == 0 {
			removed = append(removed, node)
		}
	}
	for i := 0; i < len(removed); i++ {
		if peer := next[removed[i]]; peer != nil {
			incoming[peer]--
			if incoming[peer] == 0 {
				removed = append(removed, peer)
			}
		}
	}

	var members []*nodeState
	for node, count := range incoming {
		if count > 0 {
			members = append(members, node)
		}
	}
	// Number each ring by its lowest member ID, independent of discovery order.
	slices.SortFunc(members, func(a, b *nodeState) int {
		return cmp.Or(cmp.Compare(a.Self.ID, b.Self.ID), cmp.Compare(a.Self.Address, b.Self.Address))
	})
	rings := 0
	for _, node := range members {
		if node.Diagnosis.Ring != 0 {
			continue
		}
		rings++
		result := diagnosis{Kind: "ring", Ring: rings}
		if next[node] == node && len(observed) > 1 {
			result.Kind = "singleton"
		}
		for peer := node; peer.Diagnosis.Ring == 0; peer = next[peer] {
			peer.Diagnosis = result
		}
	}

	// In reverse removal order, every successor already knows its outcome.
	for _, node := range slices.Backward(removed) {
		if peer := next[node]; peer != nil {
			node.Diagnosis = peer.Diagnosis
			if node.Diagnosis.Ring != 0 {
				node.Diagnosis.Kind = "tail"
			}
		}
	}
	for _, node := range nodes {
		node.Diagnosis = observed[node.Self].Diagnosis
	}
	return rings
}
