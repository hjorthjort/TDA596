// Command topology displays the routing state of Chord peers in a browser.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

//go:embed index.html style.css graph.js viewer.js
var assets embed.FS

func portRange(value string) (int, int, error) {
	first, last, hasRange := strings.Cut(value, "-")
	if !hasRange {
		last = first
	}
	start, errStart := strconv.Atoi(strings.TrimSpace(first))
	end, errEnd := strconv.Atoi(strings.TrimSpace(last))
	if errStart != nil || errEnd != nil || start < 1 || end > 65535 || start > end {
		return 0, 0, fmt.Errorf("invalid port range %q (use a port or an inclusive range within 1-65535)", value)
	}
	return start, end, nil
}

func viewer(host string, firstPort, lastPort int, publicIPs map[string]string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(assets))
	// Multiple open tabs share the same concurrency limit for probing peers.
	scanning := make(chan struct{}, 1)
	mux.HandleFunc("GET /api/topology", func(w http.ResponseWriter, r *http.Request) {
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			http.Error(w, "invalid scan query", http.StatusBadRequest)
			return
		}
		start, end := firstPort, lastPort
		if ports, ok := query["ports"]; ok {
			if len(ports) != 1 {
				http.Error(w, "supply one port range", http.StatusBadRequest)
				return
			}
			start, end, err = portRange(ports[0])
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		select {
		case scanning <- struct{}{}:
			defer func() { <-scanning }()
		case <-r.Context().Done():
			return
		}
		state := scan(r.Context(), host, start, end)
		// Metadata for display only. All probes still go through the configured host.
		state.PublicIPs = publicIPs
		if r.Context().Err() == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if err := json.NewEncoder(w).Encode(state); err != nil {
				log.Print(err)
			}
		}
	})
	return mux
}

func main() {
	host := flag.String("host", "127.0.0.1", "host where the Chord nodes listen")
	ports := flag.String("ports", "4170-4180", "inclusive Chord port range, or a single port")
	webPort := flag.Int("web-port", 8080, "local port for the viewer (0 picks an available port)")
	publicIPs := make(map[string]string)
	flag.Func("public-ip", "private=public IPv4 pair for an EC2 peer (repeatable)", func(pair string) error {
		private, public, ok := strings.Cut(pair, "=")
		if !ok || net.ParseIP(private).To4() == nil || net.ParseIP(public).To4() == nil {
			return fmt.Errorf("expected private=public IPv4 pair, got %q", pair)
		}
		publicIPs[private] = public
		return nil
	})
	flag.Parse()
	first, last, err := portRange(*ports)
	if err != nil {
		log.Fatal(err)
	}
	if flag.NArg() != 0 || strings.TrimSpace(*host) == "" || *webPort < 0 || *webPort > 65535 {
		flag.Usage()
		log.Fatal("expected a host, a valid web port, and no positional arguments")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(*webPort)))
	if err != nil {
		log.Fatal(err)
	}
	location := "at " + *host
	if len(publicIPs) > 0 {
		location = "on EC2 via SSH"
	}
	fmt.Printf("Open http://%s to inspect Chord nodes %s on ports %d–%d\n", listener.Addr(), location, first, last)
	server := http.Server{Handler: viewer(*host, first, last, publicIPs), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.Serve(listener))
}
