package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (n *Node) printState(w io.Writer) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	fmt.Fprintf(w, "Self: ID=%s Address=%s\n", n.SelfRef.ID, n.SelfRef.Address)
	if n.Predecessor == nil {
		fmt.Fprintln(w, "Predecessor: <nil>")
	} else {
		fmt.Fprintf(w, "Predecessor: ID=%s Address=%s\n", n.Predecessor.ID, n.Predecessor.Address)
	}
	fmt.Fprintln(w, "Stored files:")
	files := make([]string, 0, len(n.Files))
	for f := range n.Files {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		fmt.Fprintf(w, "  %s\n", f)
	}
	fmt.Fprintln(w, "Successors:")
	for i, r := range n.Successors {
		fmt.Fprintf(w, "  %d: ID=%s Address=%s\n", i+1, r.ID, r.Address)
	}
	fmt.Fprintln(w, "Finger table:")
	var previous NodeRef
	for i := 1; i <= m; i++ {
		r := n.FingerTable[i]
		if r.valid() && !same(r, previous) {
			fmt.Fprintf(w, "  %d: ID=%s Address=%s\n", i, r.ID, r.Address)
			previous = r
		}
	}
}

func (n *Node) runCLI() {
	fmt.Println("Commands: Lookup <filename> | StoreFile <local-path> | PrintState | Quit")
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		switch strings.ToLower(fields[0]) {
		case "lookup":
			if len(fields) != 2 {
				fmt.Println("Usage: Lookup <filename>")
				continue
			}
			owner, contents, e := n.lookupFile(fields[1])
			if e != nil {
				if errors.Is(e, os.ErrNotExist) {
					fmt.Printf("File %q not found at owner %s\n", fields[1], owner.Address)
				} else {
					fmt.Println("Lookup error:", e)
				}
				continue
			}
			fmt.Printf("Owner: ID=%s IP/port=%s\nContents:\n%s\n", owner.ID, owner.Address, contents)
		case "storefile":
			if len(fields) != 2 {
				fmt.Println("Usage: StoreFile <local-path>")
				continue
			}
			if e := n.storeFile(fields[1]); e != nil {
				fmt.Println("StoreFile error:", e)
			} else {
				fmt.Printf("Stored %s in the ring\n", filepath.Base(fields[1]))
			}
		case "printstate":
			n.printState(os.Stdout)
		case "quit", "exit":
			if err := n.quit(); err != nil {
				fmt.Println("Quit error:", err)
				continue
			}
			return
		default:
			fmt.Println("Unknown command. Use Lookup, StoreFile, PrintState, or Quit.")
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "stdin:", err)
	}
}
