package routing

import (
	"fmt"
	"time"
)

// Snapshot is one immutable set of edge weights plus the values derived from them.
// Queries read a published Snapshot without locking, so nothing may modify it after
// Router.SetWeights publishes it. To change weights, publish a new Snapshot.
type Snapshot struct {
	g       *Graph
	Weights []float64 // read-only
	scale   float64   // A* heuristic multiplier: ≤ Weights[e]/length(e) for every edge
	Version uint64    // assigned by Router when published; increases by one per publish
	Slot    time.Time // start of the 10-minute slot these weights are for; zero if not from the schedule
}

// NewSnapshot validates w and copies it, so later changes to w can't reach running queries.
// Weights must be non-negative; +Inf marks a blocked edge.
func NewSnapshot(g *Graph, w []float64) (*Snapshot, error) {
	if len(w) != len(g.Edges) {
		return nil, fmt.Errorf("campusgraph: got %d weights for %d edges", len(w), len(g.Edges))
	}
	s := &Snapshot{g: g, Weights: append([]float64(nil), w...)}
	scale, err := minCostPerPixel(g, s.Weights)
	if err != nil {
		return nil, err
	}
	s.scale = scale
	return s, nil
}
