// chord is a small Chord-based distributed text-file store for the supplied lab.
// It uses only the Go standard library. See README.md for limitations and usage.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"strconv"
	"time"
)

func main() {
	slog.SetLogLoggerLevel(slog.LevelDebug) // Set log level to debug for detailed output
	// Parse command-line arguments
	addr := flag.String("a", "", "IP address to bind and advertise")
	port := flag.Int("p", 0, "TCP port")
	joinAddr := flag.String("ja", "", "bootstrap node IP")
	joinPort := flag.Int("jp", 0, "bootstrap node port")
	ts := flag.Int("ts", 1000, "stabilize interval in ms")
	tff := flag.Int("tff", 300, "fix-fingers interval in ms")
	tcp := flag.Int("tcp", 1000, "check-predecessor interval in ms")
	r := flag.Int("r", 4, "successor-list length")
	idFlag := flag.String("i", "", "override node ID (decimal or hexadecimal)")
	flag.Parse()

	// Validate command-line arguments
	if *addr == "" || *port < 1 || *port > 65535 {
		fatal("-a and a valid -p (1..65535) are required")
	}
	if (*joinAddr == "") != (*joinPort == 0) {
		fatal("--ja and --jp must be specified together")
	}
	if *joinAddr != "" && (*joinPort < 1 || *joinPort > 65535) {
		fatal("--jp must be in 1..65535")
	}
	for name, v := range map[string]int{"--ts": *ts, "--tff": *tff, "--tcp": *tcp} {
		if v < 1 || v > 60000 {
			fatal(name + " must be in [1,60000]")
		}
	}
	if *r < 1 || *r > 32 {
		fatal("-r must be in [1,32]")
	}

	// Create and start the node
	address := net.JoinHostPort(*addr, strconv.Itoa(*port))
	var id *big.Int
	var err error
	if *idFlag != "" {
		id, err = parseID(*idFlag)
		if err != nil {
			fatal(err.Error())
		}
	} else {
		id = hashString(address)
	}

	n := newNode(makeRef(address, id), *r)
	if err := n.openStorage("."); err != nil {
		fatal("open storage: " + err.Error())
	}
	defer n.disk.Close()
	if err = n.startListener(); err != nil {
		fatal("listen: " + err.Error())
	}

	if *joinAddr == "" {
		// Create a new ring
		n.create()
		fmt.Printf("Created new Chord ring at %s (ID %s)\n", address, n.SelfRef.ID)
	} else {
		// Join an existing ring
		bootstrap := NodeRef{Address: net.JoinHostPort(*joinAddr, strconv.Itoa(*joinPort)), ID: ""}

		var state StateReply
		if err = rpcCall(bootstrap.Address, "GetState", Empty{}, &state); err != nil {
			fatal("cannot contact bootstrap node: " + err.Error())
		}

		bootstrap = state.Self
		err = n.join(bootstrap)
		for retry := 0; err != nil && retry < 2; retry++ {
			time.Sleep(time.Second)
			err = n.join(bootstrap)
		}
		if err != nil {
			fatal("join failed: " + err.Error())
		}
		fmt.Printf("Joined ring via %s (ID %s)\n", bootstrap.Address, n.SelfRef.ID)
	}

	n.maintenance(time.Duration(*ts)*time.Millisecond, time.Duration(*tff)*time.Millisecond, time.Duration(*tcp)*time.Millisecond)

	n.runCLI()
}

func fatal(message string) { fmt.Fprintln(os.Stderr, "Error:", message); os.Exit(1) }
