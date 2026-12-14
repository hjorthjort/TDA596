package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/rpc"
	"testing"
)

func startViewerTestPeer(t *testing.T) (int, nodeRef) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port
	self := nodeRef{Address: listener.Addr().String(), ID: "01"}
	server := rpc.NewServer()
	if err := server.RegisterName("RPCService", testService{PeerReply{Self: self, Successors: []nodeRef{self}}}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.ServeConn(conn)
		}
	}()
	return port, self
}

func TestViewerScanRange(t *testing.T) {
	defaultPort, original := startViewerTestPeer(t)
	port, added := startViewerTestPeer(t)
	handler := viewer("127.0.0.1", defaultPort, defaultPort, nil)
	for _, tt := range []struct {
		query    string
		wantPort int
		wantPeer nodeRef
	}{
		{fmt.Sprintf("?ports=%d-%d", port, port), port, added},
		{fmt.Sprintf("?ports=%d", port), port, added},
		{"", defaultPort, original},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/topology"+tt.query, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %q returned %d: %s", tt.query, w.Code, w.Body)
		}
		var got snapshot
		if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.FirstPort != tt.wantPort || got.LastPort != tt.wantPort || len(got.Nodes) != 1 || got.Nodes[0].Self != tt.wantPeer {
			t.Errorf("GET %q returned unexpected scan %+v", tt.query, got)
		}
	}
	for _, query := range []string{"ports=", "ports=10-9", "ports=0", "ports=65536", "ports=abc", "ports=1&ports=2", "ports=%zz"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/topology?"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("GET %q returned %d, want 400", query, w.Code)
		}
	}
}

func TestViewerPublicIPs(t *testing.T) {
	port, peer := startViewerTestPeer(t)
	handler := viewer("127.0.0.1", port, port, map[string]string{"127.0.0.1": "192.0.2.1"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/topology", nil))
	var got snapshot
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.PublicIPs["127.0.0.1"] != "192.0.2.1" || len(got.Nodes) != 1 || got.Nodes[0].Self != peer {
		t.Fatalf("expected public IP alongside unchanged peer address, got %+v", got)
	}
}
