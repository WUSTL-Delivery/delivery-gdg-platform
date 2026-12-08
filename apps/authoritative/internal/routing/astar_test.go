package routing

import (
	"math"
	"slices"
	"testing"
	"time"
)

func TestHeapPopsItemsInPriorityOrder(t *testing.T) {
	want := []float64{0, 0.5, 1, 2, 3, 3.5, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	popped := make(chan []float64, 1)
	go func() { // a broken sift-down can loop forever, so don't wait on it
		var q astarHeap
		for _, f := range []float64{5, 3, 8, 1, 9, 2, 7, 4, 6, 0, 11, 10, 3.5, 12, 0.5} {
			q.push(astarItem{f: f})
		}
		var got []float64
		for range want {
			got = append(got, q.pop().f)
		}
		popped <- got
	}()
	select {
	case got := <-popped:
		if !slices.Equal(got, want) {
			t.Fatalf("popped %v, want %v", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pop did not return within 5 s")
	}
}

// referenceDijkstra is a plain O(V²) Dijkstra, independent of the A* heap.
func referenceDijkstra(g *Graph, src, dst int32) float64 {
	n := g.NumNodes()
	dist := make([]float64, n)
	done := make([]bool, n)
	for i := range dist {
		dist[i] = math.Inf(1)
	}
	dist[src] = 0
	for {
		u := -1
		for v := range n {
			if !done[v] && !math.IsInf(dist[v], 1) && (u < 0 || dist[v] < dist[u]) {
				u = v
			}
		}
		if u < 0 || int32(u) == dst {
			return dist[dst]
		}
		done[u] = true
		for k := g.Indptr[u]; k < g.Indptr[u+1]; k++ {
			if d := dist[u] + g.Weights[g.EdgeID[k]]; d < dist[g.Indices[k]] {
				dist[g.Indices[k]] = d
			}
		}
	}
}

func TestAStarFindsShortestPathsOnTheCampusGraph(t *testing.T) {
	g, err := Load("data/campus_graph.npz")
	if err != nil {
		t.Fatal(err)
	}
	locs, err := LoadLocations("data/campus_graph.npz")
	if err != nil {
		t.Fatal(err)
	}
	for _, weights := range []string{"file", "length"} {
		if weights == "length" {
			copy(g.Weights, g.EdgeLengthPx)
			if err := g.RecomputeScale(); err != nil {
				t.Fatal(err)
			}
		}
		for _, src := range g.PickupNodes {
			for _, l := range locs {
				if l.Node == src {
					continue
				}
				res, err := g.AStar(src, l.Node)
				if err != nil {
					t.Fatalf("%s weights: AStar(%d, %d): %v", weights, src, l.Node, err)
				}
				if want := referenceDijkstra(g, src, l.Node); math.Abs(res.Cost-want) > 1e-9 {
					t.Fatalf("%s weights: AStar(%d, %d) cost %v, shortest is %v", weights, src, l.Node, res.Cost, want)
				}
			}
		}
	}
}
