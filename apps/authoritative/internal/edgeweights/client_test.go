package edgeweights

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL+"/rest/v1", "sb_secret_test", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func checkAuth(t *testing.T, r *http.Request) {
	t.Helper()
	if got := r.Header.Get("apikey"); got != "sb_secret_test" {
		t.Errorf("apikey header = %q", got)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer sb_secret_test" {
		t.Errorf("Authorization header = %q", got)
	}
}

func TestIngestCallsTheDatabaseFunctionWithThePayload(t *testing.T) {
	var body []byte
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/rest/v1/rpc/ingest_edge_weights" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		checkAuth(t, r)
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		body, _ = io.ReadAll(r.Body)
		io.WriteString(w, `{"observations":[{"observation_id":7,"edges_written":1,"edges_stale":1}]}`)
	})

	observed := time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC)
	expires := observed.Add(2 * time.Hour)
	total, half := 25.0, 12.5
	resp, err := c.Ingest(context.Background(), IngestRequest{
		GraphVersion: "3f24b7ac8ac5229b",
		Source:       "manual",
		SubmittedBy:  "george",
		Observations: []Observation{{
			Status:       StatusSet,
			ObservedAt:   observed,
			ExpiresAt:    &expires,
			TotalSeconds: &total,
			FromNode:     0,
			ToNode:       96,
			Summary:      "node 0 → node 96: 25s over 2 edges",
			Note:         "walked it",
			Raw:          json.RawMessage(`{"from":0,"to":96,"seconds":25}`),
			Edges: []EdgeWrite{
				{EdgeID: 0, NodeA: 0, NodeB: 95, WeightSeconds: &half},
				{EdgeID: 9, NodeA: 95, NodeB: 96, WeightSeconds: &half},
			},
		}, {
			Status:     StatusBlocked,
			ObservedAt: observed,
			FromNode:   3,
			ToNode:     4,
			Summary:    "edge 2 (nodes 3–4): blocked",
			Raw:        json.RawMessage(`{"edge_id":2,"blocked":true}`),
			Edges:      []EdgeWrite{{EdgeID: 2, NodeA: 3, NodeB: 4}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The names here are read by ingest_edge_weights() in the SQL migration.
	want := `{"payload":{
		"graph_version":"3f24b7ac8ac5229b","source":"manual","submitted_by":"george",
		"observations":[
			{"status":"set","observed_at":"2026-11-06T20:00:00Z","expires_at":"2026-11-06T22:00:00Z",
			 "total_seconds":25,"from_node":0,"to_node":96,"summary":"node 0 → node 96: 25s over 2 edges",
			 "note":"walked it","raw":{"from":0,"to":96,"seconds":25},
			 "edges":[{"edge_id":0,"node_a":0,"node_b":95,"weight_seconds":12.5},
			          {"edge_id":9,"node_a":95,"node_b":96,"weight_seconds":12.5}]},
			{"status":"blocked","observed_at":"2026-11-06T20:00:00Z","from_node":3,"to_node":4,
			 "summary":"edge 2 (nodes 3–4): blocked","raw":{"edge_id":2,"blocked":true},
			 "edges":[{"edge_id":2,"node_a":3,"node_b":4,"weight_seconds":null}]}]}}`
	assertSameJSON(t, body, []byte(want))

	wantResp := IngestResponse{Observations: []IngestResult{{ObservationID: 7, EdgesWritten: 1, EdgesStale: 1}}}
	if !reflect.DeepEqual(resp, wantResp) {
		t.Fatalf("response = %+v, want %+v", resp, wantResp)
	}
}

func TestChangesReadsRowsAfterARevisionInRevisionOrder(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rest/v1/edge_weights" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		checkAuth(t, r)
		q := r.URL.Query()
		for k, v := range map[string]string{
			"graph_version": "eq.3f24b7ac8ac5229b",
			"revision":      "gt.41",
			"order":         "revision.asc",
			"limit":         "2",
		} {
			if got := q.Get(k); got != v {
				t.Errorf("query %s = %q, want %q", k, got, v)
			}
		}
		io.WriteString(w, `[
			{"graph_version":"3f24b7ac8ac5229b","edge_id":0,"node_a":0,"node_b":95,"status":"set",
			 "weight_seconds":12.5,"source":"manual","observed_at":"2026-11-06T20:00:00+00:00",
			 "expires_at":null,"updated_at":"2026-11-06T20:00:01.123456+00:00","revision":42},
			{"graph_version":"3f24b7ac8ac5229b","edge_id":9,"node_a":95,"node_b":96,"status":"blocked",
			 "weight_seconds":null,"source":"manual","observed_at":"2026-11-06T20:05:00+00:00",
			 "expires_at":"2026-11-06T22:05:00+00:00","updated_at":"2026-11-06T20:05:00.5+00:00","revision":43}]`)
	})

	rows, err := c.Changes(context.Background(), "3f24b7ac8ac5229b", 41, 2)
	if err != nil {
		t.Fatal(err)
	}
	half := 12.5
	expires := time.Date(2026, 11, 6, 22, 5, 0, 0, time.UTC)
	want := []Change{
		{GraphVersion: "3f24b7ac8ac5229b", EdgeID: 0, NodeA: 0, NodeB: 95, Status: StatusSet, WeightSeconds: &half,
			Source: "manual", ObservedAt: time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 11, 6, 20, 0, 1, 123456000, time.UTC), Revision: 42},
		{GraphVersion: "3f24b7ac8ac5229b", EdgeID: 9, NodeA: 95, NodeB: 96, Status: StatusBlocked,
			Source: "manual", ObservedAt: time.Date(2026, 11, 6, 20, 5, 0, 0, time.UTC), ExpiresAt: &expires,
			UpdatedAt: time.Date(2026, 11, 6, 20, 5, 0, 500000000, time.UTC), Revision: 43},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(rows), len(want))
	}
	for i := range want {
		if !sameChange(rows[i], want[i]) {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestClientReturnsPostgRESTErrorDetails(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"code":"23514","details":"Failing row contains (...).","hint":null,
			"message":"new row for relation \"edge_weights\" violates check constraint \"edge_weights_check\""}`)
	})
	_, err := c.Ingest(context.Background(), IngestRequest{GraphVersion: "v", Source: "manual"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want *APIError", err, err)
	}
	if apiErr.Status != 400 || apiErr.Code != "23514" || !strings.Contains(apiErr.Error(), "violates check constraint") {
		t.Fatalf("APIError = %+v / %q", apiErr, apiErr.Error())
	}
}

func TestClientReturnsNonJSONErrorBodies(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, "<html>Bad Gateway</html>")
	})
	_, err := c.Changes(context.Background(), "v", 0, 10)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 502 || !strings.Contains(apiErr.Error(), "Bad Gateway") {
		t.Fatalf("err = %v, want *APIError with status 502 mentioning the body", err)
	}
}

func TestNewClientValidatesItsArguments(t *testing.T) {
	cases := []struct {
		name, url, key string
	}{
		{"no key", "https://abc.supabase.co/rest/v1", ""},
		{"no url", "", "sb_secret_x"},
		{"url without scheme", "abc.supabase.co/rest/v1", "sb_secret_x"},
	}
	for _, c := range cases {
		if _, err := NewClient(c.url, c.key, nil); err == nil {
			t.Errorf("%s: NewClient succeeded, want an error", c.name)
		}
	}
}

func TestSupabaseRESTURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://abc.supabase.co":  "https://abc.supabase.co/rest/v1",
		"https://abc.supabase.co/": "https://abc.supabase.co/rest/v1",
	} {
		if got := SupabaseRESTURL(in); got != want {
			t.Errorf("SupabaseRESTURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func assertSameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("got invalid JSON %s: %v", got, err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("want invalid JSON: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", got, want)
	}
}

func sameChange(a, b Change) bool {
	eqF := func(x, y *float64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	eqT := func(x, y *time.Time) bool { return (x == nil) == (y == nil) && (x == nil || x.Equal(*y)) }
	return a.GraphVersion == b.GraphVersion && a.EdgeID == b.EdgeID && a.NodeA == b.NodeA && a.NodeB == b.NodeB &&
		a.Status == b.Status && eqF(a.WeightSeconds, b.WeightSeconds) && a.Source == b.Source &&
		a.ObservedAt.Equal(b.ObservedAt) && eqT(a.ExpiresAt, b.ExpiresAt) && a.UpdatedAt.Equal(b.UpdatedAt) &&
		a.Revision == b.Revision
}
