package routing

import (
	"math"
	"testing"
	"time"
)

// stepsFrom counts steps from src to every node, independently of spreadWave.
func stepsFrom(g *Graph, src int32) []int {
	steps := make([]int, g.NumNodes())
	for i := range steps {
		steps[i] = -1
	}
	steps[src] = 0
	queue := []int32{src}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for k := g.Indptr[u]; k < g.Indptr[u+1]; k++ {
			if v := g.Indices[k]; steps[v] < 0 {
				steps[v] = steps[u] + 1
				queue = append(queue, v)
			}
		}
	}
	return steps
}

func waveSource(t *testing.T, g *Graph, threshold float64, turns TurnModel) *TrafficSource {
	t.Helper()
	src, warnings, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{
		Waves:          []Wave{{Name: "test wave", Building: "Test Hall", Start: Clock(12, 50), Pedestrians: 100}},
		Turns:          turns,
		CrowdThreshold: threshold, CrowdSpeedFactor: 1.0 / 3,
	})
	if err != nil || len(warnings) > 0 {
		t.Fatalf("NewTrafficSource: %v %v", err, warnings)
	}
	return src
}

// The crowd starts at 12:50 on the edges between the entrance and its neighbours, then
// moves out one node per minute: in minute k it is only on edges from step k to step k+1,
// so the edges behind it are back to normal.
func TestWaveFrontMovesOneNodePerMinute(t *testing.T) {
	g, b := testHallGraph(t)
	ent := b.Entrances[0]
	steps := stepsFrom(g, ent)
	src := waveSource(t, g, 1e-9, nil)

	if tr := src.TrafficAt(at(t, 12, 49)); len(tr) != 0 {
		t.Fatalf("12:49, before the class lets out: %d edges have pedestrians", len(tr))
	}
	first := src.TrafficAt(at(t, 12, 50))
	if want := int(g.Indptr[ent+1] - g.Indptr[ent]); len(first) != want {
		t.Fatalf("12:50: pedestrians on %d edges, want the entrance's %d edges", len(first), want)
	}
	prev := map[int32]bool{}
	for k := 0; ; k++ {
		slot := at(t, 12, 50).Add(time.Duration(k) * time.Minute)
		tr := src.TrafficAt(slot)
		if len(tr) == 0 {
			if k < 3 {
				t.Fatalf("the wave ended after only %d minutes", k)
			}
			t.Logf("the wave reached its last dead ends after %d minutes", k)
			break
		}
		for _, et := range tr {
			uv := g.Edges[et.Edge]
			lo, hi := min(steps[uv[0]], steps[uv[1]]), max(steps[uv[0]], steps[uv[1]])
			if lo != k || hi != k+1 {
				t.Fatalf("minute %d: edge %d joins steps %d and %d, want %d and %d", k, et.Edge, lo, hi, k, k+1)
			}
			if prev[et.Edge] {
				t.Fatalf("minute %d: edge %d still has pedestrians from the minute before", k, et.Edge)
			}
		}
		prev = map[int32]bool{}
		for _, et := range tr {
			prev[et.Edge] = true
		}
	}
}

// With equal turns, every node passes on exactly what arrived, split evenly over the
// onward paths, so nobody appears or disappears except at dead ends.
func TestWaveSplitsEquallyAndConservesPedestrians(t *testing.T) {
	g, b := testHallGraph(t)
	ent := b.Entrances[0]
	steps := stepsFrom(g, ent)
	src := waveSource(t, g, 1e-9, nil)

	inflow := map[int32]float64{ent: 100}
	for k := 0; ; k++ {
		tr := src.TrafficAt(at(t, 12, 50).Add(time.Duration(k) * time.Minute))
		if len(tr) == 0 {
			break
		}
		onwardFlow := map[int32][]float64{} // node at step k → pedestrians on each onward edge
		next := map[int32]float64{}
		for _, et := range tr {
			uv := g.Edges[et.Edge]
			from, to := uv[0], uv[1]
			if steps[from] > steps[to] {
				from, to = to, from
			}
			onwardFlow[from] = append(onwardFlow[from], et.Pedestrians)
			next[to] += et.Pedestrians
		}
		for u, flows := range onwardFlow {
			total := 0.0
			for _, f := range flows {
				total += f
				if math.Abs(f-flows[0]) > 1e-9 {
					t.Fatalf("minute %d, node %d: unequal split %v", k, u, flows)
				}
			}
			if math.Abs(total-inflow[u]) > 1e-9 {
				t.Fatalf("minute %d, node %d: %v arrived but %v left", k, u, inflow[u], total)
			}
			paths := 0
			for j := g.Indptr[u]; j < g.Indptr[u+1]; j++ {
				if steps[g.Indices[j]] == steps[u]+1 {
					paths++
				}
			}
			if len(flows) != paths {
				t.Fatalf("minute %d, node %d: pedestrians took %d of its %d onward paths", k, u, len(flows), paths)
			}
		}
		inflow = next
	}
}

// Robots slow down only on edges with at least the threshold of pedestrians, and the
// crowd thins out below it as it spreads.
func TestWaveThreshold(t *testing.T) {
	g, _ := testHallGraph(t)
	src := waveSource(t, g, 10, nil)
	lastCrowded := -1
	for k := 0; k < 200; k++ {
		slot := at(t, 12, 50).Add(time.Duration(k) * time.Minute)
		w, _ := src.WeightsAt(slot)
		for _, et := range src.TrafficAt(slot) {
			slowed := w[et.Edge] != g.FileWeights[et.Edge]
			if et.Crowded != (et.Pedestrians >= 10) || slowed != et.Crowded {
				t.Fatalf("minute %d, edge %d: %v pedestrians, crowded %v, slowed %v", k, et.Edge, et.Pedestrians, et.Crowded, slowed)
			}
			if slowed && math.Abs(w[et.Edge]-3*g.FileWeights[et.Edge]) > 1e-12 {
				t.Fatalf("minute %d, edge %d: weight %v, want 3×", k, et.Edge, w[et.Edge])
			}
			if et.Crowded {
				lastCrowded = k
			}
		}
	}
	if lastCrowded < 0 || lastCrowded > 150 {
		t.Fatalf("last crowded minute %d", lastCrowded)
	}
	t.Logf("with 100 pedestrians and a threshold of 10, robots are slowed for the first %d minutes", lastCrowded+1)
}

// firstPath sends everyone down the first onward path, to check the TurnModel is used.
type firstPath struct{}

func (firstPath) Shares(_ *Graph, _, _ int32, options []int32) []float64 {
	s := make([]float64, len(options))
	s[0] = 1
	return s
}

func TestWaveUsesTurnModel(t *testing.T) {
	g, _ := testHallGraph(t)
	src := waveSource(t, g, 1e-9, firstPath{})
	for k := 0; k < 5; k++ {
		tr := src.TrafficAt(at(t, 12, 50).Add(time.Duration(k) * time.Minute))
		if len(tr) == 0 {
			break
		}
		if len(tr) != 1 || tr[0].Pedestrians != 100 {
			t.Fatalf("minute %d: want all 100 pedestrians on one edge, got %+v", k, tr)
		}
	}
}

type halfShares struct{}

func (halfShares) Shares(_ *Graph, _, _ int32, options []int32) []float64 {
	s := make([]float64, len(options))
	s[0] = 0.5
	return s
}

func TestWaveRejectsBadTurnModel(t *testing.T) {
	g, _ := testHallGraph(t)
	_, _, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{
		Waves: []Wave{{Name: "w", Building: "Test Hall", Start: Clock(12, 50), Pedestrians: 100}},
		Turns: halfShares{}, CrowdThreshold: 10, CrowdSpeedFactor: 0.5,
	})
	if err == nil {
		t.Fatal("shares adding up to 0.5: want an error")
	}
}
