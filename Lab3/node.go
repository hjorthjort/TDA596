package main

import (
	"log/slog"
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
	revision    uint64 // changes when local files or the owned range change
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

func (n *Node) ownsFileLocked(name string) bool {
	if n.Predecessor == nil {
		return len(n.Successors) > 0 && same(n.successorLocked(), n.SelfRef)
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

func (n *Node) quit() {
	n.mu.RLock()
	successor := n.successorLocked()
	if same(successor, n.SelfRef) {
		n.mu.RUnlock()
		return
	}
	var files []string
	for name := range n.Files {
		if n.ownsFileLocked(name) {
			files = append(files, name)
		}
	}
	n.mu.RUnlock()

	service := RPCService{N: n}
	for _, name := range files {
		// Read file locally
		var file GetReply
		if err := service.GetFile(GetArgs{Name: name}, &file); err != nil {
			slog.Debug("Error reading file for handoff", "name", name, "error", err)
			continue
		}
		// Send it to successor for storage.
		if file.Found {
			var reply Empty
			rpcCall(successor.Address, "PutFile", PutArgs{Name: name, Contents: file.Contents, Owner: n.SelfRef}, &reply)
		}
	}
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
