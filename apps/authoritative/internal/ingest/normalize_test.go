package ingest

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing/routingtest"
)

// testGraph: the route 0–1–2–3 is 60 px over three edges; 0–4–3 is fewer hops
// but longer (40 + √1000 ≈ 71.6 px).
//
//	4 (0,40)          3 (30,30)
//	|  e3 = 40         \ e4 ≈ 31.62 (3–4)
//	|                   | e2 = 30
//	0 ── e0=10 ── 1 ── e1=20 ── 2 (30,0)
func testGraph(t *testing.T) *routing.Graph {
	return routingtest.Graph(t,
		[][2]float64{{0, 0}, {10, 0}, {30, 0}, {30, 30}, {0, 40}},
		[][2]int32{{0, 1}, {1, 2}, {2, 3}, {0, 4}, {3, 4}})
}

var testLocations = []routing.Location{
	{Node: 0, Pickup: true, Dropoff: true, Name: "DUC Dining"},
	{Node: 3, Dropoff: true, Name: "Tisch Park"},
	{Node: 4, Pickup: true, Dropoff: true, Name: "Olin Library South/Corner 17"},
	{Node: 2, Dropoff: true, Name: "Olin Library North"},
}

var now = time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC)

func testNormalizer(t *testing.T) *Normalizer {
	t.Helper()
	n, err := NewNormalizer(testGraph(t), testLocations)
	if err != nil {
		t.Fatal(err)
	}
	n.now = func() time.Time { return now }
	return n
}

func decode(t *testing.T, s string) Input {
	t.Helper()
	in, err := DecodeInput(json.RawMessage(s))
	if err != nil {
		t.Fatalf("DecodeInput(%s): %v", s, err)
	}
	return in
}

type edge struct {
	id      int
	a, b    int32
	seconds float64 // ignored when the status isn't set
}

func checkEdges(t *testing.T, got []edgeweights.EdgeWrite, status edgeweights.Status, want ...edge) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d edges %+v, want %d", len(got), got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.EdgeID != w.id || g.NodeA != w.a || g.NodeB != w.b {
			t.Errorf("edge %d = {id %d, %d–%d}, want {id %d, %d–%d}", i, g.EdgeID, g.NodeA, g.NodeB, w.id, w.a, w.b)
		}
		switch {
		case status != edgeweights.StatusSet && g.WeightSeconds != nil:
			t.Errorf("edge %d has weight %v, want none for status %s", i, *g.WeightSeconds, status)
		case status == edgeweights.StatusSet && (g.WeightSeconds == nil || math.Abs(*g.WeightSeconds-w.seconds) > 1e-9):
			t.Errorf("edge %d weight = %v, want %v", i, g.WeightSeconds, w.seconds)
		}
	}
}

func normalize(t *testing.T, n *Normalizer, s string) edgeweights.Observation {
	t.Helper()
	obs, err := n.Normalize(decode(t, s))
	if err != nil {
		t.Fatalf("Normalize(%s): %v", s, err)
	}
	return obs
}

func TestNormalizeEdgeIDGivesTheWholeTimeToThatEdge(t *testing.T) {
	obs := normalize(t, testNormalizer(t), `{"edge_id": 2, "seconds": 45}`)
	if obs.Status != edgeweights.StatusSet || obs.FromNode != 2 || obs.ToNode != 3 ||
		obs.TotalSeconds == nil || *obs.TotalSeconds != 45 {
		t.Fatalf("observation = %+v", obs)
	}
	checkEdges(t, obs.Edges, obs.Status, edge{2, 2, 3, 45})
}

func TestNormalizeNeighboursInEitherOrderSelectTheirEdge(t *testing.T) {
	obs := normalize(t, testNormalizer(t), `{"from": 3, "to": "2", "seconds": 45}`)
	if obs.FromNode != 3 || obs.ToNode != 2 {
		t.Fatalf("from/to = %d/%d, want 3/2 as submitted", obs.FromNode, obs.ToNode)
	}
	checkEdges(t, obs.Edges, obs.Status, edge{2, 2, 3, 45})
}

func TestNormalizeSpanFollowsTheShortestPathByLengthAndSplitsTimeByLength(t *testing.T) {
	obs := normalize(t, testNormalizer(t), `{"from": 0, "to": 3, "seconds": 120}`)
	// 0–1–2–3 (10 + 20 + 30 px), not the two-hop 0–4–3.
	checkEdges(t, obs.Edges, obs.Status, edge{0, 0, 1, 20}, edge{1, 1, 2, 40}, edge{2, 2, 3, 60})
}

func TestNormalizeResolvesLocationNames(t *testing.T) {
	obs := normalize(t, testNormalizer(t), `{"from": "Tisch Park", "to": "duc dining", "minutes": 1}`)
	if obs.FromNode != 3 || obs.ToNode != 0 {
		t.Fatalf("from/to = %d/%d, want 3/0", obs.FromNode, obs.ToNode)
	}
	checkEdges(t, obs.Edges, obs.Status, edge{2, 2, 3, 30}, edge{1, 1, 2, 20}, edge{0, 0, 1, 10})
	for _, want := range []string{"Tisch Park", "DUC Dining", "3 edges"} {
		if !strings.Contains(obs.Summary, want) {
			t.Errorf("summary %q doesn't mention %q", obs.Summary, want)
		}
	}
}

func TestNormalizeMatchesAUniquePartOfALocationName(t *testing.T) {
	obs := normalize(t, testNormalizer(t), `{"from": "corner 17", "to": "tisch", "blocked": true}`)
	if obs.FromNode != 4 || obs.ToNode != 3 {
		t.Fatalf("from/to = %d/%d, want 4/3", obs.FromNode, obs.ToNode)
	}
	checkEdges(t, obs.Edges, obs.Status, edge{4, 3, 4, 0})
}

func TestNormalizeConvertsEveryMeasureToSeconds(t *testing.T) {
	n := testNormalizer(t)
	cases := map[string]float64{
		`{"edge_id": 0, "seconds": 90}`:          90,
		`{"edge_id": 0, "seconds": 2.5}`:         2.5,
		`{"edge_id": 0, "minutes": 1.5}`:         90,
		`{"edge_id": 0, "duration": "90s"}`:      90,
		`{"edge_id": 0, "duration": "1m30s"}`:    90,
		`{"edge_id": 0, "duration": "1:30"}`:     90,
		`{"edge_id": 0, "duration": "1:02:03"}`:  3723,
		`{"edge_id": 0, "duration": " 0:45 "}`:   45,
		`{"edge_id": 0, "weight": 7}`:            7,
		`{"edge_id": 0, "duration": "1.5h"}`:     5400,
		`{"edge_id": 0, "duration": "250ms"}`:    0.25,
		`{"edge_id": 0, "seconds": 86400}`:       86400,
		`{"edge_id": 0, "minutes": 0.016666667}`: 1.00000002,
	}
	for in, want := range cases {
		obs, err := n.Normalize(decode(t, in))
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if obs.TotalSeconds == nil || math.Abs(*obs.TotalSeconds-want) > 1e-6 {
			t.Errorf("%s: total = %v, want %v", in, obs.TotalSeconds, want)
		}
	}
}

func TestNormalizeBlockedAndClearCarryNoWeight(t *testing.T) {
	n := testNormalizer(t)
	for in, status := range map[string]edgeweights.Status{
		`{"edge_id": 1, "blocked": true}`: edgeweights.StatusBlocked,
		`{"edge_id": 1, "clear": true}`:   edgeweights.StatusCleared,
	} {
		obs := normalize(t, n, in)
		if obs.Status != status || obs.TotalSeconds != nil {
			t.Errorf("%s: status %s, total %v; want %s and no total", in, obs.Status, obs.TotalSeconds, status)
		}
		checkEdges(t, obs.Edges, obs.Status, edge{1, 1, 2, 0})
	}
}

func TestNormalizeTimes(t *testing.T) {
	n := testNormalizer(t)
	cases := []struct {
		in       string
		observed time.Time
		expires  *time.Time
	}{
		{`{"edge_id": 0, "seconds": 9}`, now, nil},
		{`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T13:00:00-06:00"}`, now.Add(-time.Hour), nil},
		{`{"edge_id": 0, "blocked": true, "ttl": "2h"}`, now, ptr(now.Add(2 * time.Hour))},
		{`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T19:30:00Z", "ttl": "45m"}`,
			now.Add(-30 * time.Minute), ptr(now.Add(15 * time.Minute))},
		{`{"edge_id": 0, "blocked": true, "expires_at": "2026-11-07T08:00:00Z"}`,
			now, ptr(time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC))},
		{`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T20:04:00Z"}`, now.Add(4 * time.Minute), nil},
	}
	for _, c := range cases {
		obs := normalize(t, n, c.in)
		if !obs.ObservedAt.Equal(c.observed) || obs.ObservedAt.Location() != time.UTC {
			t.Errorf("%s: observed_at = %v, want %v in UTC", c.in, obs.ObservedAt, c.observed)
		}
		if (obs.ExpiresAt == nil) != (c.expires == nil) || (c.expires != nil && !obs.ExpiresAt.Equal(*c.expires)) {
			t.Errorf("%s: expires_at = %v, want %v", c.in, obs.ExpiresAt, c.expires)
		}
	}
}

func TestNormalizeKeepsTheRawInputAndNote(t *testing.T) {
	raw := `{"edge_id": 0, "seconds": 9, "note": "  measured on foot  "}`
	obs := normalize(t, testNormalizer(t), raw)
	if string(obs.Raw) != raw || obs.Note != "measured on foot" {
		t.Fatalf("raw = %s, note = %q", obs.Raw, obs.Note)
	}
}

func TestNormalizeRejectsBadInput(t *testing.T) {
	n := testNormalizer(t)
	cases := map[string]string{ // input → part of the error
		`{"seconds": 9}`: "edge_id",
		`{"edge_id": 0}`: "seconds",
		`{"edge_id": 0, "seconds": 9, "minutes": 1}`:                                       "only one",
		`{"edge_id": 0, "blocked": true, "clear": true}`:                                   "only one",
		`{"edge_id": 0, "from": 0, "to": 1, "seconds": 9}`:                                 "not both",
		`{"from": 0, "seconds": 9}`:                                                        "to",
		`{"to": 0, "seconds": 9}`:                                                          "from",
		`{"from": 2, "to": "2", "seconds": 9}`:                                             "same node",
		`{"edge_id": 5, "seconds": 9}`:                                                     "edge_id 5",
		`{"edge_id": -1, "seconds": 9}`:                                                    "edge_id -1",
		`{"from": 0, "to": 5, "seconds": 9}`:                                               "node 5",
		`{"from": 0, "to": 1.5, "seconds": 9}`:                                             "whole number",
		`{"from": 0, "to": "Mudd Field", "seconds": 9}`:                                    "unknown location",
		`{"from": 0, "to": "olin library", "seconds": 9}`:                                  "Olin Library North",
		`{"edge_id": 0, "seconds": 0}`:                                                     "greater than 0",
		`{"edge_id": 0, "seconds": -4}`:                                                    "greater than 0",
		`{"edge_id": 0, "weight": 0}`:                                                      "greater than 0",
		`{"edge_id": 0, "seconds": 86401}`:                                                 "24h",
		`{"edge_id": 0, "duration": "soon"}`:                                               "duration",
		`{"edge_id": 0, "duration": "-5m"}`:                                                "greater than 0",
		`{"edge_id": 0, "duration": "1:75"}`:                                               "duration",
		`{"edge_id": 0, "seconds": 9, "observed_at": "yesterday"}`:                         "observed_at",
		`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T20:06:00Z"}`:              "future",
		`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06 19:00:00"}`:               "observed_at",
		`{"edge_id": 0, "seconds": 9, "ttl": "2h", "expires_at": "2026-11-07T08:00:00Z"}`:  "not both",
		`{"edge_id": 0, "seconds": 9, "ttl": "0s"}`:                                        "ttl",
		`{"edge_id": 0, "seconds": 9, "ttl": "forever"}`:                                   "ttl",
		`{"edge_id": 0, "seconds": 9, "expires_at": "2026-11-06T19:00:00Z"}`:               "already",
		`{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T18:00:00Z", "ttl": "1h"}`: "already",
		`{"edge_id": 0, "clear": true, "ttl": "1h"}`:                                       "clear",
		`{"edge_id": 0, "seconds": 9, "note": "` + strings.Repeat("x", 1001) + `"}`:        "note",
	}
	for in, want := range cases {
		_, err := n.Normalize(decode(t, in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want one mentioning %q", in, err, want)
		}
	}
}

func TestNormalizeRejectsAnUnreachableSpan(t *testing.T) {
	g := routingtest.Graph(t, [][2]float64{{0, 0}, {10, 0}, {50, 0}, {60, 0}}, [][2]int32{{0, 1}, {2, 3}})
	n, err := NewNormalizer(g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Normalize(decode(t, `{"from": 0, "to": 3, "seconds": 9}`)); err == nil ||
		!strings.Contains(err.Error(), "no path") {
		t.Fatalf("err = %v, want a no-path error", err)
	}
}

func TestDecodeInputRejectsUnknownFields(t *testing.T) {
	if _, err := DecodeInput(json.RawMessage(`{"edge_id": 0, "secs": 9}`)); err == nil ||
		!strings.Contains(err.Error(), "secs") {
		t.Fatalf("err = %v, want one naming the unknown field", err)
	}
}

func TestNormalizeSpanOnTheCampusGraph(t *testing.T) {
	g := routingtest.CampusGraph(t)
	locs, err := routing.LoadLocations(routingtest.CampusGraphPath())
	if err != nil {
		t.Fatal(err)
	}
	n, err := NewNormalizer(g, locs)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := n.Normalize(decode(t, `{"from": "DUC Dining", "to": "Tisch Park", "minutes": 4}`))
	if err != nil {
		t.Fatal(err)
	}
	if obs.FromNode != 90 || obs.ToNode != 10 || len(obs.Edges) < 2 {
		t.Fatalf("from %d to %d over %d edges; want 90 → 10 over several", obs.FromNode, obs.ToNode, len(obs.Edges))
	}
	// The edges chain from node 90 to node 10, and every edge gets the same
	// seconds per pixel, adding up to 240 s.
	at, sum := int32(90), 0.0
	perPx := *obs.Edges[0].WeightSeconds / g.EdgeLengthPx[obs.Edges[0].EdgeID]
	for _, e := range obs.Edges {
		if g.Edges[e.EdgeID] != [2]int32{e.NodeA, e.NodeB} {
			t.Fatalf("edge %d listed as %d–%d, graph has %v", e.EdgeID, e.NodeA, e.NodeB, g.Edges[e.EdgeID])
		}
		switch at {
		case e.NodeA:
			at = e.NodeB
		case e.NodeB:
			at = e.NodeA
		default:
			t.Fatalf("edge %d (%d–%d) doesn't continue from node %d", e.EdgeID, e.NodeA, e.NodeB, at)
		}
		if r := *e.WeightSeconds / g.EdgeLengthPx[e.EdgeID]; math.Abs(r-perPx) > 1e-9 {
			t.Fatalf("edge %d gets %v s/px, edge 0 gets %v", e.EdgeID, r, perPx)
		}
		sum += *e.WeightSeconds
	}
	if at != 10 || math.Abs(sum-240) > 1e-9 {
		t.Fatalf("chain ends at node %d with %v s, want node 10 with 240 s", at, sum)
	}
}

func ptr[T any](v T) *T { return &v }

// spurNormalizer: a loop 0–1–2–3 with "Spur Cafe" (node 4) hanging off node
// 0 by a single edge. 0–3 is 12 px, so 4 → 2 runs 4–0–1–2.
//
//	3 (Near Hall) ─── 2 (Far Hall)
//	|                 |
//	0 ─────────────── 1
//	|
//	4 (Spur Cafe)
func spurNormalizer(t *testing.T) *Normalizer {
	t.Helper()
	g := routingtest.Graph(t,
		[][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 12}, {0, -10}},
		[][2]int32{{0, 1}, {1, 2}, {2, 3}, {0, 3}, {0, 4}})
	n, err := NewNormalizer(g, []routing.Location{
		{Node: 4, Pickup: true, Name: "Spur Cafe"},
		{Node: 2, Dropoff: true, Name: "Far Hall"},
		{Node: 3, Dropoff: true, Name: "Near Hall"},
	})
	if err != nil {
		t.Fatal(err)
	}
	n.now = func() time.Time { return now }
	return n
}

func TestNormalizeBlockedSpanKeepsTheAccessEdgesAtItsEndsOpen(t *testing.T) {
	// Spur Cafe's only edge (0–4) stays open; the stretch 0–1–2 is blocked.
	obs := normalize(t, spurNormalizer(t), `{"from": "Spur Cafe", "to": "Far Hall", "blocked": true}`)
	checkEdges(t, obs.Edges, obs.Status, edge{0, 0, 1, 0}, edge{1, 1, 2, 0})
	if obs.FromNode != 4 || obs.ToNode != 2 || !strings.Contains(obs.Summary, "1 access edge") {
		t.Fatalf("observation = %+v, want the submitted endpoints and a summary mentioning the open access edge", obs)
	}
}

func TestNormalizeRefusesABlockThatCutsOffALocation(t *testing.T) {
	n := spurNormalizer(t)
	for _, in := range []string{
		`{"edge_id": 4, "blocked": true}`,                 // Spur Cafe's only edge
		`{"from": "Spur Cafe", "to": 0, "blocked": true}`, // the same edge, by its ends
	} {
		_, err := n.Normalize(decode(t, in))
		if err == nil || !strings.Contains(err.Error(), "Spur Cafe") || !strings.Contains(err.Error(), "allow_cutoff") {
			t.Errorf("%s: err = %v, want a refusal naming Spur Cafe and allow_cutoff", in, err)
		}
	}
}

func TestNormalizeRefusesASpanWhoseMiddleCutsTheCampusInTwo(t *testing.T) {
	// Two loops joined by one edge (1–4): blocking a span across it splits them.
	g := routingtest.Graph(t,
		[][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}, {30, 0}, {40, 0}, {40, 10}, {30, 10}},
		[][2]int32{{0, 1}, {1, 2}, {2, 3}, {0, 3}, {1, 4}, {4, 5}, {5, 6}, {6, 7}, {4, 7}})
	n, err := NewNormalizer(g, []routing.Location{
		{Node: 0, Name: "West Hall"}, {Node: 2, Name: "West Annex"},
		{Node: 5, Name: "East Hall"}, {Node: 6, Name: "East Annex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = n.Normalize(decode(t, `{"from": "West Hall", "to": "East Hall", "blocked": true}`))
	if err == nil || !strings.Contains(err.Error(), "allow_cutoff") {
		t.Fatalf("err = %v, want a cut-off refusal", err)
	}
}

func TestNormalizeBlocksThatLeaveEveryLocationReachableNeedNoConfirmation(t *testing.T) {
	obs := normalize(t, spurNormalizer(t), `{"edge_id": 0, "blocked": true}`)
	checkEdges(t, obs.Edges, obs.Status, edge{0, 0, 1, 0})
}

func TestNormalizeAllowCutoffBlocksExactlyWhatWasAskedFor(t *testing.T) {
	n := spurNormalizer(t)
	obs := normalize(t, n, `{"edge_id": 4, "blocked": true, "allow_cutoff": true}`)
	if obs.Status != edgeweights.StatusBlocked || !strings.Contains(obs.Summary, "Spur Cafe") {
		t.Fatalf("observation = %+v, want a block whose summary names the cut-off location", obs)
	}
	obs = normalize(t, n, `{"from": "Spur Cafe", "to": "Far Hall", "blocked": true, "allow_cutoff": true}`)
	checkEdges(t, obs.Edges, obs.Status, edge{4, 0, 4, 0}, edge{0, 0, 1, 0}, edge{1, 1, 2, 0})
}

func TestNormalizeAllowCutoffOnlyGoesWithBlocked(t *testing.T) {
	if _, err := spurNormalizer(t).Normalize(decode(t, `{"edge_id": 4, "seconds": 9, "allow_cutoff": true}`)); err == nil ||
		!strings.Contains(err.Error(), "allow_cutoff") {
		t.Fatalf("err = %v, want one about allow_cutoff", err)
	}
}

func TestNormalizeStoresTimesAtTheDatabasesMicrosecondPrecision(t *testing.T) {
	n := testNormalizer(t)
	n.now = func() time.Time { return now.Add(123456789 * time.Nanosecond) }
	obs := normalize(t, n, `{"edge_id": 0, "seconds": 9, "ttl": "90s"}`)
	if want := now.Add(123456 * time.Microsecond); !obs.ObservedAt.Equal(want) {
		t.Errorf("observed_at = %v, want %v", obs.ObservedAt, want)
	}
	obs = normalize(t, n, `{"edge_id": 0, "seconds": 9, "observed_at": "2026-11-06T19:00:00.987654321Z"}`)
	if want := time.Date(2026, 11, 6, 19, 0, 0, 987654000, time.UTC); !obs.ObservedAt.Equal(want) {
		t.Errorf("observed_at = %v, want %v", obs.ObservedAt, want)
	}
}

func TestNormalizeRejectsATTLUnderASecond(t *testing.T) {
	if _, err := testNormalizer(t).Normalize(decode(t, `{"edge_id": 0, "blocked": true, "ttl": "100ns"}`)); err == nil ||
		!strings.Contains(err.Error(), "ttl") {
		t.Fatalf("err = %v, want a ttl error", err)
	}
}

func TestNormalizeGivesZeroLengthEdgesAPositiveWeight(t *testing.T) {
	g := routingtest.Graph(t, [][2]float64{{0, 0}, {10, 0}, {10, 0}, {20, 0}}, [][2]int32{{0, 1}, {1, 2}, {2, 3}})
	n, err := NewNormalizer(g, nil)
	if err != nil {
		t.Fatal(err)
	}
	obs := normalize(t, n, `{"from": 0, "to": 3, "seconds": 20}`)
	total := 0.0
	for _, e := range obs.Edges {
		if !(*e.WeightSeconds > 0) {
			t.Fatalf("edge %d weight %v, want > 0 (the database requires it)", e.EdgeID, *e.WeightSeconds)
		}
		total += *e.WeightSeconds
	}
	if math.Abs(total-20) > 0.01 {
		t.Fatalf("weights add up to %v, want about 20", total)
	}
}
