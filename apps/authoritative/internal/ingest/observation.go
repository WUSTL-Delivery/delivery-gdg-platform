// Package ingest turns edge weight reports into the normalized rows the
// routing service reads from Supabase. Every input method (the HTTP API for
// manual entry today) decodes its data into Inputs; a Normalizer resolves and
// validates them against the campus graph; a Pipeline writes the result.
package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Input is one report about one edge or a span of edges, as submitted.
//
// Select edges with edge_id, or with from and to (node ids or location
// names). When from and to aren't neighbours the input describes a span: the
// physically shortest path between them, with the time split across its edges
// in proportion to their length.
//
// Give exactly one measure: seconds, minutes, duration ("90s", "1m30s",
// "1:30"), weight (router cost, which is seconds), blocked or clear (remove an
// earlier override). A set or blocked value can expire, via ttl or expires_at.
//
// A block that would leave a named location with no way in or out is refused
// unless allow_cutoff is set.
type Input struct {
	EdgeID *int     `json:"edge_id,omitempty"`
	From   *NodeRef `json:"from,omitempty"`
	To     *NodeRef `json:"to,omitempty"`

	Seconds  *float64 `json:"seconds,omitempty"`
	Minutes  *float64 `json:"minutes,omitempty"`
	Duration string   `json:"duration,omitempty"`
	Weight   *float64 `json:"weight,omitempty"`
	Blocked  bool     `json:"blocked,omitempty"`
	Clear    bool     `json:"clear,omitempty"`

	// AllowCutoff confirms a block that cuts a location off the network.
	AllowCutoff bool `json:"allow_cutoff,omitempty"`

	ObservedAt string `json:"observed_at,omitempty"` // RFC 3339; defaults to now
	ExpiresAt  string `json:"expires_at,omitempty"`  // RFC 3339
	TTL        string `json:"ttl,omitempty"`         // e.g. "2h": expires this long after observed_at
	Note       string `json:"note,omitempty"`

	// Raw is the input as submitted (a CSV row as a JSON object of its
	// non-empty cells), kept for the audit log.
	Raw json.RawMessage `json:"-"`

	// invalid is set by decoders when the input couldn't be decoded, so the
	// problem is reported along with the rest of the batch's.
	invalid error
}

// NodeRef is a graph node given either as its id (a JSON number or a numeric
// string) or as a location name.
type NodeRef string

// UnmarshalJSON accepts a JSON string or number.
func (r *NodeRef) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*r = NodeRef(s)
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(b, &num); err != nil {
		return errors.New("a node is a node id or a location name")
	}
	*r = NodeRef(num)
	return nil
}

// DecodeInput decodes one JSON observation. Unknown fields are errors, so a
// typo such as "secs" is reported instead of silently dropped.
func DecodeInput(raw json.RawMessage) (Input, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in Input
	if err := dec.Decode(&in); err != nil {
		return Input{}, fmt.Errorf("invalid observation: %w", err)
	}
	in.Raw = raw
	return in, nil
}

// decodeItem decodes one observation of a batch. One that can't be decoded is
// kept, marked invalid.
func decodeItem(raw json.RawMessage) Input {
	in, err := DecodeInput(raw)
	if err != nil {
		return Input{Raw: raw, invalid: err}
	}
	return in
}
