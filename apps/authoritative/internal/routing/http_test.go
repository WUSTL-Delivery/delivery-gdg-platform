package routing

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type testWeights struct {
	Slot    string        `json:"slot"`
	Clock   string        `json:"clock"`
	Live    bool          `json:"live"`
	Version uint64        `json:"version"`
	Nodes   int           `json:"nodes"`
	Edges   int           `json:"edges"`
	Weights []*float64    `json:"weights"`
	Changed []int32       `json:"changed"`
	Traffic []EdgeTraffic `json:"traffic"`
}

func newTestAPI(t *testing.T) (*httptest.Server, *Router) {
	t.Helper()
	g, _ := testHallGraph(t)
	r, err := NewRouter(g)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := NewTrafficSource(g, g.FileWeights, TrafficConfig{
		Waves:          []Wave{{Name: "test wave", Building: "Test Hall", Start: Clock(12, 50), Pedestrians: 100}},
		CrowdThreshold: 10, CrowdSpeedFactor: 1.0 / 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterHTTP(mux, r, NewUpdater(r, src, campusLoc(t)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, r
}

func getJSON(t *testing.T, url string, wantStatus int, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("GET %s: status %d, want %d", url, resp.StatusCode, wantStatus)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("GET %s: Access-Control-Allow-Origin %q, want *", url, got)
	}
	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHTTPWeights(t *testing.T) {
	srv, r := newTestAPI(t)
	var live testWeights
	getJSON(t, srv.URL+"/routing/weights", 200, &live)
	if !live.Live || live.Version != r.Snapshot().Version || live.Edges != len(live.Weights) || live.Nodes != r.Graph().NumNodes() {
		t.Fatalf("live response: %+v", live)
	}

	var rush, before testWeights
	getJSON(t, srv.URL+"/routing/weights?at=12:50", 200, &rush)
	getJSON(t, srv.URL+"/routing/weights?at=12:49", 200, &before)
	if rush.Live || rush.Clock != "12:50" || len(rush.Changed) == 0 {
		t.Fatalf("12:50 preview: live %v, clock %q, %d changed", rush.Live, rush.Clock, len(rush.Changed))
	}
	if e := rush.Changed[0]; *rush.Weights[e] != 3 {
		t.Fatalf("slowed edge %d has weight %v, want 3", e, *rush.Weights[e])
	}
	if len(rush.Traffic) != len(rush.Changed) || !rush.Traffic[0].Crowded || rush.Traffic[0].Pedestrians <= 0 {
		t.Fatalf("12:50 traffic: %+v (changed %v)", rush.Traffic, rush.Changed)
	}
	if before.Clock != "12:49" || len(before.Changed) != 0 || len(before.Traffic) != 0 {
		t.Fatalf("12:49 preview: clock %q, %d changed, %d with traffic", before.Clock, len(before.Changed), len(before.Traffic))
	}
	if r.Snapshot().Version != live.Version {
		t.Fatal("a preview changed the live weights")
	}
	getJSON(t, srv.URL+"/routing/weights?at=noon", 400, nil)
}

func TestHTTPBlockedEdgeIsNull(t *testing.T) {
	srv, r := newTestAPI(t)
	w := append([]float64(nil), r.Graph().FileWeights...)
	w[5] = math.Inf(1)
	if err := r.SetWeights(w, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var got testWeights
	getJSON(t, srv.URL+"/routing/weights", 200, &got)
	if got.Weights[5] != nil || got.Weights[4] == nil {
		t.Fatal("want null for the blocked edge only")
	}
}

// A page opened as a local file must pass Chrome's preflight before calling localhost.
func TestHTTPPreflight(t *testing.T) {
	srv, _ := newTestAPI(t)
	req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/routing/weights", nil)
	req.Header.Set("Origin", "null")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Private-Network", "true")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	h := resp.Header
	if resp.StatusCode != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "*" ||
		h.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatalf("preflight: status %d, headers %v", resp.StatusCode, h)
	}
}

func TestHTTPRoute(t *testing.T) {
	srv, r := newTestAPI(t)
	var res routeResponse
	getJSON(t, srv.URL+"/routing/route?from=191&to=79", 200, &res)
	if res.Path[0] != 191 || res.Path[len(res.Path)-1] != 79 || !res.Live {
		t.Fatalf("route: %+v", res)
	}
	direct, _ := r.Route(191, 79)
	if res.Cost != direct.Cost {
		t.Fatalf("HTTP cost %v, Router cost %v", res.Cost, direct.Cost)
	}
	var rush routeResponse
	getJSON(t, srv.URL+"/routing/route?from=191&to=79&at=12:50", 200, &rush)
	if rush.Live || rush.Cost < res.Cost {
		t.Fatalf("12:50 route: live %v, cost %v (normal %v)", rush.Live, rush.Cost, res.Cost)
	}
	getJSON(t, srv.URL+"/routing/route?from=x&to=79", 400, nil)
	getJSON(t, srv.URL+"/routing/route?from=1&to=99999", 400, nil)
}
