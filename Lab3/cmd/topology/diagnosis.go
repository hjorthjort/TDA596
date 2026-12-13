package main

import (
	"cmp"
	"crypto/sha1"
	"fmt"
	"math/big"
	"slices"
)

// Hash each filename once per scan, including copies with unknown ownership.
func classifyFiles(nodes []*nodeState) map[string]string {
	keys := make(map[string]string)
	for _, node := range nodes {
		for _, name := range node.Files {
			if _, exists := keys[name]; !exists {
				keys[name] = fmt.Sprintf("%x", sha1.Sum([]byte(name)))
			}
		}
		node.FileRoles = fileRoles(node, keys)
	}
	return keys
}

// Mirror Node.ownsFileLocked using the holder's own snapshot. A partial scan
// can omit the primary, so the first visible copy need not own the key.
func fileRoles(node *nodeState, keys map[string]string) map[string]string {
	if len(node.Files) == 0 {
		return nil
	}
	pred := node.Predecessor
	if pred == nil {
		if len(node.Successors) == 0 || node.Successors[0] != node.Self {
			return nil // No ownership interval until the predecessor is known.
		}
		pred = &node.Self // A new single-node ring owns the whole keyspace.
	}
	start, startOK := new(big.Int).SetString(pred.ID, 16)
	end, endOK := new(big.Int).SetString(node.Self.ID, 16)
	if !startOK || !endOK || start.Sign() < 0 || end.Sign() < 0 || start.BitLen() > 160 || end.BitLen() > 160 {
		return nil
	}

	// Fixed-width hex strings sort in the same order as the 160-bit integers.
	startID, endID := fmt.Sprintf("%040x", start), fmt.Sprintf("%040x", end)
	roles := make(map[string]string, len(node.Files))
	for _, name := range node.Files {
		key := keys[name]
		// Chord assigns (predecessor, self] to this node, including wraparound.
		afterStart, throughEnd := key > startID, key <= endID
		owns := afterStart && throughEnd
		if startID >= endID {
			owns = afterStart || throughEnd
		}
		if owns {
			roles[name] = "primary"
		} else {
			roles[name] = "replica"
		}
	}
	return roles
}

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
