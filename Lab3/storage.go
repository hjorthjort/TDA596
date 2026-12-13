package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
)

const tempDir = ".tmp"

func (n *Node) openStorage(baseDir string) error {
	dir := filepath.Join(baseDir, "db-"+n.selfID().String())
	if err := os.MkdirAll(filepath.Join(dir, tempDir), 0700); err != nil {
		return err
	}

	disk, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(disk.FS(), ".")
	if err != nil {
		disk.Close()
		return err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			n.Files[entry.Name()] = struct{}{}
		}
	}
	n.disk = disk
	return nil
}

func (n *Node) storeFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	owner, err := n.find(hashString(name), n.SelfRef)
	if err != nil {
		return err
	}

	var state SuccessorsReply
	if err := rpcCall(owner.Address, "GetSuccessors", Empty{}, &state); err != nil {
		return err
	}
	file := PutArgs{Name: name, Contents: string(data), Owner: owner}
	if err := rpcCall(owner.Address, "PutFile", file, &Empty{}); err != nil {
		return err
	}
	for _, succ := range state.Successors {
		if !same(succ, owner) {
			copyReplica(owner, succ, name) // stabilization retries failed copies
		}
	}
	return nil
}

func copyReplica(owner, target NodeRef, name string) error {
	// Read the destination first so a delayed copy cannot overwrite a newer write.
	var replica, file GetReply
	if err := rpcCall(target.Address, "GetFile", GetArgs{Name: name}, &replica); err != nil {
		return err
	}
	if err := rpcCall(owner.Address, "GetFile", GetArgs{Name: name, OwnedOnly: true}, &file); err != nil {
		return err
	}
	if !file.Found {
		return fmt.Errorf("%q missing at owner", name)
	}
	if replica.Found && replica.Contents == file.Contents {
		return nil
	}
	put := PutArgs{Name: name, Contents: file.Contents, Owner: owner, IfRevision: replica.Revision}
	return rpcCall(target.Address, "PutFile", put, &Empty{})
}

// A joining node takes (predecessor, self] from its successor.
func (n *Node) takeOwnership(succ NodeRef) (NodeRef, error) {
	var state StateReply
	if err := rpcCall(succ.Address, "GetState", Empty{}, &state); err != nil {
		return NodeRef{}, err
	}
	if state.Predecessor == nil && len(state.Successors) > 0 && same(state.Successors[0], succ) {
		state.Predecessor = &succ // singleton before its first stabilization
	}
	if state.Predecessor == nil || !between(n.selfID(), state.Predecessor.id(), succ.id(), false) {
		return NodeRef{}, errors.New("successor does not own the joining range")
	}
	if err := copyRange(state, n.SelfRef, n.selfID()); err != nil {
		return NodeRef{}, err
	}
	args := NotifyArgs{Candidate: n.SelfRef, JoinRevision: state.Revision}
	if err := rpcCall(succ.Address, "Notify", args, &Empty{}); err != nil {
		// The successor might have accepted us before its reply was lost.
		var current PredReply
		if rpcCall(succ.Address, "GetPredecessor", Empty{}, &current) != nil || !same(current.Predecessor, n.SelfRef) {
			return NodeRef{}, err
		}
	}
	return *state.Predecessor, nil
}

// Copy the owner's files in (predecessor, end] to target.
func copyRange(state StateReply, target NodeRef, end *big.Int) error {
	start := state.Predecessor.id()
	var err error
	for _, name := range state.Files {
		if !between(hashString(name), start, end, true) {
			continue
		}
		if copyErr := copyReplica(state.Self, target, name); copyErr != nil {
			err = errors.Join(err, fmt.Errorf("copy %q: %w", name, copyErr))
		}
	}
	return err
}

func (n *Node) lookupFile(name string) (NodeRef, string, error) {
	owner, err := n.find(hashString(name), n.SelfRef)
	if err != nil {
		return NodeRef{}, "", err
	}
	var got GetReply
	if same(owner, n.SelfRef) {
		err = (&RPCService{N: n}).GetFile(GetArgs{Name: name}, &got)
	} else {
		err = rpcCall(owner.Address, "GetFile", GetArgs{Name: name}, &got)
	}
	if err != nil {
		return owner, "", err
	}
	if !got.Found {
		return owner, "", os.ErrNotExist
	}
	return owner, got.Contents, nil
}
