package main

import (
	"errors"
	"math/big"
	"slices"
)

var maxSteps = 160 // Maximum number of steps to take when searching for a successor

// Ask node n to find the successor of id or a better node to continue the search with
func (n *Node) find_successor(id *big.Int) (bool, NodeRef, error) {
	// A stale finger can reach us mid-join. Let the caller try its fallback successor.
	if len(n.Successors) == 0 {
		return false, NodeRef{}, errors.New("node is joining")
	}
	if between(id, n.selfID(), n.successorLocked().id(), true) {
		return true, n.successorLocked(), nil
	} else {
		return false, n.closest_preceding_node(id), nil
	}
}

// Search the local table for the highest predecessor of id
func (n *Node) closest_preceding_node(id *big.Int) NodeRef {
	// Check the finger table for the closest preceding node
	for i := m; i >= 1; i-- {
		finger := n.FingerTable[i]
		if finger.valid() && between(finger.id(), n.selfID(), id, false) {
			return finger
		}
	}

	// Go through the successor list to find a valid node that precedes id
	for _, succ := range slices.Backward(n.Successors) {
		if succ.valid() && between(succ.id(), n.selfID(), id, false) {
			return succ
		}
	}
	return n.successorLocked()
}

// Find the successor of id
func (n *Node) find(id *big.Int, start NodeRef) (NodeRef, error) {
	found, nextNode := false, start
	var fallback NodeRef

	//found, finger, _ = n.find_successor(id)

	i := 0
	for !found && i < maxSteps {
		var err error
		var stepReply StepReply
		if err = rpcCall(nextNode.Address, "FindStep", StepArgs{ID: id.Text(16)}, &stepReply); err != nil {
			// A stale finger can point to a departed node. Try the previous peer's successor.
			if fallback.valid() && !same(fallback, nextNode) {
				nextNode = fallback
				i++
				continue
			}
			// Timeouted or call crashed, try the next best finger in the finger table
			//index := slices.Index(n.FingerTable, finger) - 1
			//if index > 0 {
			//	nextNode = n.FingerTable[index]
			//	i = 0
			//	continue
			//}

			//index = slices.Index(n.Successors, finger) - 1
			//if index > 0 {
			//	nextNode = n.Successors[index]
			//	i = 0
			//	continue
			//}

			return NodeRef{}, errors.New("could not found the key")
		}
		found, nextNode = stepReply.Found, stepReply.Node
		fallback = stepReply.Successor
		i++
	}

	if !found {
		return NodeRef{}, errors.New("max steps exceeded in find")
	}

	return nextNode, nil
}

func (n *Node) join(bootstrap NodeRef) error {
	self := n.selfID()
	fingers := make([]NodeRef, m+1)
	for i := 1; i <= m; i++ {
		start := jump(self, i)
		if i > 1 && between(start, self, fingers[i-1].id(), true) {
			fingers[i] = fingers[i-1]
			continue
		}
		owner, err := n.find(start, bootstrap)
		if err != nil {
			return err
		}
		// If the old ring's answer passes us clockwise from start, we now own it.
		if between(owner.id(), self, start, false) {
			owner = n.SelfRef
		}
		fingers[i] = owner
	}
	pred, err := n.takeOwnership(fingers[1])
	if err != nil {
		return err
	}
	n.mu.Lock()
	n.Predecessor = &pred
	n.Successors = []NodeRef{fingers[1]}
	n.FingerTable = fingers
	n.mu.Unlock()
	return nil
}
