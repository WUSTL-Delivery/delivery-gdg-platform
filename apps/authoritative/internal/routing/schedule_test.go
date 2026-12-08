package routing

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

func campusLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(CampusTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSlotStart(t *testing.T) {
	loc := campusLoc(t)
	cdt, cst := time.FixedZone("CDT", -5*3600), time.FixedZone("CST", -6*3600)
	cases := []struct {
		name     string
		in, want time.Time
	}{
		{"mid-minute", time.Date(2026, 11, 4, 12, 47, 31, 5, loc), time.Date(2026, 11, 4, 12, 47, 0, 0, loc)},
		{"on the mark", time.Date(2026, 11, 4, 12, 50, 0, 0, loc), time.Date(2026, 11, 4, 12, 50, 0, 0, loc)},
		{"from UTC", time.Date(2026, 11, 4, 18, 59, 59, 0, time.UTC), time.Date(2026, 11, 4, 12, 59, 0, 0, loc)},
		// 1 November 2026: clocks fall back at 02:00 CDT, so 01:35 happens twice.
		{"first 01:35", time.Date(2026, 11, 1, 1, 35, 20, 0, cdt), time.Date(2026, 11, 1, 1, 35, 0, 0, cdt)},
		{"second 01:35", time.Date(2026, 11, 1, 1, 35, 20, 0, cst), time.Date(2026, 11, 1, 1, 35, 0, 0, cst)},
		// 8 March 2026: clocks spring forward from 02:00 to 03:00.
		{"after spring forward", time.Date(2026, 3, 8, 3, 0, 40, 0, loc), time.Date(2026, 3, 8, 3, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := SlotStart(c.in, loc); !got.Equal(c.want) || got.Second() != 0 {
			t.Errorf("%s: SlotStart(%v) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

// testHallGraph tags a made-up building so the traffic tests don't depend on what's
// tagged in the real graph file.
func testHallGraph(t *testing.T) (*Graph, Building) {
	t.Helper()
	g := loadTestGraph(t)
	b := Building{Name: "Test Hall", Entrances: []int32{191}}
	g.Buildings = append(g.Buildings, b)
	return g, b
}

var testHallRule = CongestionRule{
	Name: "test rush", Building: "test hall", RadiusPx: 40,
	From: Clock(12, 50), To: Clock(13, 0), SpeedFactor: 1.0 / 3,
}

func at(t *testing.T, h, m int) time.Time {
	return time.Date(2026, 11, 4, h, m, 0, 0, campusLoc(t))
}

// A rule from 12:50 to 13:00 triples the weights of edges near the entrance in every
// minute from 12:50 to 13:00 and leaves 12:49 and 13:01 alone.
func TestRuleMinutes(t *testing.T) {
	g, b := testHallGraph(t)
	src, warnings, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{Rules: []CongestionRule{testHallRule}})
	if err != nil || len(warnings) > 0 {
		t.Fatalf("NewTrafficSource: %v %v", err, warnings)
	}
	for _, c := range []struct {
		slot   time.Time
		active bool
	}{{at(t, 12, 49), false}, {at(t, 12, 50), true}, {at(t, 12, 55), true}, {at(t, 13, 0), true}, {at(t, 13, 1), false}} {
		w, err := src.WeightsAt(c.slot)
		if err != nil {
			t.Fatal(err)
		}
		changed := ChangedEdges(g.FileWeights, w)
		if !c.active {
			if len(changed) != 0 {
				t.Errorf("%s: %d edges changed, want none", c.slot.Format("15:04"), len(changed))
			}
			continue
		}
		if len(changed) == 0 {
			t.Fatalf("%s: no edges slowed", c.slot.Format("15:04"))
		}
		for _, e := range changed {
			if math.Abs(w[e]-3*g.FileWeights[e]) > 1e-12 {
				t.Errorf("%s: edge %d weight %v, want 3 × %v", c.slot.Format("15:04"), e, w[e], g.FileWeights[e])
			}
			uv := g.Edges[e]
			mx, my := (g.X[uv[0]]+g.X[uv[1]])/2, (g.Y[uv[0]]+g.Y[uv[1]])/2
			n := b.Entrances[0]
			if d := math.Hypot(mx-g.X[n], my-g.Y[n]); d > testHallRule.RadiusPx {
				t.Errorf("edge %d is %.1f px from the entrance, outside the %v px radius", e, d, testHallRule.RadiusPx)
			}
		}
	}
}

func TestMissingBuildingWarns(t *testing.T) {
	g := loadTestGraph(t)
	src, warnings, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{
		Rules:          []CongestionRule{{Name: "nowhere", Building: "No Such Hall", RadiusPx: 40, From: Clock(12, 50), To: Clock(13, 0), SpeedFactor: 0.5}},
		Waves:          []Wave{{Name: "nobody", Building: "No Such Hall", Start: Clock(12, 50), Pedestrians: 50}},
		CrowdThreshold: 10, CrowdSpeedFactor: 0.5,
	})
	if err != nil || len(warnings) != 2 {
		t.Fatalf("want two warnings and no error, got %v, %v", warnings, err)
	}
	w, _ := src.WeightsAt(at(t, 12, 50))
	if n := len(ChangedEdges(g.FileWeights, w)); n != 0 {
		t.Fatalf("missing building changed %d edges", n)
	}
}

func TestRejectsBadConfig(t *testing.T) {
	g, _ := testHallGraph(t)
	bad := map[string]TrafficConfig{}
	for _, f := range []float64{0, -1, 1.5, math.NaN()} {
		r := testHallRule
		r.SpeedFactor = f
		bad[fmt.Sprint("rule speed factor ", f)] = TrafficConfig{Rules: []CongestionRule{r}}
	}
	r := testHallRule
	r.From, r.To = Clock(13, 0), Clock(12, 50)
	bad["From after To"] = TrafficConfig{Rules: []CongestionRule{r}}
	wave := []Wave{{Name: "w", Building: "Test Hall", Start: Clock(12, 50), Pedestrians: 50}}
	bad["no threshold"] = TrafficConfig{Waves: wave, CrowdSpeedFactor: 0.5}
	bad["crowd speed factor"] = TrafficConfig{Waves: wave, CrowdThreshold: 10, CrowdSpeedFactor: 2}
	bad["no pedestrians"] = TrafficConfig{Waves: []Wave{{Name: "w", Building: "Test Hall"}}, CrowdThreshold: 10, CrowdSpeedFactor: 0.5}
	for name, cfg := range bad {
		if _, _, err := NewTrafficSource(g, g.FileWeights, cfg); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// slowedOnPath counts the edges of path whose weight in s differs from the file's.
func slowedOnPath(s *Snapshot, path []int32) int {
	g, n := s.g, 0
	for i := 1; i < len(path); i++ {
		for k := g.Indptr[path[i-1]]; k < g.Indptr[path[i-1]+1]; k++ {
			if g.Indices[k] == path[i] {
				if e := g.EdgeID[k]; s.Weights[e] != g.FileWeights[e] {
					n++
				}
				break
			}
		}
	}
	return n
}

// Applying 12:55:30 publishes the 12:55 minute, routes that crossed the slowed area avoid
// it when a way around exists, and 13:01 goes back to normal weights.
func TestUpdaterApply(t *testing.T) {
	g, b := testHallGraph(t)
	r, err := NewRouter(g)
	if err != nil {
		t.Fatal(err)
	}
	normal := r.Snapshot()
	src, _, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{Rules: []CongestionRule{testHallRule}})
	if err != nil {
		t.Fatal(err)
	}
	u := NewUpdater(r, src, campusLoc(t))
	u.logf = t.Logf

	if err := u.Apply(at(t, 12, 55).Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	rush := r.Snapshot()
	if want := at(t, 12, 55); !rush.Slot.Equal(want) {
		t.Fatalf("slot %v, want %v", rush.Slot, want)
	}

	// Pairs of nodes in a ring 50–150 px from the entrance, so their routes may cross the area.
	ent := b.Entrances[0]
	var ring []int32
	for v := int32(0); int(v) < g.NumNodes(); v++ {
		if d := math.Hypot(g.X[v]-g.X[ent], g.Y[v]-g.Y[ent]); d > 50 && d < 150 {
			ring = append(ring, v)
		}
	}
	crossing, avoided := 0, 0
	for i := 0; i < len(ring); i += 3 {
		for j := i + 1; j < len(ring); j += 3 {
			before, err1 := normal.AStar(ring[i], ring[j])
			after, err2 := rush.AStar(ring[i], ring[j])
			if err1 != nil || err2 != nil {
				t.Fatal(err1, err2)
			}
			k0 := slowedOnPath(rush, before.Path) // slowed edges the normal route would cross
			if k0 == 0 {
				continue
			}
			crossing++
			if slowedOnPath(rush, after.Path) < k0 {
				avoided++
			}
			if after.Cost > before.Cost*3+1e-9 || after.Cost < before.Cost-1e-9 {
				t.Fatalf("%d→%d: cost %v at 12:55 vs %v normally", ring[i], ring[j], after.Cost, before.Cost)
			}
		}
	}
	if crossing == 0 || avoided == 0 {
		t.Fatalf("%d routes crossed the slowed area and %d avoided it at 12:55", crossing, avoided)
	}

	if err := u.Apply(at(t, 13, 1)); err != nil {
		t.Fatal(err)
	}
	if n := len(ChangedEdges(g.FileWeights, r.Snapshot().Weights)); n != 0 {
		t.Fatalf("13:01 still has %d slowed edges", n)
	}
}

type failingSource struct{}

func (failingSource) WeightsAt(time.Time) ([]float64, error) {
	return nil, errors.New("model unavailable")
}

func TestUpdaterKeepsWeightsOnError(t *testing.T) {
	r := newTestRouter(t)
	before := r.Snapshot()
	u := NewUpdater(r, failingSource{}, campusLoc(t))
	u.logf = t.Logf
	if err := u.Apply(time.Now()); err == nil {
		t.Fatal("want an error from a failing source")
	}
	if r.Snapshot() != before {
		t.Fatal("a failed update replaced the current weights")
	}
}
