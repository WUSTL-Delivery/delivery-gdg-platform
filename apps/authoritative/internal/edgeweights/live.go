package edgeweights

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
)

// LiveOptions configures a LiveGraph.
type LiveOptions struct {
	// BaseSecondsPerPixel, when positive, replaces the graph file's weights
	// with travel-time estimates: edge length in pixels × BaseSecondsPerPixel.
	// Ingested weights are seconds, but campus_graph.npz ships every weight as
	// 1, so without this the router compares seconds against placeholders.
	BaseSecondsPerPixel float64
}

// LiveGraph is a routing graph whose edge weights change while it serves
// routes. A Syncer feeds it rows of the edge_weights table; an edge returns to
// its base weight when its override is cleared or expires. Blocked edges get
// an infinite weight, so A* never uses them.
//
// All methods are safe for concurrent use.
type LiveGraph struct {
	mu      sync.RWMutex
	g       routing.Graph // private copy: only its weights (and A* scale) change
	version string
	base    []float64         // weight an edge returns to when its override ends
	expiry  map[int]time.Time // edges whose current override expires
}

// NewLiveGraph wraps a copy of g's weights; g itself is never modified.
func NewLiveGraph(g *routing.Graph, opts LiveOptions) (*LiveGraph, error) {
	if s := opts.BaseSecondsPerPixel; s < 0 || math.IsNaN(s) || math.IsInf(s, 0) {
		return nil, fmt.Errorf("edgeweights: invalid BaseSecondsPerPixel %v", s)
	}
	cp := *g
	cp.Weights = slices.Clone(g.Weights)
	if s := opts.BaseSecondsPerPixel; s > 0 {
		for e, px := range cp.EdgeLengthPx {
			cp.Weights[e] = px * s
		}
	}
	if err := cp.RecomputeScale(); err != nil {
		return nil, err
	}
	return &LiveGraph{
		g:       cp,
		version: GraphVersion(g),
		base:    slices.Clone(cp.Weights),
		expiry:  map[int]time.Time{},
	}, nil
}

// Version is the graph version (see GraphVersion) rows must carry to apply.
func (l *LiveGraph) Version() string { return l.version }

// AStar finds the cheapest path from src to dst under the current weights.
func (l *LiveGraph) AStar(src, dst int32) (routing.PathResult, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.g.AStar(src, dst)
}

// Apply applies edge_weights rows in order, treating a row whose expiry is at
// or before now as cleared. Rows that don't fit this graph (another graph
// version, an unknown edge, endpoints that don't match the edge, an invalid
// weight or status) are skipped and reported; the rest still apply.
//
// A skipped row for a real edge of this graph returns that edge to its base
// weight: the row is the edge's latest, and a router starting now would skip
// it and use the base weight, so every router ends up agreeing.
func (l *LiveGraph) Apply(changes []Change, now time.Time) (applied int, skipped []error) {
	if len(changes) == 0 {
		return 0, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range changes {
		if err := l.apply(c, now); err != nil {
			skipped = append(skipped, fmt.Errorf("edge %d (revision %d): %w", c.EdgeID, c.Revision, err))
			continue
		}
		applied++
	}
	l.refreshScale()
	return applied, skipped
}

func (l *LiveGraph) apply(c Change, now time.Time) error {
	if c.GraphVersion != l.version {
		return fmt.Errorf("recorded for graph %s, this graph is %s", c.GraphVersion, l.version)
	}
	if c.EdgeID < 0 || c.EdgeID >= len(l.g.Edges) {
		return fmt.Errorf("no such edge (graph has %d)", len(l.g.Edges))
	}
	w, err := l.weightOf(c)
	if err != nil {
		_ = l.g.SetWeight(c.EdgeID, l.base[c.EdgeID]) // base weights are valid
		delete(l.expiry, c.EdgeID)
		return err
	}

	expired := c.ExpiresAt != nil && !c.ExpiresAt.After(now)
	if expired {
		w = l.base[c.EdgeID]
	}
	if err := l.g.SetWeight(c.EdgeID, w); err != nil {
		return err
	}
	if c.Status != StatusCleared && c.ExpiresAt != nil && !expired {
		l.expiry[c.EdgeID] = *c.ExpiresAt
	} else {
		delete(l.expiry, c.EdgeID)
	}
	return nil
}

// weightOf is the weight a row gives its edge, ignoring expiry.
func (l *LiveGraph) weightOf(c Change) (float64, error) {
	if e := l.g.Edges[c.EdgeID]; [2]int32{min(e[0], e[1]), max(e[0], e[1])} != [2]int32{c.NodeA, c.NodeB} {
		return 0, fmt.Errorf("row says nodes %d–%d, graph says %d–%d", c.NodeA, c.NodeB, e[0], e[1])
	}
	switch c.Status {
	case StatusSet:
		if c.WeightSeconds == nil {
			return 0, errors.New("status set without weight_seconds")
		}
		if w := *c.WeightSeconds; !(w > 0) || math.IsInf(w, 0) {
			return 0, fmt.Errorf("invalid weight_seconds %v", w)
		}
		return *c.WeightSeconds, nil
	case StatusBlocked:
		return math.Inf(1), nil
	case StatusCleared:
		return l.base[c.EdgeID], nil
	default:
		return 0, fmt.Errorf("unknown status %q", c.Status)
	}
}

// ExpireDue returns every override whose expiry is at or before now to its
// base weight, and reports how many edges it reverted.
func (l *LiveGraph) ExpireDue(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for e, at := range l.expiry {
		if !at.After(now) {
			l.g.Weights[e] = l.base[e]
			delete(l.expiry, e)
			n++
		}
	}
	if n > 0 {
		l.refreshScale()
	}
	return n
}

// refreshScale tightens the A* heuristic after weights change. SetWeight
// already keeps the heuristic admissible, and every weight here has been
// validated, so RecomputeScale can't fail.
func (l *LiveGraph) refreshScale() {
	_ = l.g.RecomputeScale()
}
