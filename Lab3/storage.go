package main

import (
	"errors"
	"fmt"
	"io/fs"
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
			rpcCall(succ.Address, "PutFile", file, &Empty{})
		}
	}
	return nil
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
	local := RPCService{N: n}
	for _, name := range state.Files {
		if !between(hashString(name), state.Predecessor.id(), n.selfID(), true) {
			continue
		}
		var file GetReply
		if err := rpcCall(succ.Address, "GetFile", GetArgs{Name: name}, &file); err != nil {
			return NodeRef{}, err
		}
		if !file.Found {
			return NodeRef{}, fmt.Errorf("%q missing at owner", name)
		}
		if err := local.PutFile(PutArgs{Name: name, Contents: file.Contents}, &Empty{}); err != nil {
			return NodeRef{}, err
		}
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
