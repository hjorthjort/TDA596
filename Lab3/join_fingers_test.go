package main

import (
	"math/big"
	"net"
	"net/rpc"
	"slices"
	"testing"
)

func newFingerTestNode(t *testing.T, id *big.Int) *Node {
	t.Helper()
	n := newNode(makeRef("", id), 1)
	n.SelfRef.Address = serveJoinRPC(t, &RPCService{N: n})
	return n
}

func serveJoinRPC(t *testing.T, service any) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	server := rpc.NewServer()
	if err := server.RegisterName("RPCService", service); err != nil {
		t.Fatal(err)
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
	return ln.Addr().String()
}

func TestJoinSetsFingerTableImmediately(t *testing.T) {
	nearEnd := new(big.Int).Sub(hashMod, big.NewInt(8))
	halfway := new(big.Int).Lsh(big.NewInt(1), m-1)
	for _, tc := range []struct {
		name     string
		existing []*big.Int // clockwise from zero
		joining  *big.Int
	}{
		{
			name:     "singleton with fingers owned by the joiner",
			existing: []*big.Int{big.NewInt(7)},
			joining:  big.NewInt(3),
		},
		{
			name: "wrapped starts and exact node IDs",
			existing: []*big.Int{
				big.NewInt(0), big.NewInt(7), big.NewInt(9), big.NewInt(25),
				new(big.Int).Sub(halfway, big.NewInt(8)),
				new(big.Int).Add(nearEnd, big.NewInt(2)),
			},
			joining: nearEnd,
		},
		{
			name: "wrapped start owned by the joiner in a larger ring",
			existing: []*big.Int{
				big.NewInt(0), big.NewInt(9),
				new(big.Int).Add(halfway, big.NewInt(11)),
				new(big.Int).Add(halfway, big.NewInt(13)),
			},
			joining: new(big.Int).Add(halfway, big.NewInt(10)),
		},
		{
			name:     "first finger wraps to zero",
			existing: []*big.Int{big.NewInt(0), big.NewInt(1)},
			joining:  new(big.Int).Sub(hashMod, big.NewInt(1)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ring []*Node
			var members []NodeRef
			for _, id := range tc.existing {
				n := newFingerTestNode(t, id)
				ring = append(ring, n)
				members = append(members, n.SelfRef)
			}
			if len(ring) == 1 {
				ring[0].create()
			} else {
				for i, n := range ring {
					n.setSuccessors([]NodeRef{members[(i+1)%len(ring)]})
					pred := members[(i+len(ring)-1)%len(ring)]
					n.Predecessor = &pred
				}
			}

			joining := newFingerTestNode(t, tc.joining)
			if err := joining.join(ring[0].SelfRef); err != nil {
				t.Fatal(err)
			}
			var state StateReply
			if err := rpcCall(joining.SelfRef.Address, "GetState", Empty{}, &state); err != nil {
				t.Fatal(err)
			}
			if len(state.Fingers) != m+1 || state.Fingers[0] != (NodeRef{}) {
				t.Fatalf("want %d finger slots with slot 0 unused, got %v", m+1, state.Fingers)
			}
			members = append(members, joining.SelfRef)
			slices.SortFunc(members, func(a, b NodeRef) int { return a.id().Cmp(b.id()) })
			for i := 1; i <= m; i++ {
				start := new(big.Int).Lsh(big.NewInt(1), uint(i-1))
				start.Add(start, tc.joining).Mod(start, hashMod)
				owner := members[0]
				for _, member := range members {
					if member.id().Cmp(start) >= 0 {
						owner = member
						break
					}
				}
				if got := state.Fingers[i]; got != owner {
					t.Fatalf("finger[%d] at %x = %s, want %s", i, start, got.ID, owner.ID)
				}
				if i == 1 && (len(state.Successors) == 0 || state.Successors[0] != owner) {
					t.Fatalf("first successor = %v, want %v", state.Successors, owner)
				}
			}

			// Existing peers have yet to stabilize. Their own IDs are still routable.
			for _, peer := range ring {
				got, err := joining.find(peer.selfID(), joining.SelfRef)
				if err != nil || got != peer.SelfRef {
					t.Fatalf("lookup(%s) = %v, %v; want %v", peer.SelfRef.ID, got, err, peer.SelfRef)
				}
			}
			if len(ring) == 1 {
				// The singleton peer still points to itself on the first repair tick.
				joining.fingerNext = m - 1
				joining.fixFinger()
				if got := joining.FingerTable[m]; got != joining.SelfRef {
					t.Fatalf("repair changed self-owned finger[%d] to %s", m, got.ID)
				}
			}
		})
	}
}
