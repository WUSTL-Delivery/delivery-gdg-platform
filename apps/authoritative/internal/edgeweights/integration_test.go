//go:build integration

// Integration tests against Postgres + PostgREST with the real migration.
// Run them with scripts/test-edge-weights.sh.
package edgeweights_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ew "github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights/edgeweightstest"
)

var ctx = context.Background()

func ptr[T any](v T) *T { return &v }

// at is a time Postgres stores exactly (microseconds, UTC).
func at(d time.Duration) time.Time { return time.Now().UTC().Truncate(time.Second).Add(d) }

func obs(status ew.Status, observed time.Time, edges ...ew.EdgeWrite) ew.Observation {
	o := ew.Observation{Status: status, ObservedAt: observed, FromNode: edges[0].NodeA, ToNode: edges[len(edges)-1].NodeB,
		Summary: "integration test", Raw: json.RawMessage(`{"test":true}`), Edges: edges}
	if status == ew.StatusSet {
		total := 0.0
		for _, e := range edges {
			total += *e.WeightSeconds
		}
		o.TotalSeconds = &total
	}
	return o
}

func edge(id int, a, b int32, seconds *float64) ew.EdgeWrite {
	return ew.EdgeWrite{EdgeID: id, NodeA: a, NodeB: b, WeightSeconds: seconds}
}

func ingest(t *testing.T, c *ew.Client, version string, o ...ew.Observation) ew.IngestResponse {
	t.Helper()
	resp, err := c.Ingest(ctx, ew.IngestRequest{GraphVersion: version, Source: "manual", SubmittedBy: "integration", Observations: o})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func changes(t *testing.T, c *ew.Client, version string, after int64) []ew.Change {
	t.Helper()
	rows, err := c.Changes(ctx, version, after, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func byEdge(rows []ew.Change) map[int]ew.Change {
	m := map[int]ew.Change{}
	for _, r := range rows {
		m[r.EdgeID] = r
	}
	return m
}

func TestIntegrationIngestedRowsArePolledInRevisionOrder(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	t1 := at(-time.Minute)
	exp := t1.Add(2 * time.Hour)
	blocked := obs(ew.StatusBlocked, t1, edge(2, 3, 4, nil))
	blocked.ExpiresAt = &exp

	resp := ingest(t, c, v, obs(ew.StatusSet, t1, edge(0, 0, 95, ptr(10.0)), edge(9, 95, 96, ptr(20.0))), blocked)
	if len(resp.Observations) != 2 || resp.Observations[0].ObservationID <= 0 ||
		resp.Observations[0].EdgesWritten != 2 || resp.Observations[1].EdgesWritten != 1 ||
		resp.Observations[0].EdgesStale+resp.Observations[1].EdgesStale != 0 {
		t.Fatalf("response = %+v", resp)
	}

	rows := changes(t, c, v, 0)
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3: %+v", len(rows), rows)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].Revision <= rows[i-1].Revision {
			t.Fatalf("revisions not increasing: %d then %d", rows[i-1].Revision, rows[i].Revision)
		}
	}
	m := byEdge(rows)
	if r := m[0]; r.Status != ew.StatusSet || *r.WeightSeconds != 10 || r.NodeA != 0 || r.NodeB != 95 ||
		r.Source != "manual" || !r.ObservedAt.Equal(t1) || r.ExpiresAt != nil || r.GraphVersion != v {
		t.Errorf("edge 0 = %+v", r)
	}
	if r := m[9]; *r.WeightSeconds != 20 {
		t.Errorf("edge 9 = %+v", r)
	}
	if r := m[2]; r.Status != ew.StatusBlocked || r.WeightSeconds != nil || r.ExpiresAt == nil || !r.ExpiresAt.Equal(exp) {
		t.Errorf("edge 2 = %+v", r)
	}
	if more := changes(t, c, v, rows[2].Revision); len(more) != 0 {
		t.Fatalf("rows after the last revision: %+v", more)
	}
}

func TestIntegrationTheLatestObservationWinsWhateverTheArrivalOrder(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	t1 := at(-time.Minute)

	ingest(t, c, v, obs(ew.StatusSet, t1, edge(5, 1, 2, ptr(10.0))))
	resp := ingest(t, c, v, obs(ew.StatusSet, t1.Add(-time.Hour), edge(5, 1, 2, ptr(99.0))))
	if r := resp.Observations[0]; r.EdgesWritten != 0 || r.EdgesStale != 1 {
		t.Fatalf("older observation: %+v, want 0 written and 1 stale", r)
	}
	if r := changes(t, c, v, 0); len(r) != 1 || *r[0].WeightSeconds != 10 {
		t.Fatalf("rows = %+v, want edge 5 still at 10 s", r)
	}

	ingest(t, c, v, obs(ew.StatusSet, t1, edge(5, 1, 2, ptr(7.0)))) // same time: the later report wins
	if r := changes(t, c, v, 0); len(r) != 1 || *r[0].WeightSeconds != 7 {
		t.Fatalf("rows = %+v, want edge 5 at 7 s", r)
	}
}

func TestIntegrationAnExpiredOverrideCanBeReplacedByAnOlderObservation(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	expired := obs(ew.StatusBlocked, at(-3*time.Hour), edge(6, 1, 2, nil))
	expired.ExpiresAt = ptr(at(-2 * time.Hour))
	ingest(t, c, v, expired)

	resp := ingest(t, c, v, obs(ew.StatusSet, at(-4*time.Hour), edge(6, 1, 2, ptr(12.0))))
	if resp.Observations[0].EdgesWritten != 1 {
		t.Fatalf("response = %+v, want the expired override replaced", resp)
	}
	if r := changes(t, c, v, 0); r[0].Status != ew.StatusSet || *r[0].WeightSeconds != 12 {
		t.Fatalf("row = %+v", r[0])
	}
}

func TestIntegrationPollersSeeClears(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	ingest(t, c, v, obs(ew.StatusSet, at(-time.Minute), edge(7, 1, 2, ptr(10.0))))
	first := changes(t, c, v, 0)[0].Revision

	ingest(t, c, v, obs(ew.StatusCleared, at(0), edge(7, 1, 2, nil)))
	rows := changes(t, c, v, first)
	if len(rows) != 1 || rows[0].Status != ew.StatusCleared || rows[0].WeightSeconds != nil || rows[0].Revision <= first {
		t.Fatalf("rows after revision %d = %+v", first, rows)
	}
}

func TestIntegrationTheDatabaseRejectsInvalidRowsAndWritesNothing(t *testing.T) {
	db := edgeweightstest.Open(t)
	c := db.Client(t)
	t1 := at(-time.Minute)
	cases := map[string]ew.IngestRequest{
		"set without a weight": {Observations: []ew.Observation{
			obs(ew.StatusSet, t1, edge(8, 1, 2, ptr(5.0))), // valid, must not be kept
			{Status: ew.StatusSet, ObservedAt: t1, TotalSeconds: ptr(5.0), Summary: "x", Raw: json.RawMessage(`{}`),
				Edges: []ew.EdgeWrite{edge(9, 2, 3, nil)}},
		}},
		"nodes out of order": {Observations: []ew.Observation{obs(ew.StatusSet, t1, edge(8, 2, 1, ptr(5.0)))}},
		"zero weight":        {Observations: []ew.Observation{obs(ew.StatusSet, t1, edge(8, 1, 2, ptr(0.0)))}},
		"unknown status":     {Observations: []ew.Observation{obs("closed", t1, edge(8, 1, 2, nil))}},
	}
	for name, req := range cases {
		v := edgeweightstest.NewVersion(t)
		req.GraphVersion, req.Source = v, "manual"
		_, err := c.Ingest(ctx, req)
		var apiErr *ew.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "23514" {
			t.Errorf("%s: err = %v, want a check violation (23514)", name, err)
		}
		if rows := changes(t, c, v, 0); len(rows) != 0 {
			t.Errorf("%s: %d rows written, want none", name, len(rows))
		}
	}

	_, err := c.Ingest(ctx, ew.IngestRequest{Source: "manual", Observations: []ew.Observation{}})
	var apiErr *ew.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "22023" {
		t.Errorf("missing graph_version: err = %v, want 22023", err)
	}
}

func TestIntegrationOnlyTheServiceRoleCanReachTheTables(t *testing.T) {
	db := edgeweightstest.Open(t)
	for _, role := range []string{"anon", "authenticated"} {
		for _, p := range []string{"/edge_weights", "/edge_weight_observations", "/edge_weights_active"} {
			if status, body := db.Do(t, role, "GET", p, ""); status != 401 && status != 403 {
				t.Errorf("%s GET %s: %d %s", role, p, status, body)
			}
		}
		status, body := db.Do(t, role, "POST", "/rpc/ingest_edge_weights", `{"payload":{}}`)
		if status != 401 && status != 403 && status != 404 {
			t.Errorf("%s calling ingest_edge_weights: %d %s", role, status, body)
		}
	}
	if status, body := db.Do(t, "service_role", "GET", "/edge_weights?limit=1", ""); status != 200 {
		t.Errorf("service_role GET /edge_weights: %d %s", status, body)
	}
}

func TestIntegrationHandEditsGetANewRevision(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	ingest(t, c, v, obs(ew.StatusSet, at(-time.Minute), edge(10, 1, 2, ptr(5.0))))
	before := changes(t, c, v, 0)[0]

	status, body := db.Do(t, "service_role", "PATCH",
		fmt.Sprintf("/edge_weights?graph_version=eq.%s&edge_id=eq.10", v), `{"weight_seconds": 8}`)
	if status != 204 {
		t.Fatalf("PATCH: %d %s", status, body)
	}
	rows := changes(t, c, v, before.Revision)
	if len(rows) != 1 || *rows[0].WeightSeconds != 8 || !rows[0].UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("rows after revision %d = %+v", before.Revision, rows)
	}
}

func TestIntegrationConcurrentWritersGetDistinctRevisions(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Ingest(ctx, ew.IngestRequest{GraphVersion: v, Source: "manual",
				Observations: []ew.Observation{obs(ew.StatusSet, at(-time.Minute), edge(i, int32(i), int32(i+1), ptr(float64(i+1))))}})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows := changes(t, c, v, 0)
	if len(rows) != 20 {
		t.Fatalf("got %d rows, want 20", len(rows))
	}
	revs := map[int64]bool{}
	for i, r := range rows {
		if revs[r.Revision] || (i > 0 && r.Revision <= rows[i-1].Revision) {
			t.Fatalf("revisions not unique and increasing: %+v", rows)
		}
		revs[r.Revision] = true
	}
}

func TestIntegrationActiveViewShowsTheOverridesInEffect(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	soon := obs(ew.StatusBlocked, at(-time.Minute), edge(2, 2, 3, nil))
	soon.ExpiresAt = ptr(at(time.Hour))
	expired := obs(ew.StatusSet, at(-3*time.Hour), edge(4, 4, 5, ptr(3.0)))
	expired.ExpiresAt = ptr(at(-2 * time.Hour))
	noted := obs(ew.StatusSet, at(-time.Minute), edge(1, 1, 2, ptr(3.0)))
	noted.Note = "measured on foot"
	ingest(t, c, v, noted, soon, obs(ew.StatusCleared, at(-time.Minute), edge(3, 3, 4, nil)), expired)

	status, body := db.Do(t, "service_role", "GET", "/edge_weights_active?graph_version=eq."+v+"&order=edge_id", "")
	if status != 200 {
		t.Fatalf("GET edge_weights_active: %d %s", status, body)
	}
	var rows []struct {
		EdgeID      int    `json:"edge_id"`
		SubmittedBy string `json:"submitted_by"`
		Summary     string `json:"summary"`
		Note        string `json:"note"`
	}
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, r := range rows {
		ids = append(ids, r.EdgeID)
	}
	if !slices.Equal(ids, []int{1, 2}) || rows[0].Note != "measured on foot" || rows[0].SubmittedBy != "integration" ||
		!strings.Contains(rows[0].Summary, "integration") {
		t.Fatalf("active rows = %+v", rows)
	}
}

func TestIntegrationDeletingAnActiveOverrideIsRefused(t *testing.T) {
	db := edgeweightstest.Open(t)
	c, v := db.Client(t), edgeweightstest.NewVersion(t)
	ingest(t, c, v, obs(ew.StatusSet, at(-time.Minute), edge(11, 1, 2, ptr(5.0))))
	path := fmt.Sprintf("/edge_weights?graph_version=eq.%s&edge_id=eq.11", v)

	// Routers never see a delete, so they'd keep the override forever.
	status, body := db.Do(t, "service_role", "DELETE", path, "")
	if status < 400 || !strings.Contains(body, "cleared") {
		t.Fatalf("DELETE of an active override: %d %s", status, body)
	}
	if rows := changes(t, c, v, 0); len(rows) != 1 {
		t.Fatalf("%d rows after the refused delete, want 1", len(rows))
	}

	// Clearing it first reaches the routers; then the row may go.
	if status, body := db.Do(t, "service_role", "PATCH", path, `{"status": "cleared", "weight_seconds": null}`); status != 204 {
		t.Fatalf("PATCH to cleared: %d %s", status, body)
	}
	if status, body := db.Do(t, "service_role", "DELETE", path, ""); status != 204 {
		t.Fatalf("DELETE of a cleared row: %d %s", status, body)
	}
	if rows := changes(t, c, v, 0); len(rows) != 0 {
		t.Fatalf("%d rows after deleting the cleared row, want 0", len(rows))
	}
}
