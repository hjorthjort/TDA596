package main

import "time"

func (n *Node) stabilize() {
	// Stabilize the successor list by checking what successors are alive and update the list accordingly.
	n.repairSuccessorList()

	n.mu.RLock()
	succ := n.successorLocked()
	n.mu.RUnlock()

	var pred PredReply
	if err := rpcCall(succ.Address, "GetPredecessor", Empty{}, &pred); err != nil {
		return
	}

	if pred.HasPredecessor && pred.Predecessor.valid() && between(pred.Predecessor.id(), n.selfID(), succ.id(), false) {
		succ = pred.Predecessor
		n.mu.Lock()
		n.Successors[0] = succ
		n.mu.Unlock()
		n.repairSuccessorList()
	}

	var ignored Empty
	if err := rpcCall(succ.Address, "Notify", NotifyArgs{Candidate: n.SelfRef}, &ignored); err != nil {
		return
	}
	n.repairReplicas()
}

func (n *Node) repairReplicas() {
	var state StateReply
	if err := (&RPCService{N: n}).GetState(Empty{}, &state); err != nil || state.Predecessor == nil {
		return
	}

	// Remember successful copies while a peer stays in the successor list.
	copied := make(map[NodeRef]uint64)
	for _, succ := range state.Successors {
		if same(succ, n.SelfRef) {
			continue
		}
		if n.replicated[succ] == state.Revision || copyRange(state, succ, n.selfID()) == nil {
			copied[succ] = state.Revision
		}
	}
	n.replicated = copied
}

func (n *Node) repairSuccessorList() {
	n.mu.RLock()
	old := append([]NodeRef(nil), n.Successors...)
	n.mu.RUnlock()
	alive := make([]NodeRef, 0, n.SuccessorN)

	// Check which successors are alive by contacting them and retrieving their state. If a successor is alive, add it to the alive list along with its successors.
	for _, candidate := range old {
		var state SuccessorsReply
		if err := rpcCall(candidate.Address, "GetSuccessors", Empty{}, &state); err == nil {
			alive = append(alive, candidate)
			alive = append(alive, state.Successors...)
			break
		}
	}

	if len(alive) == 0 {
		alive = []NodeRef{n.SelfRef}
	}
	n.setSuccessors(alive)
}

func (n *Node) fixFinger() {
	n.fingerNext++
	if n.fingerNext > m {
		n.fingerNext = 1
	}

	i := n.fingerNext
	id := jump(n.selfID(), i)
	succ, err := n.find(id, n.SelfRef)
	if err == nil && !between(succ.id(), n.selfID(), id, false) {
		n.mu.Lock()
		n.FingerTable[i] = succ
		n.mu.Unlock()
	}
}

// checkPredecessor checks if the predecessor is alive by sending a Ping RPC. If the predecessor does not respond, it is set to nil.
func (n *Node) checkPredecessor() {
	var pong Empty
	n.mu.RLock()
	pred := n.Predecessor
	n.mu.RUnlock()
	if pred != nil && pred.valid() && rpcCall(pred.Address, "Ping", Empty{}, &pong) != nil {
		n.mu.Lock()
		if n.Predecessor == pred {
			n.Predecessor = nil
			n.revision++
		}
		n.mu.Unlock()
	}
}

func (n *Node) maintenance(ts, tff, tcp time.Duration) {
	go func() {
		ticker := time.NewTicker(ts)
		defer ticker.Stop()
		for range ticker.C {
			n.stabilize()
		}
	}()
	go func() {
		ticker := time.NewTicker(tff)
		defer ticker.Stop()
		for range ticker.C {
			n.fixFinger()
		}
	}()
	go func() {
		ticker := time.NewTicker(tcp)
		defer ticker.Stop()
		for range ticker.C {
			n.checkPredecessor()
		}
	}()
}
