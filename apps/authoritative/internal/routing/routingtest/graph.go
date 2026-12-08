// Package routingtest builds routing graphs for tests.
package routingtest

import (
	"math"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
)

// Graph returns a graph with the given node coordinates (pixels) and
// undirected edges. Every weight is 1, like the campus file's placeholders.
func Graph(t testing.TB, xy [][2]float64, edges [][2]int32) *routing.Graph {
	t.Helper()
	n := len(xy)
	g := &routing.Graph{
		X:             make([]float64, n),
		Y:             make([]float64, n),
		NodeType:      make([]int8, n),
		Edges:         edges,
		Weights:       make([]float64, len(edges)),
		EdgeLengthPx:  make([]float64, len(edges)),
		EdgeCrosswalk: make([]bool, len(edges)),
	}
	for i, p := range xy {
		g.X[i], g.Y[i] = p[0], p[1]
	}
	type half struct{ v, e int32 }
	adj := make([][]half, n)
	for e, uv := range edges {
		u, v := uv[0], uv[1]
		g.Weights[e] = 1
		g.EdgeLengthPx[e] = math.Hypot(g.X[u]-g.X[v], g.Y[u]-g.Y[v])
		adj[u] = append(adj[u], half{v, int32(e)})
		adj[v] = append(adj[v], half{u, int32(e)})
	}
	g.Indptr = make([]int64, n+1)
	for u := range n {
		g.Indptr[u+1] = g.Indptr[u] + int64(len(adj[u]))
		for _, h := range adj[u] {
			g.Indices = append(g.Indices, h.v)
			g.EdgeID = append(g.EdgeID, h.e)
		}
	}
	if err := g.RecomputeScale(); err != nil {
		t.Fatal(err)
	}
	return g
}

// CampusGraphPath is the campus graph file checked into the routing package.
func CampusGraphPath() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "data", "campus_graph.npz")
}

// CampusGraph loads the checked-in campus graph.
func CampusGraph(t testing.TB) *routing.Graph {
	t.Helper()
	g, err := routing.Load(CampusGraphPath())
	if err != nil {
		t.Fatal(err)
	}
	return g
}
