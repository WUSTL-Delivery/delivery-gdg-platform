package edgeweights

import (
	"testing"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing/routingtest"
)

func TestGraphVersionHashesTopology(t *testing.T) {
	// Expected values computed independently in Python: sha256 over
	// "campus-graph-topology/v1\n", uint32 node count, uint32 edge count, then
	// each edge as two uint32 node ids (all little-endian); first 16 hex chars.
	three := [][2]float64{{0, 0}, {10, 0}, {20, 0}}
	cases := []struct {
		name  string
		xy    [][2]float64
		edges [][2]int32
		want  string
	}{
		{"line", three, [][2]int32{{0, 1}, {1, 2}}, "db3632542b667fad"},
		{"same topology, moved nodes", [][2]float64{{5, 5}, {50, 9}, {7, 70}}, [][2]int32{{0, 1}, {1, 2}}, "db3632542b667fad"},
		{"different edge", three, [][2]int32{{0, 1}, {0, 2}}, "f07b7a4b8983cecb"},
		{"extra isolated node", append(three, [2]float64{30, 0}), [][2]int32{{0, 1}, {1, 2}}, "f56d367a54ad716e"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := routingtest.Graph(t, c.xy, c.edges)
			if got := GraphVersion(g); got != c.want {
				t.Fatalf("GraphVersion = %s, want %s", got, c.want)
			}
		})
	}
}

func TestGraphVersionOfCheckedInCampusGraph(t *testing.T) {
	if got, want := GraphVersion(routingtest.CampusGraph(t)), "3f24b7ac8ac5229b"; got != want {
		t.Fatalf("GraphVersion = %s, want %s (computed in Python from campus_graph.npz)", got, want)
	}
}
