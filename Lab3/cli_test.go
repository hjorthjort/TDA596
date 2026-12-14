package main

import (
	"strings"
	"testing"
)

func TestPrintStateFileOwnership(t *testing.T) {
	n := newNode(makeRef("peer:4170", hashString("echo.txt")), 1)
	other := makeRef("peer:4171", hashString("golf.txt"))
	for _, name := range []string{"golf.txt", "foxtrot.txt", "echo.txt", "alpha.txt"} {
		n.Files[name] = struct{}{}
	}

	check := func(want string) {
		t.Helper()
		var out strings.Builder
		n.printState(&out)
		if !strings.Contains(out.String(), want+"Successors:\n") {
			t.Errorf("expected file listing:\n%sgot state:\n%s", want, out.String())
		}
	}

	n.create()
	check("Owned files:\n  alpha.txt\n  echo.txt\n  foxtrot.txt\n  golf.txt\nReplicated files:\n")

	// The range (golf.txt, echo.txt] crosses zero and includes foxtrot.txt.
	n.setSuccessors([]NodeRef{other})
	n.Predecessor = &other
	check("Owned files:\n  echo.txt\n  foxtrot.txt\nReplicated files:\n  alpha.txt\n  golf.txt\n")

	n.Predecessor = nil
	check("Owned files:\nReplicated files:\nFiles with unknown ownership:\n  alpha.txt\n  echo.txt\n  foxtrot.txt\n  golf.txt\n")
}
