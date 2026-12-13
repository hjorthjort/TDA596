package main

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"
)

func startHandoffTestNode(t *testing.T, idFilename string) *Node {
	t.Helper()
	n := newFingerTestNode(t, hashString(idFilename))
	if err := n.openStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.disk.Close() })
	return n
}

func TestLookupWithDepartedFinger(t *testing.T) {
	// Node 30 left. The successor chain has recovered, but 10 still has a finger to 30.
	a := newFingerTestNode(t, big.NewInt(10))
	b := newFingerTestNode(t, big.NewInt(20))
	c := newFingerTestNode(t, big.NewInt(40))
	a.setSuccessors([]NodeRef{b.SelfRef})
	b.setSuccessors([]NodeRef{c.SelfRef})
	c.setSuccessors([]NodeRef{a.SelfRef})
	a.FingerTable[5] = makeRef("127.0.0.1:0", big.NewInt(30))

	owner, err := a.find(big.NewInt(35), a.SelfRef)
	if err != nil || owner != c.SelfRef {
		t.Fatalf("find(35) = %v, %v; want %v", owner, err, c.SelfRef)
	}
}

func TestRejoinWithStaleFinger(t *testing.T) {
	// The ring has stabilized without 30, but 10's finger for 26 still points
	// to 30. Its listener is back up when it looks up its first finger at 31.
	a := newFingerTestNode(t, big.NewInt(10))
	b := newFingerTestNode(t, big.NewInt(20))
	restarting := newFingerTestNode(t, big.NewInt(30))
	a.setSuccessors([]NodeRef{b.SelfRef})
	b.setSuccessors([]NodeRef{a.SelfRef})
	a.Predecessor = &b.SelfRef
	b.Predecessor = &a.SelfRef
	a.FingerTable[5] = restarting.SelfRef

	if err := restarting.join(a.SelfRef); err != nil {
		t.Fatal(err)
	}
	if got := restarting.Successors; len(got) != 1 || got[0] != a.SelfRef {
		t.Fatalf("successors after rejoin = %v, want [%v]", got, a.SelfRef)
	}
}

func TestJoinCopiesOwnedFiles(t *testing.T) {
	old := startHandoffTestNode(t, "golf.txt")
	old.create()
	// The range (golf, echo] wraps around zero. Foxtrot is on the high side.
	moved := []string{"foxtrot.txt", "echo.txt"}
	for _, name := range append(moved, "golf.txt") {
		if err := (&RPCService{N: old}).PutFile(PutArgs{Name: name, Contents: "bytes of " + name}, &Empty{}); err != nil {
			t.Fatal(err)
		}
	}
	joining := startHandoffTestNode(t, "echo.txt")
	if err := joining.join(old.SelfRef); err != nil {
		t.Fatal(err)
	}
	if _, err := joining.disk.Stat("golf.txt"); !os.IsNotExist(err) {
		t.Errorf("expected golf.txt outside joining range, stat returned %v", err)
	}
	joining.stabilize()
	old.stabilize()
	for _, name := range moved {
		owner, contents, err := old.lookupFile(name)
		if err != nil || !same(owner, joining.SelfRef) || contents != "bytes of "+name {
			t.Errorf("Lookup(%q) = %v, %q, %v; want joining node with original bytes", name, owner, contents, err)
		}
		if data, err := old.disk.ReadFile(name); err != nil || string(data) != contents {
			t.Errorf("old owner's copy of %q = %q, %v", name, data, err)
		}
	}
}

func TestRetryFailedHandoff(t *testing.T) {
	for _, action := range []string{"stabilize", "quit"} {
		t.Run(action, func(t *testing.T) {
			const name = "owner.txt"
			owner := startHandoffTestNode(t, name)
			owner.create()
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := owner.storeFile(path); err != nil {
				t.Fatal(err)
			}
			succ := startHandoffTestNode(t, "successor.txt")
			if err := succ.join(owner.SelfRef); err != nil {
				t.Fatal(err)
			}

			// Block the replica write until the successor list has settled.
			if err := succ.disk.Mkdir(name, 0700); err != nil {
				t.Fatal(err)
			}
			owner.stabilize()
			succ.stabilize()
			if action == "quit" && owner.quit() == nil {
				t.Fatal("quit succeeded despite a failed file transfer")
			}
			if err := succ.disk.Remove(name); err != nil {
				t.Fatal(err)
			}
			if action == "stabilize" {
				owner.stabilize()
			} else if err := owner.quit(); err != nil {
				t.Fatal(err)
			}
			if data, err := succ.disk.ReadFile(name); err != nil || string(data) != "original" {
				t.Fatalf("successor has %q, %v; want original contents", data, err)
			}
		})
	}
}

func TestRejectStaleTransfers(t *testing.T) {
	owner := openTestStore(t, t.TempDir())
	owner.N.create()
	var before StateReply
	if err := owner.GetState(Empty{}, &before); err != nil {
		t.Fatal(err)
	}
	const name = "new.txt"
	if err := owner.PutFile(PutArgs{Name: name, Contents: "new"}, &Empty{}); err != nil {
		t.Fatal(err)
	}
	candidate := makeRef("localhost:4171", hashString(name))
	if err := owner.Notify(NotifyArgs{Candidate: candidate, JoinRevision: before.Revision}, &Empty{}); err == nil {
		t.Fatal("join accepted a stale file list")
	}
	delayed := PutArgs{Name: name, Contents: "old", IfRevision: before.Revision}
	if err := owner.PutFile(delayed, &Empty{}); err == nil {
		t.Fatal("a delayed copy overwrote a newer file")
	}
}
