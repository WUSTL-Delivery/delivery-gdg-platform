package ingest

import (
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
)

// maxBody is the largest request body accepted, about 1,000 observations.
const maxBody = 1 << 20

// csvColumns are the CSV header names; they match Input's JSON fields.
var csvColumns = []string{
	"edge_id", "from", "to", "seconds", "minutes", "duration", "weight",
	"blocked", "clear", "allow_cutoff", "observed_at", "expires_at", "ttl", "note",
}

// queryParams are the query parameters POST /v1/observations accepts. Any
// other is an error, so a typo like ?dryrun=true can't turn into a real write.
var queryParams = []string{"dry_run", "source", "submitted_by"}

// NewHandler returns the ingestion HTTP API, the "manual" input method:
//
//	GET  /healthz           liveness and graph version (no token needed)
//	GET  /v1/locations      location names usable as from / to
//	POST /v1/observations   observations as JSON or CSV; ?dry_run checks and
//	                        resolves them without saving. source and
//	                        submitted_by can also be query parameters.
//
// Every /v1 request needs "Authorization: Bearer <token>".
func NewHandler(p *Pipeline, token string, log *slog.Logger) (http.Handler, error) {
	if token == "" {
		return nil, errors.New("ingest: an API token is required")
	}
	if log == nil {
		log = slog.Default()
	}
	h := &handler{p: p, token: []byte(token), log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.Handle("GET /v1/locations", h.auth(h.locations))
	mux.Handle("POST /v1/observations", h.auth(h.observations))
	return mux, nil
}

type handler struct {
	p     *Pipeline
	token []byte
	log   *slog.Logger
}

type errorBody struct {
	Error string `json:"error"`
}

type problemBody struct {
	Index int    `json:"index"`
	Line  int    `json:"line,omitempty"` // CSV line the input started on
	Error string `json:"error"`
}

type invalidBody struct {
	Error    string        `json:"error"`
	Problems []problemBody `json:"problems"`
}

func (h *handler) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, got, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), h.token) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="edge-weight-ingest"`)
			writeJSON(w, http.StatusUnauthorized, errorBody{"missing or wrong API token"})
			return
		}
		next(w, r)
	})
}

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "graph_version": h.p.norm.GraphVersion()})
}

func (h *handler) locations(w http.ResponseWriter, _ *http.Request) {
	type location struct {
		Name    string `json:"name"`
		Node    int32  `json:"node"`
		Pickup  bool   `json:"pickup"`
		Dropoff bool   `json:"dropoff"`
	}
	var out []location
	for _, l := range h.p.norm.Locations() {
		out = append(out, location{l.Name, l.Node, l.Pickup, l.Dropoff})
	}
	writeJSON(w, http.StatusOK, map[string]any{"graph_version": h.p.norm.GraphVersion(), "locations": out})
}

func (h *handler) observations(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	q := r.URL.Query()
	for k, v := range q {
		switch {
		case !slices.Contains(queryParams, k):
			writeJSON(w, http.StatusBadRequest, errorBody{fmt.Sprintf("unknown query parameter %q; use %s",
				k, strings.Join(queryParams, ", "))})
			return
		case len(v) > 1:
			writeJSON(w, http.StatusBadRequest, errorBody{fmt.Sprintf("query parameter %q is given %d times", k, len(v))})
			return
		}
	}
	dryRun := false
	if v, ok := q["dry_run"]; ok {
		if dryRun, ok = parseBool(v[0]); !ok && v[0] == "" {
			dryRun = true // a bare ?dry_run
		} else if !ok {
			writeJSON(w, http.StatusBadRequest, errorBody{fmt.Sprintf("dry_run %q: use true or false", v[0])})
			return
		}
	}

	var (
		b     Batch
		lines []int // CSV only: the line each input starts on
		err   error
	)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mediaType {
	case "application/json":
		b, err = decodeJSONBatch(r.Body)
	case "text/csv":
		b, lines, err = decodeCSVBatch(r.Body)
	default:
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{"send Content-Type application/json or text/csv"})
		return
	}
	if err != nil {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge,
				errorBody{fmt.Sprintf("body is over %d bytes; send smaller batches", maxBody)})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
		return
	}
	for _, f := range []struct {
		name string
		v    *string
	}{{"source", &b.Source}, {"submitted_by", &b.SubmittedBy}} {
		switch qv := q.Get(f.name); {
		case qv == "":
		case *f.v == "":
			*f.v = qv
		case *f.v != qv:
			writeJSON(w, http.StatusBadRequest, errorBody{fmt.Sprintf("%s is %q in the body but %q in the query", f.name, *f.v, qv)})
			return
		}
	}
	if b.Source == "" {
		b.Source = "manual"
	}

	res, err := h.p.Ingest(r.Context(), b, dryRun)
	var inErr *InputError
	switch {
	case err == nil:
		h.log.Info("observations ingested", "source", b.Source, "submitted_by", b.SubmittedBy,
			"observations", len(res.Observations), "dry_run", dryRun)
		writeJSON(w, http.StatusOK, res)
	case errors.As(err, &inErr):
		body := invalidBody{Error: fmt.Sprintf("%d of %d observations are invalid; nothing was saved",
			len(inErr.Problems), len(b.Inputs))}
		for _, p := range inErr.Problems {
			pb := problemBody{Index: p.Index, Error: p.Error}
			if lines != nil {
				pb.Line = lines[p.Index]
			}
			body.Problems = append(body.Problems, pb)
		}
		writeJSON(w, http.StatusUnprocessableEntity, body)
	case errors.Is(err, ErrInvalidBatch):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	default:
		h.log.Error("saving observations failed", "err", err, "source", b.Source, "observations", len(b.Inputs))
		msg := "the database did not confirm the write; try again"
		if apiErr := (*edgeweights.APIError)(nil); errors.As(err, &apiErr) && apiErr.Status < 500 {
			// Supabase answered and said no: resending the same batch won't help.
			msg = "the database rejected the write, nothing was saved: " + apiErr.Error()
		}
		writeJSON(w, http.StatusBadGateway, errorBody{msg})
	}
}

// decodeJSONBatch reads {"source": ..., "submitted_by": ..., "observations": [...]}.
func decodeJSONBatch(r io.Reader) (Batch, error) {
	var body struct {
		Source       string            `json:"source"`
		SubmittedBy  string            `json:"submitted_by"`
		Observations []json.RawMessage `json:"observations"`
	}
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return Batch{}, fmt.Errorf("invalid JSON body: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Batch{}, errors.New("invalid JSON body: unexpected data after the object")
	}
	b := Batch{Source: body.Source, SubmittedBy: body.SubmittedBy}
	for _, raw := range body.Observations {
		b.Inputs = append(b.Inputs, decodeItem(raw))
	}
	return b, nil
}

// decodeCSVBatch reads a header row of csvColumns (any order, any subset)
// and one observation per row. Blank rows are skipped.
func decodeCSVBatch(r io.Reader) (Batch, []int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err == io.EOF {
		return Batch{}, nil, errors.New("empty CSV: start with a header row")
	}
	if err != nil {
		return Batch{}, nil, fmt.Errorf("invalid CSV: %w", err)
	}
	cols := make([]string, len(header))
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		switch {
		case name == "": // spreadsheets often export trailing empty columns
		case !slices.Contains(csvColumns, name):
			return Batch{}, nil, fmt.Errorf("unknown CSV column %q; columns are %s", h, strings.Join(csvColumns, ", "))
		case slices.Contains(cols[:i], name):
			return Batch{}, nil, fmt.Errorf("CSV column %q appears twice", name)
		}
		cols[i] = name
	}

	var b Batch
	var lines []int
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return b, lines, nil
		}
		if err != nil {
			return Batch{}, nil, fmt.Errorf("invalid CSV: %w", err)
		}
		line, _ := cr.FieldPos(0)
		if in, blank := csvInput(cols, rec); !blank {
			b.Inputs = append(b.Inputs, in)
			lines = append(lines, line)
		}
	}
}

// csvInput converts one CSV row to an Input via the same JSON decoding as the
// JSON API, so both behave the same. It reports whether the row was blank.
func csvInput(cols, rec []string) (Input, bool) {
	obj := map[string]any{}
	var problems []string
	for i, cell := range rec {
		v := strings.TrimSpace(cell)
		if v == "" {
			continue
		}
		if i >= len(cols) || cols[i] == "" {
			problems = append(problems, fmt.Sprintf("cell %d (%q) is under no column name", i+1, v))
			continue
		}
		switch col := cols[i]; col {
		case "edge_id":
			n, err := strconv.Atoi(v)
			if err != nil {
				problems = append(problems, fmt.Sprintf("edge_id %q is not a whole number", v))
				continue
			}
			obj[col] = n
		case "seconds", "minutes", "weight":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				problems = append(problems, fmt.Sprintf("%s %q is not a number", col, v))
				continue
			}
			obj[col] = f
		case "blocked", "clear", "allow_cutoff":
			t, ok := parseBool(v)
			if !ok {
				problems = append(problems, fmt.Sprintf("%s %q: use true or false", col, v))
				continue
			}
			obj[col] = t
		default:
			obj[col] = v
		}
	}
	if len(obj) == 0 && len(problems) == 0 {
		return Input{}, true
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return Input{invalid: err}, false
	}
	if len(problems) > 0 {
		return Input{Raw: raw, invalid: errors.New(strings.Join(problems, "; "))}, false
	}
	return decodeItem(raw), false
}

func parseBool(s string) (value, ok bool) {
	switch strings.ToLower(s) {
	case "true", "yes", "y", "1", "x":
		return true, true
	case "false", "no", "n", "0":
		return false, true
	}
	return false, false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
