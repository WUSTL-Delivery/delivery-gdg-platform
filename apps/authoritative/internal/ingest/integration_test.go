//go:build integration

package ingest_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights/edgeweightstest"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/ingest"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing/routingtest"
)

// Manual input → ingest API → Supabase → Syncer → LiveGraph → A*, on the real campus graph.
func TestIntegrationManualInputChangesTheRoute(t *testing.T) {
	db := edgeweightstest.Open(t)
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	g := routingtest.CampusGraph(t)
	locs, err := routing.LoadLocations(routingtest.CampusGraphPath())
	if err != nil {
		t.Fatal(err)
	}
	norm, err := ingest.NewNormalizer(g, locs)
	if err != nil {
		t.Fatal(err)
	}
	client := db.Client(t)
	api, err := ingest.NewHandler(ingest.NewPipeline(norm, client), "integration-token-0123", discard)
	if err != nil {
		t.Fatal(err)
	}
	post := func(contentType, body string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/observations?submitted_by=integration", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer integration-token-0123")
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// The routing side: base weights from edge length, synced from Supabase.
	live, err := edgeweights.NewLiveGraph(g, edgeweights.LiveOptions{BaseSecondsPerPixel: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	syncer := edgeweights.NewSyncer(client, live, edgeweights.SyncOptions{Logger: discard})
	sync := func() {
		t.Helper()
		if _, err := syncer.SyncOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	route := func() routing.PathResult {
		t.Helper()
		res, err := live.AStar(90, 10) // DUC Dining → Tisch Park
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	sync()
	base := route()

	// Someone reports the trip takes half the estimate: the route keeps its path and costs that.
	post("application/json", fmt.Sprintf(
		`{"observations": [{"from": "DUC Dining", "to": "Tisch Park", "seconds": %v, "note": "timed it"}]}`, base.Cost/2))
	sync()
	if got := route(); !slices.Equal(got.Path, base.Path) || math.Abs(got.Cost-base.Cost/2) > 1e-6 {
		t.Fatalf("after reporting %v s: cost %v over %d nodes, want the same path at half of %v",
			base.Cost/2, got.Cost, len(got.Path), base.Cost)
	}

	// Blocking an edge of that path (CSV this time) forces a detour. The ends of
	// the path are spurs (DUC Dining hangs off the network by one edge), so pick
	// the first edge from the middle that has one.
	u, v := detourableEdge(t, g, base.Path)
	post("text/csv", fmt.Sprintf("from,to,blocked,ttl\n%d,%d,yes,1h\n", u, v))
	sync()
	got := route()
	for i := 1; i < len(got.Path); i++ {
		if a, b := got.Path[i-1], got.Path[i]; (a == u && b == v) || (a == v && b == u) {
			t.Fatalf("route still uses the blocked edge %d–%d", u, v)
		}
	}
	if got.Cost <= base.Cost/2 {
		t.Fatalf("detour costs %v, want more than the %v of the blocked path", got.Cost, base.Cost/2)
	}

	// Clearing the span brings back the base route.
	post("application/json", `{"observations": [{"from": "DUC Dining", "to": "Tisch Park", "clear": true}]}`)
	sync()
	if got := route(); !slices.Equal(got.Path, base.Path) || math.Abs(got.Cost-base.Cost) > 1e-6 {
		t.Fatalf("after clearing: cost %v, want %v on the base path", got.Cost, base.Cost)
	}
}

// detourableEdge returns the first edge of path, from its middle on, whose
// removal still leaves a route from the path's start to its end.
func detourableEdge(t *testing.T, g *routing.Graph, path []int32) (int32, int32) {
	t.Helper()
	for i := len(path) / 2; i+1 < len(path); i++ {
		u, v := path[i], path[i+1]
		scratch := *g
		scratch.Weights = slices.Clone(g.Weights)
		for e, uv := range g.Edges {
			if (uv[0] == u && uv[1] == v) || (uv[0] == v && uv[1] == u) {
				scratch.Weights[e] = math.Inf(1)
			}
		}
		if _, err := scratch.AStar(path[0], path[len(path)-1]); err == nil {
			return u, v
		}
	}
	t.Fatal("no edge on the path has a detour")
	return 0, 0
}
