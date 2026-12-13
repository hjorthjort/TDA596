package main

import (
	"errors"
	"math/big"
	"slices"
	"sync"
	"testing"
	"time"
)

type interruptedFingerLookup struct {
	*RPCService
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (s *interruptedFingerLookup) FindStep(a StepArgs, out *StepReply) error {
	if a.ID == "2" {
		var err error
		s.once.Do(func() {
			close(s.started)
			<-s.release
			err = errors.New("interrupted finger lookup")
		})
		if err != nil {
			return err
		}
	}
	return s.RPCService.FindStep(a, out)
}

func TestJoinFailurePreservesRoutingAndCanRetry(t *testing.T) {
	// With the new node at 0 and the existing node at 1, start 2 is
	// the first finger beyond the direct successor.
	peer := newNode(makeRef("", big.NewInt(1)), 1)
	gate := &interruptedFingerLookup{
		RPCService: &RPCService{N: peer},
		started:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	peer.SelfRef.Address = serveJoinRPC(t, gate)
	peer.create()
	release := sync.OnceFunc(func() { close(gate.release) })
	defer release()

	n := newNode(makeRef("joining", big.NewInt(0)), 1)
	n.create()
	client := openTestRPCClient(t, &RPCService{N: n})
	readState := func() StateReply {
		t.Helper()
		var state StateReply
		read := client.Go("RPCService.GetState", Empty{}, &state, nil)
		select {
		case result := <-read.Done:
			if result.Error != nil {
				t.Fatal(result.Error)
			}
		case <-time.After(time.Second):
			t.Fatal("GetState blocked during join")
		}
		return state
	}
	before := readState()
	checkUnchanged := func(stage string) {
		t.Helper()
		current := readState()
		if !slices.Equal(current.Successors, before.Successors) || !slices.Equal(current.Fingers, before.Fingers) {
			t.Fatalf("join changed routing state %s", stage)
		}
	}

	joined := make(chan error, 1)
	go func() { joined <- n.join(peer.SelfRef) }()
	select {
	case <-gate.started:
	case err := <-joined:
		t.Fatalf("join returned %v before looking up start 2", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for finger lookup")
	}
	checkUnchanged("during the finger lookup")
	release()
	if err := <-joined; err == nil {
		t.Fatal("join succeeded despite the finger lookup error")
	}
	checkUnchanged("after the lookup failed")

	if err := n.join(peer.SelfRef); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	state := readState()
	if !slices.Equal(state.Successors, []NodeRef{peer.SelfRef}) || state.Fingers[1] != peer.SelfRef {
		t.Fatalf("retry installed successors %v, finger 1 %v; want peer %v", state.Successors, state.Fingers[1], peer.SelfRef)
	}
	for i := 2; i <= m; i++ {
		if state.Fingers[i] != n.SelfRef {
			t.Fatalf("finger %d after retry = %v; want %v", i, state.Fingers[i], n.SelfRef)
		}
	}
}
