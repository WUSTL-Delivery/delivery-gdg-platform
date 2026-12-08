package routing

import (
	"sync"
	"sync/atomic"
	"time"
)

// Router answers route queries against the current weight Snapshot and swaps in new
// weights atomically, so a query always sees one complete set of weights.
type Router struct {
	g       *Graph
	current atomic.Pointer[Snapshot]
	mu      sync.Mutex // serializes SetWeights so versions publish in order
	version uint64     // guarded by mu
}

// NewRouter starts from the weights stored in the graph file.
func NewRouter(g *Graph) (*Router, error) {
	r := &Router{g: g}
	if err := r.SetWeights(g.FileWeights, time.Time{}); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Router) Graph() *Graph { return r.g }

// Snapshot returns the current weights. Use one Snapshot for a group of queries that
// must agree with each other, such as comparing several robots' routes.
func (r *Router) Snapshot() *Snapshot { return r.current.Load() }

// Route finds the cheapest path from src to dst under the current weights.
func (r *Router) Route(src, dst int32) (PathResult, error) {
	return r.current.Load().AStar(src, dst)
}

// SetWeights validates w and publishes it as the new current Snapshot for the given
// slot (zero if the weights aren't from the schedule). On error the current Snapshot
// stays in place. Queries already running finish on the old one.
func (r *Router) SetWeights(w []float64, slot time.Time) error {
	s, err := NewSnapshot(r.g, w)
	if err != nil {
		return err
	}
	s.Slot = slot
	r.mu.Lock()
	defer r.mu.Unlock()
	r.version++
	s.Version = r.version
	r.current.Store(s)
	return nil
}
