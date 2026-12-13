package main

import (
	"crypto/sha1"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func TestFileRoles(t *testing.T) {
	// Each key falls exactly on one peer's ID and is the other peer's
	// excluded lower bound. One of these two ranges wraps around zero.
	a := nodeRef{"host:4170", fmt.Sprintf("%x", sha1.Sum([]byte("a.txt")))}
	b := nodeRef{"host:4171", fmt.Sprintf("%x", sha1.Sum([]byte("b.txt")))}
	files := []string{"a.txt", "b.txt"}
	for _, tt := range []struct {
		name string
		node nodeState
		want map[string]string
	}{
		{"first holder", nodeState{Self: a, Predecessor: &b, Files: files},
			map[string]string{"a.txt": "primary", "b.txt": "replica"}},
		{"second holder", nodeState{Self: b, Predecessor: &a, Files: files},
			map[string]string{"a.txt": "replica", "b.txt": "primary"}},
		{"new singleton", nodeState{Self: a, Successors: []nodeRef{a}, Files: files},
			map[string]string{"a.txt": "primary", "b.txt": "primary"}},
		{"missing predecessor", nodeState{Self: a, Successors: []nodeRef{b}, Files: files}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keys := classifyFiles([]*nodeState{&tt.node})
			if keys["a.txt"] != a.ID || keys["b.txt"] != b.ID {
				t.Errorf("file keys = %v, want hashes of both names", keys)
			}
			if got := tt.node.FileRoles; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("file roles = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDiagnose(t *testing.T) {
	a := nodeRef{"host:4170", "01"}
	b := nodeRef{"host:4171", "02"}
	c := nodeRef{"host:4172", "03"}
	d := nodeRef{"host:4173", "04"}
	e := nodeRef{"host:4174", "05"}
	stale := nodeRef{b.Address, "ff"}
	tests := []struct {
		name  string
		nodes []*nodeState
		rings int
		want  []diagnosis
	}{
		{name: "empty scan"},
		{
			name:  "sole peer forms its own ring",
			nodes: []*nodeState{{Self: a, Successors: []nodeRef{a}}},
			rings: 1,
			want:  []diagnosis{{Kind: "ring", Ring: 1}},
		},
		{
			name: "split rings despite cross-ring auxiliary pointers",
			nodes: []*nodeState{
				{Self: d, Successors: []nodeRef{c, a}},
				{Self: b, Successors: []nodeRef{a}, Predecessor: &c},
				{Self: c, Successors: []nodeRef{d}, Fingers: []nodeRef{{}, b}},
				{Self: a, Successors: []nodeRef{b}},
			},
			rings: 2,
			want: []diagnosis{
				{Kind: "ring", Ring: 2}, {Kind: "ring", Ring: 1},
				{Kind: "ring", Ring: 2}, {Kind: "ring", Ring: 1},
			},
		},
		{
			name: "orphan chain feeding one of two rings and an isolated singleton",
			nodes: []*nodeState{
				{Self: a, Successors: []nodeRef{b}},
				{Self: b, Successors: []nodeRef{c}},
				{Self: c, Successors: []nodeRef{d}},
				{Self: d, Successors: []nodeRef{c}},
				{Self: e, Successors: []nodeRef{e}},
			},
			rings: 2,
			want: []diagnosis{
				{Kind: "tail", Ring: 1}, {Kind: "tail", Ring: 1}, {Kind: "ring", Ring: 1},
				{Kind: "ring", Ring: 1}, {Kind: "singleton", Ring: 2},
			},
		},
		{
			name: "unassigned slot and unresolved peer with reused address",
			nodes: []*nodeState{
				{Self: a, Successors: []nodeRef{b}},
				{Self: b, Successors: []nodeRef{{}, c}},
				{Self: c, Successors: []nodeRef{d}},
				{Self: d, Successors: []nodeRef{stale}},
				{Self: e},
			},
			want: []diagnosis{
				{Kind: "missing", Target: &b}, {Kind: "missing", Target: &b},
				{Kind: "unresolved", Target: &stale}, {Kind: "unresolved", Target: &stale},
				{Kind: "missing", Target: &e},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reversed := slices.Clone(tt.nodes)
			slices.Reverse(reversed)
			for _, order := range [][]*nodeState{tt.nodes, reversed} {
				if got := diagnose(order); got != tt.rings {
					t.Fatalf("got %d rings, want %d", got, tt.rings)
				}
				for i, node := range tt.nodes {
					if !reflect.DeepEqual(node.Diagnosis, tt.want[i]) {
						t.Errorf("%s got %+v, want %+v", node.Self.Address, node.Diagnosis, tt.want[i])
					}
				}
			}
		})
	}
}
