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
	var owned, replicas, unknown []string
	ownershipKnown := n.Predecessor != nil || n.isOwnSuccessorLocked()
	for name := range n.Files {
		switch {
		case !ownershipKnown:
			unknown = append(unknown, name)
		case n.ownsFileLocked(name):
			owned = append(owned, name)
		default:
			replicas = append(replicas, name)
		}
	}
	printFiles(w, "Owned files:", owned)
	printFiles(w, "Replicated files:", replicas)
	if len(unknown) > 0 {
		printFiles(w, "Files with unknown ownership:", unknown)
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

func printFiles(w io.Writer, heading string, files []string) {
	fmt.Fprintln(w, heading)
	sort.Strings(files)
	for _, name := range files {
		fmt.Fprintf(w, "  %s\n", name)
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
