//go:build chordload

package main

import (
	"crypto/rand"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var fileCount = flag.Int("file-count", 0, "number of random files to store")
var peerAddress = flag.String("peer", "", "existing Chord peer to start lookups from")

func TestPushFiles(t *testing.T) {
	if *peerAddress == "" || *fileCount < 1 {
		t.Skip("run ./push-files.sh to load a live ring")
	}
	if err := rpcCall(*peerAddress, "Ping", Empty{}, &Empty{}); err != nil {
		t.Fatalf("cannot contact Chord peer at %s: %v", *peerAddress, err)
	}

	// An address starts the lookup. Leaving the ID unset makes even a lookup
	// owned by this entry peer fetch its data over RPC.
	client := &Node{SelfRef: NodeRef{Address: *peerAddress}}
	dir := t.TempDir()
	verified := 0
	for range *fileCount {
		name := "test-" + rand.Text() + ".txt"
		contents := rand.Text() + "\n"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if err := client.storeFile(path); err != nil {
			t.Errorf("StoreFile %s: %v", name, err)
			continue
		}
		owner, got, err := client.lookupFile(name)
		if err != nil {
			t.Errorf("Lookup %s: %v", name, err)
			continue
		}
		if got != contents {
			t.Errorf("Lookup %s: contents differ at %s", name, owner.Address)
			continue
		}
		verified++
		t.Logf("%s  →  %s", name, owner.Address)
	}
	t.Logf("Verified %d of %d files via %s", verified, *fileCount, *peerAddress)
}
