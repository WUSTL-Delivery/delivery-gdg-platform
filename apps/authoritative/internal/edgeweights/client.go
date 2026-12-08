package edgeweights

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// changeColumns are the edge_weights columns a Change is decoded from.
const changeColumns = "graph_version,edge_id,node_a,node_b,status,weight_seconds,source," +
	"observed_at,expires_at,updated_at,revision"

// Client reads and writes edge weights through Supabase's REST API (PostgREST).
type Client struct {
	restURL string
	key     string
	hc      *http.Client
}

// SupabaseRESTURL returns the REST API root of a Supabase project URL.
func SupabaseRESTURL(projectURL string) string {
	return strings.TrimRight(projectURL, "/") + "/rest/v1"
}

// NewClient returns a client for the PostgREST API at restURL (see
// SupabaseRESTURL). key must be the project's secret key: the edge weight
// tables are closed to the anon and authenticated roles. A nil hc gets a
// client with a 15 s timeout.
func NewClient(restURL, key string, hc *http.Client) (*Client, error) {
	if restURL == "" || key == "" {
		return nil, errors.New("edgeweights: REST URL and key are required")
	}
	if u, err := url.Parse(restURL); err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("edgeweights: REST URL %q is not an absolute URL", restURL)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{restURL: strings.TrimRight(restURL, "/"), key: key, hc: hc}, nil
}

// Ingest records observations and updates the current edge weights in one
// transaction, via the ingest_edge_weights database function.
func (c *Client) Ingest(ctx context.Context, req IngestRequest) (IngestResponse, error) {
	body, err := json.Marshal(struct {
		Payload IngestRequest `json:"payload"`
	}{req})
	if err != nil {
		return IngestResponse{}, err
	}
	var resp IngestResponse
	err = c.do(ctx, http.MethodPost, "/rpc/ingest_edge_weights", nil, body, &resp)
	return resp, err
}

// Changes returns up to limit edge_weights rows of the given graph version
// whose revision is greater than afterRevision, in revision order.
func (c *Client) Changes(ctx context.Context, graphVersion string, afterRevision int64, limit int) ([]Change, error) {
	q := url.Values{}
	q.Set("select", changeColumns)
	q.Set("graph_version", "eq."+graphVersion)
	q.Set("revision", "gt."+strconv.FormatInt(afterRevision, 10))
	q.Set("order", "revision.asc")
	q.Set("limit", strconv.Itoa(limit))
	var rows []Change
	err := c.do(ctx, http.MethodGet, "/edge_weights", q, nil, &rows)
	return rows, err
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body []byte, out any) error {
	u := c.restURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader = http.NoBody
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	// The same headers supabase-go sends: the gateway reads apikey, PostgREST
	// the bearer token.
	req.Header.Set("apikey", c.key)
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("edgeweights: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("edgeweights: %s %s: reading response: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return newAPIError(resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("edgeweights: %s %s: decoding response: %w", method, path, err)
	}
	return nil
}

// APIError is an error response from Supabase. Code, Details and Hint are
// PostgREST's fields; Code is usually a Postgres SQLSTATE such as 23514.
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details"`
	Hint    string `json:"hint"`
}

func newAPIError(status int, body []byte) *APIError {
	e := &APIError{Status: status}
	if json.Unmarshal(body, e) != nil || e.Message == "" {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		e.Message = msg
	}
	return e
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("supabase: HTTP %d", e.Status)
	if e.Code != "" {
		s += " (" + e.Code + ")"
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Details != "" {
		s += " — " + e.Details
	}
	return s
}
