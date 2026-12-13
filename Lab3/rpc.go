package main

import (
	"errors"
	"io/fs"
	"math/big"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type RPCService struct{ N *Node }

const DIAL_TIMEOUT = 1500 * time.Millisecond
const CALL_TIMEOUT = 2500 * time.Millisecond

func (s *RPCService) Ping(_ Empty, out *Empty) error {
	s.N.mu.RLock()
	defer s.N.mu.RUnlock()
	if len(s.N.Successors) == 0 {
		return errors.New("node is joining")
	}
	*out = Empty{}
	return nil
}

// FindStep returns the next node to contact in order to find the successor of the given identifier.
func (s *RPCService) FindStep(a StepArgs, out *StepReply) error {
	id, ok := new(big.Int).SetString(a.ID, 16)
	if !ok || id.Sign() < 0 || id.Cmp(hashMod) >= 0 {
		return errors.New("invalid identifier")
	}
	s.N.mu.RLock()
	defer s.N.mu.RUnlock()
	found, node, err := s.N.find_successor(id)
	if err != nil {
		return err
	}
	out.Found = found
	out.Node = node
	out.Successor = s.N.successorLocked()
	return nil
}

func (s *RPCService) GetPredecessor(_ Empty, out *PredReply) error {
	s.N.mu.RLock()
	defer s.N.mu.RUnlock()
	if s.N.Predecessor != nil {
		out.HasPredecessor = true
		out.Predecessor = *s.N.Predecessor
	}
	return nil
}

func (s *RPCService) Notify(a NotifyArgs, _ *Empty) error {
	if !a.Candidate.valid() {
		return errors.New("invalid candidate")
	}
	n := s.N
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.leaving || (a.JoinRevision != 0 && a.JoinRevision != n.revision) {
		return errors.New("successor changed during join")
	}
	if n.Predecessor == nil || between(a.Candidate.id(), n.Predecessor.id(), n.selfID(), false) {
		candidate := a.Candidate
		n.Predecessor = &candidate
		n.revision++
	} else if a.JoinRevision != 0 && !same(*n.Predecessor, a.Candidate) {
		return errors.New("successor no longer owns the joining range")
	}
	return nil
}

// GetState returns the current state of the node, including its self-reference, successor list, predecessor, finger table, and stored files.
func (s *RPCService) GetState(_ Empty, out *StateReply) error {
	n := s.N
	n.mu.RLock()
	defer n.mu.RUnlock()
	out.Self = n.SelfRef
	out.Revision = n.revision
	out.Successors = append([]NodeRef(nil), n.Successors...)
	out.Fingers = append([]NodeRef(nil), n.FingerTable...)
	if n.Predecessor != nil {
		p := *n.Predecessor
		out.Predecessor = &p
	}
	for name := range n.Files {
		out.Files = append(out.Files, name)
	}
	sort.Strings(out.Files)
	return nil
}

func (s *RPCService) GetSuccessors(_ Empty, out *SuccessorsReply) error {
	n := s.N
	n.mu.RLock()
	defer n.mu.RUnlock()
	if len(n.Successors) == 0 {
		return errors.New("node is joining")
	}
	out.Successors = append([]NodeRef(nil), n.Successors...)
	return nil
}

func (s *RPCService) PutFile(a PutArgs, _ *Empty) error {
	if !filepath.IsLocal(a.Name) || a.Name == "." || filepath.Base(a.Name) != a.Name {
		return errors.New("invalid file name")
	}
	n := s.N
	tmpFile, err := os.CreateTemp(filepath.Join(n.disk.Name(), tempDir), "")
	if err != nil {
		return err
	}
	tmpName := filepath.Join(tempDir, filepath.Base(tmpFile.Name()))
	defer n.disk.Remove(tmpName)
	if _, err := tmpFile.WriteString(a.Contents); err != nil {
		tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	if a.IfRevision != 0 && a.IfRevision != n.revision {
		return errors.New("destination changed during copy")
	}
	if a.Owner.valid() {
		if n.leaving {
			return errors.New("node is leaving")
		}
		if n.ownsFileLocked(a.Name) != same(a.Owner, n.SelfRef) {
			return errors.New("file owner changed during store")
		}
	}
	if err := n.disk.Rename(tmpName, a.Name); err != nil {
		return err
	}
	n.Files[a.Name] = struct{}{}
	n.revision++
	return nil
}

func (s *RPCService) GetFile(a GetArgs, out *GetReply) error {
	s.N.mu.RLock()
	defer s.N.mu.RUnlock()
	*out = GetReply{Revision: s.N.revision}
	if a.OwnedOnly && !s.N.ownsFileLocked(a.Name) {
		return errors.New("file owner changed during copy")
	}
	if _, ok := s.N.Files[a.Name]; !ok {
		return nil
	}
	data, err := s.N.disk.ReadFile(a.Name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	out.Contents = string(data)
	out.Found = true
	return nil
}

func rpcCall(address, method string, args, reply any) error {
	conn, err := net.DialTimeout("tcp", address, DIAL_TIMEOUT)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(CALL_TIMEOUT)); err != nil {
		return err
	}
	client := rpc.NewClient(conn)
	defer client.Close()
	return client.Call("RPCService."+method, args, reply)
}

func (n *Node) startListener() error {
	ln, err := net.Listen("tcp", n.SelfRef.Address)
	if err != nil {
		return err
	}
	server := rpc.NewServer()
	if err := server.RegisterName("RPCService", &RPCService{N: n}); err != nil {
		ln.Close()
		return err
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go server.ServeConn(conn)
		}
	}()
	return nil
}
