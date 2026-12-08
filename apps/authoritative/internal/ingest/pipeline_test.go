package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
)

// fakeStore stands in for Supabase: it records requests and answers with one
// result per observation, numbering observations from nextID.
type fakeStore struct {
	reqs   []edgeweights.IngestRequest
	nextID int64
	stale  int // edges_stale to report for every observation
	err    error
	short  bool // answer with one result too few
}

func (f *fakeStore) Ingest(_ context.Context, req edgeweights.IngestRequest) (edgeweights.IngestResponse, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return edgeweights.IngestResponse{}, f.err
	}
	var resp edgeweights.IngestResponse
	for _, o := range req.Observations {
		f.nextID++
		resp.Observations = append(resp.Observations, edgeweights.IngestResult{
			ObservationID: f.nextID, EdgesWritten: len(o.Edges) - f.stale, EdgesStale: f.stale})
	}
	if f.short {
		resp.Observations = resp.Observations[:len(resp.Observations)-1]
	}
	return resp, nil
}

func inputs(t *testing.T, raw ...string) []Input {
	t.Helper()
	var out []Input
	for _, r := range raw {
		out = append(out, decode(t, r))
	}
	return out
}

func TestPipelineWritesTheNormalizedBatch(t *testing.T) {
	store := &fakeStore{nextID: 40, stale: 1}
	p := NewPipeline(testNormalizer(t), store)
	res, err := p.Ingest(context.Background(), Batch{
		Source:      "manual",
		SubmittedBy: "george",
		Inputs:      inputs(t, `{"from": 0, "to": 3, "seconds": 120}`, `{"edge_id": 3, "blocked": true}`),
	}, false)
	if err != nil {
		t.Fatal(err)
	}

	if len(store.reqs) != 1 {
		t.Fatalf("store called %d times, want 1", len(store.reqs))
	}
	req := store.reqs[0]
	if req.GraphVersion != edgeweights.GraphVersion(testGraph(t)) || req.Source != "manual" || req.SubmittedBy != "george" {
		t.Fatalf("request header = %q %q %q", req.GraphVersion, req.Source, req.SubmittedBy)
	}
	if len(req.Observations) != 2 || len(req.Observations[0].Edges) != 3 ||
		req.Observations[1].Status != edgeweights.StatusBlocked || req.Observations[1].Edges[0].EdgeID != 3 {
		t.Fatalf("observations = %+v", req.Observations)
	}

	if res.DryRun || res.GraphVersion != req.GraphVersion || len(res.Observations) != 2 {
		t.Fatalf("result = %+v", res)
	}
	first, second := res.Observations[0], res.Observations[1]
	if first.Index != 0 || first.ObservationID != 41 || first.EdgesWritten != 2 || first.EdgesStale != 1 ||
		len(first.Edges) != 3 || *first.TotalSeconds != 120 {
		t.Errorf("first result = %+v", first)
	}
	if second.Index != 1 || second.ObservationID != 42 || second.Status != edgeweights.StatusBlocked {
		t.Errorf("second result = %+v", second)
	}
}

func TestPipelineWritesNothingWhenAnyInputIsInvalid(t *testing.T) {
	store := &fakeStore{}
	p := NewPipeline(testNormalizer(t), store)
	_, err := p.Ingest(context.Background(), Batch{Source: "manual", Inputs: inputs(t,
		`{"edge_id": 0, "seconds": 9}`,
		`{"edge_id": 99, "seconds": 9}`,
		`{"from": 0, "to": "Mudd Field", "seconds": 9}`,
	)}, false)

	var inErr *InputError
	if !errors.As(err, &inErr) {
		t.Fatalf("err = %v, want *InputError", err)
	}
	if len(inErr.Problems) != 2 || inErr.Problems[0].Index != 1 || inErr.Problems[1].Index != 2 ||
		!strings.Contains(inErr.Problems[1].Error, "Mudd Field") {
		t.Fatalf("problems = %+v", inErr.Problems)
	}
	if len(store.reqs) != 0 {
		t.Fatalf("store called %d times, want 0", len(store.reqs))
	}
}

func TestPipelineDryRunValidatesWithoutWriting(t *testing.T) {
	store := &fakeStore{}
	p := NewPipeline(testNormalizer(t), store)
	res, err := p.Ingest(context.Background(), Batch{Source: "manual", Inputs: inputs(t,
		`{"from": "DUC Dining", "to": "Tisch Park", "seconds": 120}`)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.reqs) != 0 {
		t.Fatalf("dry run called the store")
	}
	if !res.DryRun || len(res.Observations) != 1 || len(res.Observations[0].Edges) != 3 ||
		res.Observations[0].ObservationID != 0 {
		t.Fatalf("result = %+v", res)
	}
}

func TestPipelineRejectsUnusableBatches(t *testing.T) {
	p := NewPipeline(testNormalizer(t), &fakeStore{})
	one := inputs(t, `{"edge_id": 0, "seconds": 9}`)
	tooMany := make([]Input, maxBatch+1)
	for i := range tooMany {
		tooMany[i] = one[0]
	}
	cases := map[string]Batch{
		"no inputs":          {Source: "manual"},
		"too many inputs":    {Source: "manual", Inputs: tooMany},
		"no source":          {Inputs: one},
		"source with spaces": {Source: "Manual Entry", Inputs: one},
		"long submitter":     {Source: "manual", SubmittedBy: strings.Repeat("x", 201), Inputs: one},
	}
	for name, b := range cases {
		if _, err := p.Ingest(context.Background(), b, false); !errors.Is(err, ErrInvalidBatch) {
			t.Errorf("%s: err = %v, want ErrInvalidBatch", name, err)
		}
	}
}

func TestPipelineReportsStoreFailures(t *testing.T) {
	p := NewPipeline(testNormalizer(t), &fakeStore{err: errors.New("connection refused")})
	_, err := p.Ingest(context.Background(), Batch{Source: "manual", Inputs: inputs(t, `{"edge_id": 0, "seconds": 9}`)}, false)
	var inErr *InputError
	if err == nil || errors.As(err, &inErr) || errors.Is(err, ErrInvalidBatch) || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("err = %v, want the store's error", err)
	}

	p = NewPipeline(testNormalizer(t), &fakeStore{short: true})
	if _, err := p.Ingest(context.Background(), Batch{Source: "manual", Inputs: inputs(t,
		`{"edge_id": 0, "seconds": 9}`, `{"edge_id": 1, "seconds": 9}`)}, false); err == nil {
		t.Fatal("a store answer with too few results was accepted")
	}
}

func TestInputErrorMarshalsItsProblems(t *testing.T) {
	b, err := json.Marshal(&InputError{Problems: []Problem{{Index: 3, Error: "edge_id 99 is not an edge"}}})
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, b, `{"problems":[{"index":3,"error":"edge_id 99 is not an edge"}]}`)
}

func assertJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("invalid JSON %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("JSON\n got: %s\nwant: %s", gb, wb)
	}
}
