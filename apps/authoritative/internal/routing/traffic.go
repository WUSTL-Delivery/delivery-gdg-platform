package routing

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// TrafficConfig describes the foot traffic that slows robots.
type TrafficConfig struct {
	Rules []CongestionRule // fixed slowdowns near a building during set times
	Waves []Wave           // crowds that leave a building and spread out over the paths
	Turns TurnModel        // how a crowd divides at a junction; nil divides it equally

	// A wave slows robots on an edge only while at least CrowdThreshold pedestrians are on
	// it, to CrowdSpeedFactor of cruising speed. Below the threshold robots go full speed.
	CrowdThreshold   float64
	CrowdSpeedFactor float64
}

// CongestionRule slows the edges near a building's entrances during part of each day.
type CongestionRule struct {
	Name     string
	Building string  // matched case-insensitively against the graph's tagged buildings
	RadiusPx float64 // an edge is affected if its midpoint is within this distance of an entrance
	// The rule applies to every slot whose start time is within [From, To], inclusive.
	From, To ClockTime
	// SpeedFactor is the robot's speed on affected edges as a fraction of cruising speed,
	// in (0, 1]. Weights are travel times, so affected weights are divided by it.
	SpeedFactor float64
}

// Wave is a crowd that leaves a building's entrances at Start each day, such as a class
// letting out, and walks away from it one node per minute without turning back.
//
// In minute k after Start the crowd is on the edges from the nodes k steps from an
// entrance to the nodes k+1 steps away, so minute 0 covers the entrance and its
// neighbours. Edges the crowd has passed go back to normal: once the front is two nodes
// past an edge's inner end, nobody is left on it. At each junction the crowd divides
// among the onward paths as the TurnModel says, so it thins out as it spreads.
type Wave struct {
	Name        string
	Building    string
	Start       ClockTime
	Pedestrians float64 // people leaving, divided equally among the building's entrances
}

// TurnModel decides how pedestrians divide at a junction. Shares returns, for the
// pedestrians reaching node at along edge from (-1 when they start at node at), the
// fraction who continue along each of the onward edges in options. The fractions must
// be non-negative and add up to 1.
type TurnModel interface {
	Shares(g *Graph, at, from int32, options []int32) []float64
}

// EqualTurns sends the same share of pedestrians down every onward path.
type EqualTurns struct{}

func (EqualTurns) Shares(_ *Graph, _, _ int32, options []int32) []float64 {
	s := make([]float64, len(options))
	for i := range s {
		s[i] = 1 / float64(len(options))
	}
	return s
}

// EdgeTraffic is the number of pedestrians on one edge during one minute.
type EdgeTraffic struct {
	Edge        int32   `json:"edge"`
	Pedestrians float64 `json:"pedestrians"`
	Crowded     bool    `json:"crowded"` // at or above the crowd threshold, so robots slow down
}

// TrafficSource turns a TrafficConfig into edge weights for any minute.
type TrafficSource struct {
	base  []float64
	cfg   TrafficConfig
	rules []compiledRule
	waves []compiledWave
}

type compiledRule struct {
	CongestionRule
	edges []int32
}

type compiledWave struct {
	Wave
	byMinute [][]EdgeTraffic // pedestrians on each edge in minute k after Start; Crowded unset
}

// NewTrafficSource works out which edges every rule and wave affects. A rule or wave
// whose building isn't tagged in the graph affects nothing and comes back as a warning,
// not an error, so a missing tag can't stop the server.
func NewTrafficSource(g *Graph, base []float64, cfg TrafficConfig) (*TrafficSource, []string, error) {
	if len(base) != len(g.Edges) {
		return nil, nil, fmt.Errorf("campusgraph: got %d base weights for %d edges", len(base), len(g.Edges))
	}
	if cfg.Turns == nil {
		cfg.Turns = EqualTurns{}
	}
	src := &TrafficSource{base: append([]float64(nil), base...), cfg: cfg}
	var warnings []string
	entrances := func(kind, name, building string) []int32 {
		b, ok := g.Building(building)
		switch {
		case !ok:
			warnings = append(warnings, fmt.Sprintf("%s %q: no building named %q is tagged in the graph, so it slows no edges", kind, name, building))
		case len(b.Entrances) == 0:
			warnings = append(warnings, fmt.Sprintf("%s %q: building %q has no entrances tagged, so it slows no edges", kind, name, building))
		}
		return b.Entrances
	}

	for _, r := range cfg.Rules {
		if !(r.SpeedFactor > 0 && r.SpeedFactor <= 1) {
			return nil, nil, fmt.Errorf("rule %q: speed factor %v must be in (0, 1]", r.Name, r.SpeedFactor)
		}
		if !(r.RadiusPx > 0) || r.From > r.To {
			return nil, nil, fmt.Errorf("rule %q: needs a positive radius and From <= To", r.Name)
		}
		cr := compiledRule{CongestionRule: r}
		if ents := entrances("rule", r.Name, r.Building); len(ents) > 0 {
			cr.edges = edgesNear(g, ents, r.RadiusPx)
		}
		src.rules = append(src.rules, cr)
	}

	if len(cfg.Waves) > 0 {
		if !(cfg.CrowdThreshold > 0) {
			return nil, nil, fmt.Errorf("crowd threshold %v must be positive", cfg.CrowdThreshold)
		}
		if !(cfg.CrowdSpeedFactor > 0 && cfg.CrowdSpeedFactor <= 1) {
			return nil, nil, fmt.Errorf("crowd speed factor %v must be in (0, 1]", cfg.CrowdSpeedFactor)
		}
	}
	for _, w := range cfg.Waves {
		if !(w.Pedestrians > 0) {
			return nil, nil, fmt.Errorf("wave %q: needs a positive number of pedestrians", w.Name)
		}
		cw := compiledWave{Wave: w}
		if ents := entrances("wave", w.Name, w.Building); len(ents) > 0 {
			var err error
			if cw.byMinute, err = spreadWave(g, ents, w.Pedestrians, cfg.Turns); err != nil {
				return nil, nil, fmt.Errorf("wave %q: %w", w.Name, err)
			}
		}
		src.waves = append(src.waves, cw)
	}
	return src, warnings, nil
}

// spreadWave walks a crowd outward from the entrances one step per minute and returns
// how many pedestrians are on each edge in each minute.
func spreadWave(g *Graph, entrances []int32, pedestrians float64, turns TurnModel) ([][]EdgeTraffic, error) {
	// Steps from the nearest entrance. The crowd only ever moves one step further out.
	n := g.NumNodes()
	steps := make([]int32, n)
	for i := range steps {
		steps[i] = -1
	}
	var order []int32 // nodes, nearest entrance first
	for _, e := range entrances {
		if steps[e] < 0 {
			steps[e] = 0
			order = append(order, e)
		}
	}
	starts := slices.Clone(order) // each entrance once
	for i := 0; i < len(order); i++ {
		u := order[i]
		for k := g.Indptr[u]; k < g.Indptr[u+1]; k++ {
			if v := g.Indices[k]; steps[v] < 0 {
				steps[v] = steps[u] + 1
				order = append(order, v)
			}
		}
	}

	// Groups arriving at each node, kept apart by the edge they came along so a TurnModel
	// can treat them differently (for example, favouring walking straight on).
	type group struct {
		from        int32 // edge arrived along; -1 for the crowd leaving the building
		pedestrians float64
	}
	arriving := make([][]group, n)
	for _, e := range starts {
		arriving[e] = []group{{from: -1, pedestrians: pedestrians / float64(len(starts))}}
	}

	var byMinute [][]EdgeTraffic
	for _, u := range order {
		var onward, to []int32 // edges to nodes one step further out
		for k := g.Indptr[u]; k < g.Indptr[u+1]; k++ {
			if v := g.Indices[k]; steps[v] == steps[u]+1 {
				onward = append(onward, g.EdgeID[k])
				to = append(to, v)
			}
		}
		if len(onward) == 0 || len(arriving[u]) == 0 {
			continue // a dead end: the crowd leaves the paths here
		}
		minute := int(steps[u])
		for len(byMinute) <= minute {
			byMinute = append(byMinute, nil)
		}
		flow := make([]float64, len(onward))
		for _, grp := range arriving[u] {
			shares := turns.Shares(g, u, grp.from, onward)
			if len(shares) != len(onward) {
				return nil, fmt.Errorf("turn model gave %d shares for %d paths at node %d", len(shares), len(onward), u)
			}
			sum := 0.0
			for i, s := range shares {
				if s < 0 || math.IsNaN(s) {
					return nil, fmt.Errorf("turn model gave share %v at node %d", s, u)
				}
				sum += s
				if p := grp.pedestrians * s; p > 0 {
					flow[i] += p
					arriving[to[i]] = append(arriving[to[i]], group{from: onward[i], pedestrians: p})
				}
			}
			if math.Abs(sum-1) > 1e-9 {
				return nil, fmt.Errorf("turn model shares at node %d add up to %v, not 1", u, sum)
			}
		}
		for i, e := range onward {
			if flow[i] > 0 {
				byMinute[minute] = append(byMinute[minute], EdgeTraffic{Edge: e, Pedestrians: flow[i]})
			}
		}
	}
	return byMinute, nil
}

// edgesNear returns the edges whose midpoint is within radius px of any of the nodes.
func edgesNear(g *Graph, nodes []int32, radius float64) []int32 {
	var out []int32
	for e, uv := range g.Edges {
		mx, my := (g.X[uv[0]]+g.X[uv[1]])/2, (g.Y[uv[0]]+g.Y[uv[1]])/2
		for _, n := range nodes {
			if math.Hypot(mx-g.X[n], my-g.Y[n]) <= radius {
				out = append(out, int32(e))
				break
			}
		}
	}
	return out
}

// TrafficAt returns the pedestrians each wave puts on each edge during the minute
// starting at slot, added up where waves overlap, sorted by edge.
func (s *TrafficSource) TrafficAt(slot time.Time) []EdgeTraffic {
	total := map[int32]float64{}
	c := clockOf(slot)
	for _, w := range s.waves {
		if k := int(c - w.Start); k >= 0 && k < len(w.byMinute) {
			for _, t := range w.byMinute[k] {
				total[t.Edge] += t.Pedestrians
			}
		}
	}
	out := make([]EdgeTraffic, 0, len(total))
	for e, p := range total {
		out = append(out, EdgeTraffic{Edge: e, Pedestrians: p, Crowded: p >= s.cfg.CrowdThreshold})
	}
	slices.SortFunc(out, func(a, b EdgeTraffic) int { return int(a.Edge - b.Edge) })
	return out
}

// WeightsAt returns the base weights with every active rule and crowded edge slowed.
// Where slowdowns overlap, the slowest speed wins.
func (s *TrafficSource) WeightsAt(slot time.Time) ([]float64, error) {
	factor := map[int32]float64{}
	slow := func(e int32, f float64) {
		if cur, ok := factor[e]; !ok || f < cur {
			factor[e] = f
		}
	}
	c := clockOf(slot)
	for _, r := range s.rules {
		if c >= r.From && c <= r.To {
			for _, e := range r.edges {
				slow(e, r.SpeedFactor)
			}
		}
	}
	for _, t := range s.TrafficAt(slot) {
		if t.Crowded {
			slow(t.Edge, s.cfg.CrowdSpeedFactor)
		}
	}
	w := append([]float64(nil), s.base...)
	for e, f := range factor {
		w[e] = s.base[e] / f
	}
	return w, nil
}
