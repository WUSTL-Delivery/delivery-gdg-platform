// Package edgeweights is the contract between the edge weight ingestion
// service and the routing service: the rows they share in Supabase, a client
// for reading and writing them, and a LiveGraph plus Syncer that keep a
// routing graph up to date with them.
//
// Weights are travel times in seconds. Each row is keyed by graph version and
// edge ID, the index of the edge in routing.Graph.Edges.
package edgeweights

import (
	"encoding/json"
	"time"
)

// Status says what an edge weight row means for routing.
type Status string

const (
	// StatusSet means the edge takes WeightSeconds to traverse.
	StatusSet Status = "set"
	// StatusBlocked means the edge can't be used (closed path, construction).
	StatusBlocked Status = "blocked"
	// StatusCleared means there is no override: the router uses the weight
	// from the graph file.
	StatusCleared Status = "cleared"
)

// EdgeWrite is the normalized value for one edge.
type EdgeWrite struct {
	EdgeID int   `json:"edge_id"`
	NodeA  int32 `json:"node_a"` // lower node id of the edge
	NodeB  int32 `json:"node_b"` // higher node id of the edge
	// WeightSeconds is set when the status is StatusSet and nil otherwise.
	WeightSeconds *float64 `json:"weight_seconds"`
}

// Observation is one normalized input: what was reported, about which edges.
// A span observation (from one node to another, many edges apart) carries
// one EdgeWrite per edge on the span, its time split by edge length.
type Observation struct {
	Status     Status     `json:"status"`
	ObservedAt time.Time  `json:"observed_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	// TotalSeconds is the reported time for the whole observation (StatusSet only).
	TotalSeconds *float64        `json:"total_seconds,omitempty"`
	FromNode     int32           `json:"from_node"`
	ToNode       int32           `json:"to_node"`
	Summary      string          `json:"summary"` // one readable line, e.g. "DUC Dining (node 90) → Tisch Park (node 10): 240s over 95 edges"
	Note         string          `json:"note,omitempty"`
	Raw          json.RawMessage `json:"raw"` // the input as submitted (a CSV row as a JSON object of its cells)
	Edges        []EdgeWrite     `json:"edges"`
}

// IngestRequest is the argument to the ingest_edge_weights database function.
type IngestRequest struct {
	GraphVersion string        `json:"graph_version"`
	Source       string        `json:"source"` // input method, e.g. "manual"
	SubmittedBy  string        `json:"submitted_by,omitempty"`
	Observations []Observation `json:"observations"`
}

// IngestResult reports what happened to one observation.
type IngestResult struct {
	ObservationID int64 `json:"observation_id"`
	EdgesWritten  int   `json:"edges_written"`
	// EdgesStale counts edges left alone because they already hold a value
	// observed later than this one.
	EdgesStale int `json:"edges_stale"`
}

// IngestResponse is the result of ingest_edge_weights, in request order.
type IngestResponse struct {
	Observations []IngestResult `json:"observations"`
}

// Change is a row of the edge_weights table: the current value of one edge.
type Change struct {
	GraphVersion  string     `json:"graph_version"`
	EdgeID        int        `json:"edge_id"`
	NodeA         int32      `json:"node_a"`
	NodeB         int32      `json:"node_b"`
	Status        Status     `json:"status"`
	WeightSeconds *float64   `json:"weight_seconds"`
	Source        string     `json:"source"`
	ObservedAt    time.Time  `json:"observed_at"`
	ExpiresAt     *time.Time `json:"expires_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// Revision increases with every write to edge_weights, in commit order.
	Revision int64 `json:"revision"`
}
