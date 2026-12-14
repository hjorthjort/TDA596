package main

import (
	"context"
	"net"
	"net/rpc"
	"strconv"
	"sync"
	"time"
)

// GetState uses gob, which matches struct fields by name, so the viewer can
// decode a peer's state independently of the peer executable.
type nodeRef struct {
	Address string `json:"address"`
	ID      string `json:"id"`
}

type nodeState struct {
	Self        nodeRef           `json:"self"`
	Predecessor *nodeRef          `json:"predecessor"`
	Successors  []nodeRef         `json:"successors"`
	Fingers     []nodeRef         `json:"fingers"`
	Files       []string          `json:"files"`
	FileRoles   map[string]string `json:"fileRoles,omitempty"`
	Diagnosis   diagnosis         `json:"diagnosis"`
}

type snapshot struct {
	Host      string            `json:"host"`
	PublicIPs map[string]string `json:"publicIPs,omitempty"`
	FirstPort int               `json:"firstPort"`
	LastPort  int               `json:"lastPort"`
	ScannedAt time.Time         `json:"scannedAt"`
	Nodes     []*nodeState      `json:"nodes"`
	RingCount int               `json:"ringCount"`
	FileKeys  map[string]string `json:"fileKeys"`
}

func probe(ctx context.Context, address string) *nodeState {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil
	}
	client := rpc.NewClient(conn)
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	state := &nodeState{Successors: []nodeRef{}, Fingers: []nodeRef{}, Files: []string{}}
	if err := client.Call("RPCService.GetState", struct{}{}, state); err != nil {
		return nil
	}
	if state.Self.Address == "" || state.Self.ID == "" {
		return nil
	}
	return state
}

func scan(ctx context.Context, host string, firstPort, lastPort int) snapshot {
	byPort := make([]*nodeState, lastPort-firstPort+1)
	ports := make(chan int)
	var workers sync.WaitGroup
	for range min(16, len(byPort)) {
		workers.Go(func() {
			for port := range ports {
				address := net.JoinHostPort(host, strconv.Itoa(port))
				byPort[port-firstPort] = probe(ctx, address)
			}
		})
	}
sendPorts:
	for port := firstPort; port <= lastPort; port++ {
		select {
		case <-ctx.Done():
			break sendPorts
		case ports <- port:
		}
	}
	close(ports)
	workers.Wait()

	nodes := make([]*nodeState, 0)
	for _, state := range byPort {
		if state != nil {
			nodes = append(nodes, state)
		}
	}
	return snapshot{
		Host: host, FirstPort: firstPort, LastPort: lastPort, ScannedAt: time.Now().UTC(),
		Nodes: nodes, RingCount: diagnose(nodes), FileKeys: classifyFiles(nodes),
	}
}
