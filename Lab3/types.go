package main

import (
	"fmt"
	"math/big"
)

// Information needed to indentify and contact a Chord node
type NodeRef struct {
	// Concatenation of ip and port: "<IP>:<Port>"
	Address string
	ID      string // Hexadecimal representation of the node's ID
}

func (r NodeRef) valid() bool { return r.Address != "" && r.ID != "" }

func (r NodeRef) id() *big.Int {
	v, ok := new(big.Int).SetString(r.ID, 16)
	if !ok {
		return new(big.Int)
	}
	return v
}

func makeRef(address string, id *big.Int) NodeRef {
	return NodeRef{Address: address, ID: fmt.Sprintf("%040x", id)}
}

func same(a, b NodeRef) bool {
	return a.valid() && b.valid() && a.Address == b.Address && a.ID == b.ID
}

type StepArgs struct {
	ID string
}

type StepReply struct {
	Found     bool
	Node      NodeRef
	Successor NodeRef
}

type PredReply struct {
	HasPredecessor bool
	Predecessor    NodeRef
}

type NotifyArgs struct {
	Candidate    NodeRef
	JoinRevision uint64 // nonzero when confirming a join after its files were copied
}

type Empty struct{}

type StateReply struct {
	Revision    uint64
	Self        NodeRef
	Successors  []NodeRef
	Predecessor *NodeRef
	Fingers     []NodeRef
	Files       []string
}

type PutArgs struct {
	Name, Contents string
	Owner          NodeRef
	IfRevision     uint64 // reject a delayed copy if the destination has changed
}

type GetArgs struct {
	Name      string
	OwnedOnly bool // a replica transfer must read from the current owner
}

type GetReply struct {
	Revision uint64
	Found    bool
	Contents string
}

type SuccessorsReply struct {
	Successors []NodeRef
}
