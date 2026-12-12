package main

import (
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

	var reply Empty
	if same(owner, n.SelfRef) {
		var ignored Empty
		// Replicate the file to all valid successors
		var seenOnce = make(map[string]bool)
		for _, succ := range n.Successors {
			if succ.valid() && !seenOnce[succ.Address] && !same(succ, n.SelfRef) {
				rpcCall(succ.Address, "PutFile", PutArgs{Name: name, Contents: string(data)}, &ignored)
				seenOnce[succ.Address] = true
			}
		}
		return (&RPCService{N: n}).PutFile(PutArgs{Name: name, Contents: string(data)}, &reply)
	}

	var state SuccessorsReply
	if err := rpcCall(owner.Address, "GetSuccessors", Empty{}, &state); err != nil {
		return err
	}

	var seenOnce = make(map[string]bool)
	for _, succ := range state.Successors {
		if succ.valid() && !same(succ, owner) && !seenOnce[succ.Address] {
			var ignored Empty
			rpcCall(succ.Address, "PutFile", PutArgs{Name: name, Contents: string(data)}, &ignored)
			seenOnce[succ.Address] = true
		}
	}
	return rpcCall(owner.Address, "PutFile", PutArgs{Name: name, Contents: string(data)}, &reply)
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
