package edgeweights

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing/routingtest"
)

// square: a top route 0–1–2 (two 10 px edges) and a bottom route 0–3–2
// (two √200 ≈ 14.142 px edges).
//
//	0 ── e0 ── 1 ── e1 ── 2
//	 \                   /
//	  e2 ──── 3 ──── e3
func square(t *testing.T) *routing.Graph {
	return routingtest.Graph(t,
		[][2]float64{{0, 0}, {10, 0}, {20, 0}, {10, 10}},
		[][2]int32{{0, 1}, {1, 2}, {0, 3}, {2, 3}})
}

// At 0.5 s per pixel the base weights are e0 = e1 = 5 s and e2 = e3 = √200/2 ≈ 7.0711 s.
const halfDiag = 7.0710678118654755

func newLive(t *testing.T) *LiveGraph {
	t.Helper()
	l, err := NewLiveGraph(square(t), LiveOptions{BaseSecondsPerPixel: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

var t0 = time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC)

func set(l *LiveGraph, edge int, a, b int32, seconds float64) Change {
	return Change{GraphVersion: l.Version(), EdgeID: edge, NodeA: a, NodeB: b, Status: StatusSet,
		WeightSeconds: &seconds, Source: "manual", ObservedAt: t0}
}

func withStatus(c Change, s Status) Change {
	c.Status, c.WeightSeconds = s, nil
	return c
}

func expiring(c Change, at time.Time) Change {
	c.ExpiresAt = &at
	return c
}

func route(t *testing.T, l *LiveGraph, src, dst int32) routing.PathResult {
	t.Helper()
	res, err := l.AStar(src, dst)
	if err != nil {
		t.Fatalf("AStar(%d, %d): %v", src, dst, err)
	}
	return res
}

func wantRoute(t *testing.T, l *LiveGraph, src, dst int32, cost float64, path ...int32) {
	t.Helper()
	res := route(t, l, src, dst)
	if math.Abs(res.Cost-cost) > 1e-9 {
		t.Errorf("AStar(%d, %d) cost = %v, want %v (path %v)", src, dst, res.Cost, cost, res.Path)
	}
	if path != nil && !reflect.DeepEqual(res.Path, path) {
		t.Errorf("AStar(%d, %d) path = %v, want %v", src, dst, res.Path, path)
	}
}

func apply(t *testing.T, l *LiveGraph, now time.Time, changes ...Change) {
	t.Helper()
	applied, skipped := l.Apply(changes, now)
	if len(skipped) > 0 || applied != len(changes) {
		t.Fatalf("Apply: applied %d of %d, skipped %v", applied, len(changes), skipped)
	}
}

func TestNewLiveGraphDerivesBaseWeightsFromEdgeLength(t *testing.T) {
	wantRoute(t, newLive(t), 0, 2, 10, 0, 1, 2)
}

func TestNewLiveGraphKeepsTheFileWeightsWithoutSecondsPerPixel(t *testing.T) {
	l, err := NewLiveGraph(square(t), LiveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantRoute(t, l, 0, 2, 2) // every weight is 1 in the test graph, as in campus_graph.npz
}

func TestLiveGraphLeavesTheCallersGraphAlone(t *testing.T) {
	g := square(t)
	l, err := NewLiveGraph(g, LiveOptions{BaseSecondsPerPixel: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	apply(t, l, t0, set(l, 1, 1, 2, 20))
	if want := []float64{1, 1, 1, 1}; !reflect.DeepEqual(g.Weights, want) {
		t.Fatalf("caller's weights = %v, want %v", g.Weights, want)
	}
}

func TestApplySetWeightChangesRouteCost(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, set(l, 1, 1, 2, 2))
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)
}

func TestApplySetWeightCanReroute(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, set(l, 1, 1, 2, 20))
	wantRoute(t, l, 0, 2, 2*halfDiag, 0, 3, 2)
}

func TestApplyBlockedEdgeIsAvoided(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, withStatus(set(l, 0, 0, 1, 0), StatusBlocked))
	wantRoute(t, l, 0, 1, 2*halfDiag+5, 0, 3, 2, 1)
}

func TestApplyBlockedEdgesCanDisconnect(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0,
		withStatus(set(l, 0, 0, 1, 0), StatusBlocked),
		withStatus(set(l, 2, 0, 3, 0), StatusBlocked))
	if _, err := l.AStar(0, 2); !errors.Is(err, routing.ErrUnreachable) {
		t.Fatalf("AStar err = %v, want ErrUnreachable", err)
	}
}

func TestApplyClearedRestoresTheBaseWeight(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, set(l, 1, 1, 2, 20))
	apply(t, l, t0, withStatus(set(l, 1, 1, 2, 0), StatusCleared))
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
}

func TestApplySkipsChangesThatDontFitTheGraph(t *testing.T) {
	l := newLive(t)
	otherVersion := set(l, 1, 1, 2, 20)
	otherVersion.GraphVersion = "0000000000000000"
	noWeight := set(l, 1, 1, 2, 20)
	noWeight.WeightSeconds = nil
	bad := []Change{
		otherVersion,
		set(l, 4, 1, 2, 20),                      // no edge 4
		set(l, -1, 1, 2, 20),                     // negative id
		set(l, 1, 0, 2, 20),                      // edge 1 joins nodes 1 and 2
		set(l, 1, 1, 2, 0),                       // zero time
		set(l, 1, 1, 2, -3),                      // negative time
		set(l, 1, 1, 2, math.NaN()),              // not a number
		set(l, 1, 1, 2, math.Inf(1)),             // use blocked instead
		noWeight,                                 // set without a weight
		withStatus(set(l, 1, 1, 2, 0), "closed"), // unknown status
	}
	applied, skipped := l.Apply(bad, t0)
	if applied != 0 || len(skipped) != len(bad) {
		t.Fatalf("applied %d, skipped %d (%v); want 0 and %d", applied, len(skipped), skipped, len(bad))
	}
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
}

func TestApplyAppliesTheValidChangesOfAMixedBatch(t *testing.T) {
	l := newLive(t)
	applied, skipped := l.Apply([]Change{set(l, 9, 1, 2, 20), set(l, 1, 1, 2, 2)}, t0)
	if applied != 1 || len(skipped) != 1 {
		t.Fatalf("applied %d, skipped %v; want 1 and 1", applied, skipped)
	}
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)
}

func TestExpireDueRevertsAnOverrideWhenItExpires(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, expiring(set(l, 1, 1, 2, 2), t0.Add(time.Hour)))
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)

	if n := l.ExpireDue(t0.Add(59 * time.Minute)); n != 0 {
		t.Fatalf("ExpireDue before expiry reverted %d edges", n)
	}
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)

	if n := l.ExpireDue(t0.Add(time.Hour)); n != 1 {
		t.Fatalf("ExpireDue at expiry reverted %d edges, want 1", n)
	}
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
}

func TestApplyTreatsAnAlreadyExpiredChangeAsCleared(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, set(l, 1, 1, 2, 20))
	apply(t, l, t0.Add(time.Hour), expiring(withStatus(set(l, 1, 1, 2, 0), StatusBlocked), t0.Add(time.Minute)))
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
}

func TestApplyWithoutExpiryCancelsAPendingExpiry(t *testing.T) {
	l := newLive(t)
	apply(t, l, t0, expiring(set(l, 1, 1, 2, 2), t0.Add(time.Hour)))
	apply(t, l, t0, set(l, 1, 1, 2, 3))
	if n := l.ExpireDue(t0.Add(2 * time.Hour)); n != 0 {
		t.Fatalf("ExpireDue reverted %d edges, want 0", n)
	}
	wantRoute(t, l, 0, 2, 8, 0, 1, 2)
}

func TestLiveGraphIsSafeForConcurrentRoutingAndUpdates(t *testing.T) {
	l := newLive(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				if _, err := l.AStar(0, 2); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	edges := [][2]int32{{0, 1}, {1, 2}, {0, 3}, {2, 3}}
	for i := range 200 {
		e := i % len(edges)
		l.Apply([]Change{set(l, e, edges[e][0], edges[e][1], float64(1+i%7))}, t0)
		l.ExpireDue(t0)
	}
	wg.Wait()
}

func TestApplyMatchesEndpointsWhicheverWayTheGraphStoresThem(t *testing.T) {
	// Edge 1 stored high-to-low; rows always carry (lower, higher).
	g := routingtest.Graph(t, [][2]float64{{0, 0}, {10, 0}, {20, 0}}, [][2]int32{{0, 1}, {2, 1}})
	l, err := NewLiveGraph(g, LiveOptions{BaseSecondsPerPixel: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	apply(t, l, t0, set(l, 1, 1, 2, 2))
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)
}

func TestApplyReturnsAnEdgeToBaseWhenItsLatestRowIsInvalid(t *testing.T) {
	// A router that starts later skips the bad row and uses the base weight,
	// so a running one must end up there too.
	l := newLive(t)
	apply(t, l, t0, expiring(set(l, 1, 1, 2, 2), t0.Add(time.Hour)))
	applied, skipped := l.Apply([]Change{set(l, 1, 0, 2, 3)}, t0) // wrong endpoints for edge 1
	if applied != 0 || len(skipped) != 1 {
		t.Fatalf("applied %d, skipped %v; want 0 and 1", applied, skipped)
	}
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
	if n := l.ExpireDue(t0.Add(2 * time.Hour)); n != 0 {
		t.Fatalf("ExpireDue reverted %d edges; the stale expiry should be gone", n)
	}
}
