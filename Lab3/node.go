package main

import (
	"errors"
	"math/big"
	"os"
	"sync"
)

// The state of a Chord node
type Node struct {
	mu          sync.RWMutex
	SelfRef     NodeRef
	Successors  []NodeRef
	Predecessor *NodeRef
	FingerTable []NodeRef // index 0 intentionally unused; entries 1..160
	Files       map[string]struct{}
	disk        *os.Root
	revision    uint64             // changes when local files or the owned range change
	replicated  map[NodeRef]uint64 // last revision copied to each successor by stabilize
	leaving     bool
	SuccessorN  int
	fingerNext  int
}

// Create a new Node with the given self-reference and successor list length
func newNode(self NodeRef, successorCount int) *Node {
	return &Node{SelfRef: self, SuccessorN: successorCount, revision: 1,
		Successors: make([]NodeRef, 0, successorCount), FingerTable: make([]NodeRef, m+1), Files: make(map[string]struct{})}
}

func (n *Node) selfID() *big.Int {
	return n.SelfRef.id()
}

func (n *Node) isOwnSuccessorLocked() bool {
	return len(n.Successors) > 0 && same(n.successorLocked(), n.SelfRef)
}

func (n *Node) ownsFileLocked(name string) bool {
	if n.Predecessor == nil {
		return n.isOwnSuccessorLocked()
	}
	return between(hashString(name), n.Predecessor.id(), n.selfID(), true)
}

// Return the first valid successor, or self if none are valid
func (n *Node) successorLocked() NodeRef {
	if len(n.Successors) > 0 && n.Successors[0].valid() {
		return n.Successors[0]
	}
	return n.SelfRef
}

func (n *Node) create() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Predecessor = nil
	n.Successors = []NodeRef{n.SelfRef}
	for i := 1; i <= m; i++ {
		n.FingerTable[i] = n.SelfRef
	}
}

func (n *Node) quit() error {
	var state StateReply
	if err := (&RPCService{N: n}).GetState(Empty{}, &state); err != nil {
		return err
	}
	if len(state.Successors) == 0 || same(state.Successors[0], n.SelfRef) {
		if state.Predecessor != nil && !same(*state.Predecessor, n.SelfRef) {
			return errors.New("waiting for a successor to hand files to")
		}
		return nil
	}
	if state.Predecessor == nil {
		return errors.New("waiting for predecessor to determine file ownership")
	}
	successor := state.Successors[0]
	if err := copyRange(state, successor, n.selfID()); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.revision != state.Revision || !same(successor, n.successorLocked()) {
		return errors.New("files or successor changed during handoff; retry Quit")
	}
	n.leaving = true
	return nil
}

// Set the successor list to the given list, removing duplicates and invalid entries
func (n *Node) setSuccessors(list []NodeRef) {
	out := make([]NodeRef, 0, n.SuccessorN)
	seen := map[string]bool{}
	for _, r := range list {
		if !r.valid() || seen[r.Address] {
			continue
		}
		seen[r.Address] = true
		out = append(out, r)
		if len(out) == n.SuccessorN {
			break
		}
	}

	if len(out) == 0 {
		out = []NodeRef{n.SelfRef}
	}

	n.mu.Lock()
	n.Successors = out
	n.FingerTable[1] = out[0]
	n.mu.Unlock()
}
