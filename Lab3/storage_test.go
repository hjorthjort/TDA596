package main

import (
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func openTestStore(t *testing.T, dir string) *RPCService {
	t.Helper()
	n := newNode(NodeRef{Address: "localhost:4170", ID: "7"}, 1)
	if err := n.openStorage(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.disk.Close() })
	return &RPCService{N: n}
}

func TestStorageRestart(t *testing.T) {
	dir := t.TempDir()
	longName := strings.Repeat("x", 255)
	files := map[string]string{"Report.txt": "report contents", longName: "long"}
	t.Run("store", func(t *testing.T) {
		store := openTestStore(t, dir)
		for name, contents := range files {
			if err := store.PutFile(PutArgs{Name: name, Contents: contents}, &Empty{}); err != nil {
				t.Fatal(err)
			}
		}
	})
	data, err := os.ReadFile(filepath.Join(dir, "db-7", "Report.txt"))
	if err != nil || string(data) != files["Report.txt"] {
		t.Fatalf("stored Report.txt = %q, %v", data, err)
	}

	restarted := openTestStore(t, dir)
	var state StateReply
	if err := restarted.GetState(Empty{}, &state); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(state.Files, []string{"Report.txt", longName}) {
		t.Fatalf("files after restart: %q", state.Files)
	}
	for name, want := range files {
		var got GetReply
		if err := restarted.GetFile(GetArgs{Name: name}, &got); err != nil || !got.Found || got.Contents != want {
			t.Errorf("GetFile(%q) = %+v, %v; want %q", name, got, err, want)
		}
	}
}

func openTestRPCClient(t *testing.T, store *RPCService) *rpc.Client {
	t.Helper()
	server := rpc.NewServer()
	if err := server.RegisterName("RPCService", store); err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	go server.ServeConn(serverConn)
	client := rpc.NewClient(clientConn)
	t.Cleanup(func() { client.Close() })
	return client
}

func TestMissingFileRPC(t *testing.T) {
	client := openTestRPCClient(t, openTestStore(t, t.TempDir()))
	var reply GetReply
	if err := client.Call("RPCService.GetFile", GetArgs{Name: "absent.txt"}, &reply); err != nil || reply.Found {
		t.Fatalf("GetFile(absent.txt) = %+v, %v", reply, err)
	}
}

func TestGetSuccessorsRPC(t *testing.T) {
	successors := []NodeRef{{Address: "localhost:4171", ID: "8"}, {Address: "localhost:4172", ID: "9"}}
	n := newNode(NodeRef{Address: "localhost:4170", ID: "7"}, len(successors))
	n.setSuccessors(successors)
	client := openTestRPCClient(t, &RPCService{N: n})
	var reply SuccessorsReply
	if err := client.Call("RPCService.GetSuccessors", Empty{}, &reply); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reply.Successors, successors) {
		t.Fatalf("GetSuccessors = %v, want %v", reply.Successors, successors)
	}
}

func TestFailedWriteReleasesLock(t *testing.T) {
	store := openTestStore(t, t.TempDir())
	if err := store.N.disk.Mkdir("blocked", 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.PutFile(PutArgs{Name: "blocked"}, &Empty{}); err == nil {
		t.Fatal("expected rename over a directory to fail")
	}
	if !store.N.mu.TryLock() {
		t.Fatal("failed write left the node locked")
	}
	store.N.mu.Unlock()
	if err := store.PutFile(PutArgs{Name: "next", Contents: "ok"}, &Empty{}); err != nil {
		t.Fatal(err)
	}
	var state StateReply
	if err := store.GetState(Empty{}, &state); err != nil || !slices.Equal(state.Files, []string{"next"}) {
		t.Fatalf("files after failed write and retry = %q, %v", state.Files, err)
	}
}
