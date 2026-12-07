package ingest

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
)

const testToken = "test-token-0123456789"

func testHandler(t *testing.T, store *fakeStore) http.Handler {
	t.Helper()
	h, err := NewHandler(NewPipeline(testNormalizer(t), store), testToken, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(t *testing.T, h http.Handler, method, target, contentType, body string, auth bool) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+testToken)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: response is not a JSON object (%d): %s", method, target, rec.Code, rec.Body)
	}
	return rec, out
}

func problems(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["problems"].([]any)
	if !ok {
		t.Fatalf("no problems in %v", body)
	}
	var out []map[string]any
	for _, p := range raw {
		out = append(out, p.(map[string]any))
	}
	return out
}

func TestPostJSONWritesObservations(t *testing.T) {
	store := &fakeStore{nextID: 6}
	rec, body := do(t, testHandler(t, store), "POST", "/v1/observations", "application/json", `{
		"submitted_by": "george",
		"observations": [
			{"from": "DUC Dining", "to": "Tisch Park", "minutes": 2},
			{"edge_id": 3, "blocked": true, "ttl": "2h", "note": "construction"}
		]}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %v", rec.Code, body)
	}
	if len(store.reqs) != 1 || store.reqs[0].Source != "manual" || store.reqs[0].SubmittedBy != "george" ||
		len(store.reqs[0].Observations) != 2 {
		t.Fatalf("store got %+v", store.reqs)
	}
	obs := body["observations"].([]any)
	first := obs[0].(map[string]any)
	if first["observation_id"] != 7.0 || len(first["edges"].([]any)) != 3 || body["dry_run"] != false {
		t.Fatalf("response = %v", body)
	}
}

func TestPostCSVWritesObservations(t *testing.T) {
	store := &fakeStore{}
	csv := "\ufeffFrom, To ,seconds,note,blocked\n" +
		"DUC Dining,Tisch Park,120,\"walked, at noon\",\n" +
		",,,,\n" +
		"3,4,,,yes\n"
	rec, body := do(t, testHandler(t, store), "POST", "/v1/observations?source=survey&submitted_by=ops",
		"text/csv; charset=utf-8", csv, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %v", rec.Code, body)
	}
	req := store.reqs[0]
	if req.Source != "survey" || req.SubmittedBy != "ops" || len(req.Observations) != 2 {
		t.Fatalf("store got source %q, submitter %q, %d observations", req.Source, req.SubmittedBy, len(req.Observations))
	}
	first, second := req.Observations[0], req.Observations[1]
	if *first.TotalSeconds != 120 || first.Note != "walked, at noon" || len(first.Edges) != 3 {
		t.Errorf("first = %+v", first)
	}
	if second.Status != "blocked" || second.Edges[0].EdgeID != 4 {
		t.Errorf("second = %+v", second)
	}
	assertJSON(t, first.Raw, `{"from":"DUC Dining","to":"Tisch Park","seconds":120,"note":"walked, at noon"}`)
}

func TestEndpointsRequireTheToken(t *testing.T) {
	store := &fakeStore{}
	h := testHandler(t, store)
	for _, c := range []struct{ method, target, header string }{
		{"POST", "/v1/observations", ""},
		{"POST", "/v1/observations", "Bearer wrong-token"},
		{"POST", "/v1/observations", testToken},
		{"GET", "/v1/locations", ""},
	} {
		req := httptest.NewRequest(c.method, c.target, strings.NewReader(`{"observations":[{"edge_id":0,"seconds":9}]}`))
		req.Header.Set("Content-Type", "application/json")
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s %s with %q: status %d", c.method, c.target, c.header, rec.Code)
		}
	}
	if len(store.reqs) != 0 {
		t.Fatalf("unauthorized requests reached the store")
	}
}

func TestHealthzNeedsNoTokenAndReportsTheGraph(t *testing.T) {
	rec, body := do(t, testHandler(t, &fakeStore{}), "GET", "/healthz", "", "", false)
	if rec.Code != http.StatusOK || body["graph_version"] != testNormalizer(t).GraphVersion() {
		t.Fatalf("status %d, body %v", rec.Code, body)
	}
}

func TestPostReportsEveryInvalidObservation(t *testing.T) {
	store := &fakeStore{}
	rec, body := do(t, testHandler(t, store), "POST", "/v1/observations", "application/json", `{"observations": [
		{"edge_id": 0, "secs": 9},
		{"edge_id": 0, "seconds": 9},
		{"edge_id": 99, "seconds": 9}
	]}`, true)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d: %v", rec.Code, body)
	}
	ps := problems(t, body)
	if len(ps) != 2 || ps[0]["index"] != 0.0 || !strings.Contains(ps[0]["error"].(string), "secs") ||
		ps[1]["index"] != 2.0 || !strings.Contains(ps[1]["error"].(string), "edge_id 99") {
		t.Fatalf("problems = %v", ps)
	}
	if len(store.reqs) != 0 {
		t.Fatal("an invalid batch reached the store")
	}
}

func TestPostCSVReportsProblemsByLine(t *testing.T) {
	csv := "from,to,seconds\n" +
		"0,1,abc\n" +
		"0,1,9\n" +
		"\"0\n\",3,9\n" + // quoted newline: this record spans lines 4–5
		"0,Mudd Field,9\n"
	rec, body := do(t, testHandler(t, &fakeStore{}), "POST", "/v1/observations", "text/csv", csv, true)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d: %v", rec.Code, body)
	}
	ps := problems(t, body)
	if len(ps) != 2 || ps[0]["line"] != 2.0 || !strings.Contains(ps[0]["error"].(string), "seconds") ||
		ps[1]["line"] != 6.0 || !strings.Contains(ps[1]["error"].(string), "Mudd Field") {
		t.Fatalf("problems = %v", ps)
	}
}

func TestPostRejectsUnusableRequests(t *testing.T) {
	big := `{"observations":[` + strings.Repeat(`{"edge_id":0,"seconds":9,"note":"`+strings.Repeat("x", 900)+`"},`, 1200) +
		`{"edge_id":0,"seconds":9}]}`
	cases := []struct {
		name, contentType, body string
		status                  int
	}{
		{"broken JSON", "application/json", `{"observations": [`, 400},
		{"unknown top-level field", "application/json", `{"observation": []}`, 400},
		{"trailing data", "application/json", `{"observations": [{"edge_id":0,"seconds":9}]} {}`, 400},
		{"no observations", "application/json", `{"observations": []}`, 400},
		{"bad source", "application/json", `{"source": "Field Team", "observations": [{"edge_id":0,"seconds":9}]}`, 400},
		{"plain text", "text/plain", `edge 0 takes 9 seconds`, 415},
		{"unknown CSV column", "text/csv", "edge,seconds\n0,9\n", 400},
		{"repeated CSV column", "text/csv", "edge_id,seconds,seconds\n0,9,9\n", 400},
		{"CSV without rows", "text/csv", "edge_id,seconds\n", 400},
		{"too large", "application/json", big, 413},
	}
	for _, c := range cases {
		store := &fakeStore{}
		rec, body := do(t, testHandler(t, store), "POST", "/v1/observations", c.contentType, c.body, true)
		if rec.Code != c.status || body["error"] == nil {
			t.Errorf("%s: status %d, body %v; want %d with an error", c.name, rec.Code, body, c.status)
		}
		if len(store.reqs) != 0 {
			t.Errorf("%s: reached the store", c.name)
		}
	}
}

func TestPostDryRunDoesNotWrite(t *testing.T) {
	store := &fakeStore{}
	rec, body := do(t, testHandler(t, store), "POST", "/v1/observations?dry_run=true", "application/json",
		`{"observations": [{"from": 0, "to": 3, "seconds": 120}]}`, true)
	if rec.Code != http.StatusOK || body["dry_run"] != true || len(store.reqs) != 0 {
		t.Fatalf("status %d, body %v, store calls %d", rec.Code, body, len(store.reqs))
	}
	edges := body["observations"].([]any)[0].(map[string]any)["edges"].([]any)
	if len(edges) != 3 || edges[2].(map[string]any)["weight_seconds"] != 60.0 {
		t.Fatalf("edges = %v", edges)
	}
}

func TestPostStoreFailureIsABadGateway(t *testing.T) {
	rec, body := do(t, testHandler(t, &fakeStore{err: errors.New("supabase: HTTP 503")}), "POST", "/v1/observations",
		"application/json", `{"observations": [{"edge_id": 0, "seconds": 9}]}`, true)
	if rec.Code != http.StatusBadGateway || body["error"] == nil {
		t.Fatalf("status %d, body %v", rec.Code, body)
	}
}

func TestGetLocationsListsNamesAndNodes(t *testing.T) {
	rec, body := do(t, testHandler(t, &fakeStore{}), "GET", "/v1/locations", "", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	locs := body["locations"].([]any)
	if len(locs) != len(testLocations) {
		t.Fatalf("got %d locations", len(locs))
	}
	first := locs[0].(map[string]any)
	if first["name"] != "DUC Dining" || first["node"] != 0.0 || first["pickup"] != true || first["dropoff"] != true {
		t.Fatalf("first location = %v", first)
	}
}

func TestNewHandlerRequiresAToken(t *testing.T) {
	if _, err := NewHandler(NewPipeline(testNormalizer(t), &fakeStore{}), "", slog.Default()); err == nil {
		t.Fatal("NewHandler accepted an empty token")
	}
}

func TestPostDryRunParameter(t *testing.T) {
	body := `{"observations": [{"edge_id": 0, "seconds": 9}]}`
	cases := []struct {
		query  string
		status int
		writes bool
	}{
		{"?dry_run", 200, false},
		{"?dry_run=", 200, false},
		{"?dry_run=1", 200, false},
		{"?dry_run=TRUE", 200, false},
		{"?dry_run=false", 200, true},
		{"?dry_run=maybe", 400, false},
		{"?dryrun=true", 400, false},
		{"?dry-run=true", 400, false},
		{"?dry_run=true&dry_run=false", 400, false},
	}
	for _, c := range cases {
		store := &fakeStore{}
		rec, out := do(t, testHandler(t, store), "POST", "/v1/observations"+c.query, "application/json", body, true)
		if rec.Code != c.status || (len(store.reqs) == 1) != c.writes {
			t.Errorf("%s: status %d, wrote %v (%v); want %d, wrote %v", c.query, rec.Code, len(store.reqs) == 1, out, c.status, c.writes)
		}
	}
}

func TestPostJSONTakesSourceAndSubmitterFromTheQueryToo(t *testing.T) {
	store := &fakeStore{}
	rec, out := do(t, testHandler(t, store), "POST", "/v1/observations?source=survey&submitted_by=ops", "application/json",
		`{"observations": [{"edge_id": 0, "seconds": 9}]}`, true)
	if rec.Code != 200 || store.reqs[0].Source != "survey" || store.reqs[0].SubmittedBy != "ops" {
		t.Fatalf("status %d (%v), store got %+v", rec.Code, out, store.reqs)
	}

	rec, out = do(t, testHandler(t, &fakeStore{}), "POST", "/v1/observations?source=survey", "application/json",
		`{"source": "manual", "observations": [{"edge_id": 0, "seconds": 9}]}`, true)
	if rec.Code != 400 {
		t.Fatalf("conflicting sources: status %d (%v), want 400", rec.Code, out)
	}
}

func TestAuthSchemeIsCaseInsensitive(t *testing.T) {
	for _, scheme := range []string{"bearer", "BEARER"} {
		store := &fakeStore{}
		req := httptest.NewRequest("POST", "/v1/observations", strings.NewReader(`{"observations": [{"edge_id": 0, "seconds": 9}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", scheme+" "+testToken)
		rec := httptest.NewRecorder()
		testHandler(t, store).ServeHTTP(rec, req)
		if rec.Code != 200 || len(store.reqs) != 1 {
			t.Errorf("%q scheme: status %d", scheme, rec.Code)
		}
	}
}

func TestPostCSVIgnoresUnnamedEmptyColumns(t *testing.T) {
	store := &fakeStore{}
	rec, out := do(t, testHandler(t, store), "POST", "/v1/observations", "text/csv", "from,to,seconds,\n0,1,9,\n", true)
	if rec.Code != 200 || len(store.reqs) != 1 {
		t.Fatalf("status %d: %v", rec.Code, out)
	}
	rec, out = do(t, testHandler(t, &fakeStore{}), "POST", "/v1/observations", "text/csv", "from,to,seconds,\n0,1,9,oops\n", true)
	if rec.Code != 422 || problems(t, out)[0]["line"] != 2.0 {
		t.Fatalf("value under an unnamed column: status %d: %v", rec.Code, out)
	}
}

func TestPostSaysWhetherResendingCanHelp(t *testing.T) {
	cases := []struct {
		err           error
		want, notWant string
	}{
		{&edgeweights.APIError{Status: 404, Code: "PGRST202", Message: "Could not find the function public.ingest_edge_weights(payload)"},
			"PGRST202", "try again"},
		{errors.New("dial tcp: connection refused"), "try again", "PGRST"},
	}
	for _, c := range cases {
		rec, out := do(t, testHandler(t, &fakeStore{err: c.err}), "POST", "/v1/observations", "application/json",
			`{"observations": [{"edge_id": 0, "seconds": 9}]}`, true)
		msg, _ := out["error"].(string)
		if rec.Code != http.StatusBadGateway || !strings.Contains(msg, c.want) || strings.Contains(msg, c.notWant) {
			t.Errorf("store error %v: status %d, message %q", c.err, rec.Code, msg)
		}
	}
}
