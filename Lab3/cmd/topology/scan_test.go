package main

import (
	"context"
	"net"
	"net/rpc"
	"reflect"
	"testing"
	"time"
)

// PeerReply mirrors the GetState reply sent by a Chord peer.
type PeerReply struct {
	Self        nodeRef
	Predecessor *nodeRef
	Successors  []nodeRef
	Fingers     []nodeRef
	Files       []string
}

type testService struct{ reply PeerReply }

func (s testService) GetState(_ struct{}, out *PeerReply) error {
	*out = s.reply
	return nil
}

func TestScan(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	self := nodeRef{Address: listener.Addr().String(), ID: "0000000000000000000000000000000000000001"}
	other := nodeRef{Address: "127.0.0.1:4170", ID: "0000000000000000000000000000000000000002"}
	reply := PeerReply{
		Self: self, Predecessor: &other, Successors: []nodeRef{other, self},
		Fingers: []nodeRef{{}, other, {}, self, self}, Files: []string{"example.txt"},
	}
	server := rpc.NewServer()
	if err := server.RegisterName("RPCService", testService{reply}); err != nil {
		t.Fatal(err)
	}
	go func() {
		if conn, err := listener.Accept(); err == nil {
			server.ServeConn(conn)
		}
	}()
	s := scan(t.Context(), "127.0.0.1", port, port)
	want := nodeState{
		Self: self, Predecessor: &other, Successors: reply.Successors, Fingers: reply.Fingers,
		Files: reply.Files, FileRoles: map[string]string{"example.txt": "primary"},
		Diagnosis: diagnosis{Kind: "unresolved", Target: &other},
	}
	if s.RingCount != 0 || len(s.Nodes) != 1 || !reflect.DeepEqual(*s.Nodes[0], want) {
		t.Fatalf("unexpected routing state: %+v", s.Nodes)
	}
	listener.Close()
	empty := scan(t.Context(), "127.0.0.1", port, port)
	if empty.Nodes == nil || len(empty.Nodes) != 0 {
		t.Fatalf("expected empty list for closed port, got %+v", empty.Nodes)
	}
}

func TestScanCancelsUnresponsivePort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	port := listener.Addr().(*net.TCPAddr).Port
	done := make(chan snapshot, 1)
	go func() {
		done <- scan(ctx, "127.0.0.1", port, port)
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	select {
	case s := <-done:
		if len(s.Nodes) != 0 {
			t.Fatalf("unresponsive port returned a node: %+v", s.Nodes)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("canceled scan is still waiting for a reply")
	}
}
