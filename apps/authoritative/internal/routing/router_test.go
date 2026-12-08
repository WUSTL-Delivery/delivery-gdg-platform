package routing

import (
	"errors"
	"math"
	"math/rand"
	"sync"
	"testing"
	"time"
)

func loadTestGraph(t *testing.T) *Graph {
	t.Helper()
	g, err := LoadBytes(embeddedGraph)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func newTestRouter(t *testing.T) *Router {
	t.Helper()
	r, err := NewRouter(loadTestGraph(t))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// checkPath fails unless res.Path runs src→dst along real edges and its weights sum to res.Cost.
func checkPath(t *testing.T, s *Snapshot, src, dst int32, res PathResult) {
	t.Helper()
	g := s.g
	if res.Path[0] != src || res.Path[len(res.Path)-1] != dst {
		t.Fatalf("path %d→%d has endpoints %d, %d", src, dst, res.Path[0], res.Path[len(res.Path)-1])
	}
	sum := 0.0
	for i := 1; i < len(res.Path); i++ {
		u, v, found := res.Path[i-1], res.Path[i], false
		for k := g.Indptr[u]; k < g.Indptr[u+1]; k++ {
			if g.Indices[k] == v {
				sum += s.Weights[g.EdgeID[k]]
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("path %d→%d steps from %d to %d, which aren't connected", src, dst, u, v)
		}
	}
	if math.Abs(sum-res.Cost) > 1e-9 {
		t.Fatalf("path %d→%d: edge weights sum to %v but Cost is %v", src, dst, sum, res.Cost)
	}
}

// A* must find paths exactly as cheap as Dijkstra (scale 0), under both the file's
// weights and length-based weights.
func TestAStarMatchesDijkstra(t *testing.T) {
	r := newTestRouter(t)
	g := r.Graph()
	lengths := make([]float64, len(g.Edges))
	for e, uv := range g.Edges {
		lengths[e] = math.Hypot(g.X[uv[0]]-g.X[uv[1]], g.Y[uv[0]]-g.Y[uv[1]])
	}
	for _, w := range [][]float64{g.FileWeights, lengths} {
		if err := r.SetWeights(w, time.Time{}); err != nil {
			t.Fatal(err)
		}
		s := r.Snapshot()
		rng := rand.New(rand.NewSource(1))
		for i := 0; i < 500; i++ {
			src, dst := int32(rng.Intn(g.NumNodes())), int32(rng.Intn(g.NumNodes()))
			a, err := s.AStar(src, dst)
			if err != nil {
				t.Fatal(err)
			}
			d, _ := s.AStarWithScale(src, dst, 0)
			if math.Abs(a.Cost-d.Cost) > 1e-9 {
				t.Fatalf("%d→%d: A* cost %v, Dijkstra cost %v", src, dst, a.Cost, d.Cost)
			}
			checkPath(t, s, src, dst, a)
		}
	}
}

func TestSetWeightsRejectsBadWeights(t *testing.T) {
	r := newTestRouter(t)
	before := r.Snapshot()
	n := len(r.Graph().Edges)
	bad := map[string][]float64{"too short": make([]float64, n-1), "negative": make([]float64, n), "NaN": make([]float64, n)}
	bad["negative"][7] = -1
	bad["NaN"][7] = math.NaN()
	for name, w := range bad {
		if err := r.SetWeights(w, time.Time{}); err == nil {
			t.Errorf("%s weights: want an error", name)
		}
	}
	if r.Snapshot() != before {
		t.Fatal("a rejected SetWeights replaced the current snapshot")
	}
}

// +Inf blocks an edge: a node whose only edge is blocked is unreachable.
func TestBlockedEdges(t *testing.T) {
	r := newTestRouter(t)
	g := r.Graph()
	var leaf int32 = -1 // a node with exactly one edge
	for u := int32(0); int(u) < g.NumNodes(); u++ {
		if g.Indptr[u+1]-g.Indptr[u] == 1 {
			leaf = u
			break
		}
	}
	if leaf < 0 {
		t.Skip("graph has no dead-end node")
	}
	w := append([]float64(nil), g.FileWeights...)
	w[g.EdgeID[g.Indptr[leaf]]] = math.Inf(1)
	if err := r.SetWeights(w, time.Time{}); err != nil {
		t.Fatal(err)
	}
	neighbor := g.Indices[g.Indptr[leaf]]
	if _, err := r.Route(neighbor, leaf); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("route into a node whose only edge is blocked: got %v, want ErrUnreachable", err)
	}
}

// The caller's slice is copied, so changing it after SetWeights can't affect routes.
func TestSnapshotCopiesWeights(t *testing.T) {
	r := newTestRouter(t)
	w := append([]float64(nil), r.Graph().FileWeights...)
	if err := r.SetWeights(w, time.Time{}); err != nil {
		t.Fatal(err)
	}
	w[0] = 1e9
	if r.Snapshot().Weights[0] == 1e9 {
		t.Fatal("snapshot shares its weights slice with the caller")
	}
}

// Run with -race: queries and weight swaps at the same time must not race, and every
// query must see one complete weight set (all 1s or all 2s, never a mix).
func TestConcurrentRouteAndSetWeights(t *testing.T) {
	r := newTestRouter(t)
	g := r.Graph()
	ones, twos := make([]float64, len(g.Edges)), make([]float64, len(g.Edges))
	for i := range ones {
		ones[i], twos[i] = 1, 2
	}
	stop := make(chan struct{})
	writerDone := make(chan struct{})
	go func() { // keep swapping weight sets until the queries finish
		defer close(writerDone)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			w := ones
			if i%2 == 1 {
				w = twos
			}
			if err := r.SetWeights(w, time.Time{}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	var queries sync.WaitGroup
	for q := int64(0); q < 4; q++ {
		queries.Add(1)
		go func() {
			defer queries.Done()
			rng := rand.New(rand.NewSource(q))
			for i := 0; i < 300; i++ {
				src, dst := int32(rng.Intn(g.NumNodes())), int32(rng.Intn(g.NumNodes()))
				res, err := r.Route(src, dst)
				if err != nil {
					t.Error(err)
					return
				}
				hops := float64(len(res.Path) - 1)
				if res.Cost != hops && res.Cost != 2*hops {
					t.Errorf("%d→%d: cost %v for %v hops mixes weight sets", src, dst, res.Cost, hops)
					return
				}
			}
		}()
	}
	queries.Wait()
	close(stop)
	<-writerDone
	if r.Snapshot().Version < 10 {
		t.Fatalf("only %d weight swaps happened during the queries; the test didn't overlap them", r.Snapshot().Version)
	}
}

func TestVersionIncreases(t *testing.T) {
	r := newTestRouter(t)
	v1 := r.Snapshot().Version
	if err := r.SetWeights(r.Graph().FileWeights, time.Time{}); err != nil {
		t.Fatal(err)
	}
	res, _ := r.Route(0, 1)
	if r.Snapshot().Version != v1+1 || res.Version != v1+1 {
		t.Fatalf("versions: before %d, after %d, route %d", v1, r.Snapshot().Version, res.Version)
	}
}
