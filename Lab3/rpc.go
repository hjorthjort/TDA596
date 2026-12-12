package main

import (
	"errors"
	"math/big"
	"net"
	"net/rpc"
	"path/filepath"
	"sort"
	"time"
)

type RPCService struct{ N *Node }

const DIAL_TIMEOUT = 1500 * time.Millisecond
const CALL_TIMEOUT = 2500 * time.Millisecond

// GetReply is the reply type for the GetFile RPC method.
func (s *RPCService) Ping(_ Empty, out *Empty) error {
	*out = Empty{}
	return nil
}

// FindStep returns the next node to contact in order to find the successor of the given identifier.
func (s *RPCService) FindStep(a StepArgs, out *StepReply) error {
	id, ok := new(big.Int).SetString(a.ID, 16)
	if !ok || id.Sign() < 0 || id.Cmp(hashMod) >= 0 {
		return errors.New("invalid identifier")
	}
	found, node, err := s.N.find_successor(id)
	if err != nil {
		return err
	}
	out.Found = found
	out.Node = node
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
	if n.Predecessor == nil || between(a.Candidate.id(), n.Predecessor.id(), n.selfID(), false) {
		candidate := a.Candidate
		n.Predecessor = &candidate
	}
	return nil
}

// GetState returns the current state of the node, including its self-reference, successor list, predecessor, finger table, and stored files.
func (s *RPCService) GetState(_ Empty, out *StateReply) error {
	n := s.N
	n.mu.RLock()
	defer n.mu.RUnlock()
	out.Self = n.SelfRef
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

func (s *RPCService) GetSuccessors(a Empty, out *SuccessorsReply) error {
	n := s.N
	n.mu.RLock()
	defer n.mu.RUnlock()
	out.Successors = append([]NodeRef(nil), n.Successors...)
	return nil
}

// TODO(hjort): Store files on disk.
func (s *RPCService) PutFile(a PutArgs, _ *Empty) error {
	if a.Name == "" || filepath.Base(a.Name) != a.Name {
		return errors.New("invalid file name")
	}
	s.N.mu.Lock()
	s.N.Files[a.Name] = a.Contents
	s.N.mu.Unlock()
	return nil
}

func (s *RPCService) GetFile(a GetArgs, out *GetReply) error {
	s.N.mu.RLock()
	defer s.N.mu.RUnlock()
	out.Contents, out.Found = s.N.Files[a.Name]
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
