package ingest

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
)

const (
	maxBatch        = 1000 // inputs per batch
	maxSubmitterLen = 200
)

// ErrInvalidBatch is returned, wrapped, when a batch as a whole is unusable
// (no inputs, too many, bad source name).
var ErrInvalidBatch = errors.New("invalid batch")

var sourceName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Store persists normalized observations. *edgeweights.Client is one.
type Store interface {
	Ingest(ctx context.Context, req edgeweights.IngestRequest) (edgeweights.IngestResponse, error)
}

// Batch is a set of inputs from one input method.
type Batch struct {
	// Source names the input method, e.g. "manual": lowercase letters,
	// digits, - and _.
	Source string
	// SubmittedBy says who or what sent the batch (free text, optional).
	SubmittedBy string
	Inputs      []Input
}

// Result describes a processed batch, one entry per input in input order.
type Result struct {
	GraphVersion string              `json:"graph_version"`
	DryRun       bool                `json:"dry_run"`
	Observations []ObservationResult `json:"observations"`
}

// ObservationResult describes one processed input.
type ObservationResult struct {
	Index         int                `json:"index"`
	ObservationID int64              `json:"observation_id,omitempty"` // absent on a dry run
	Status        edgeweights.Status `json:"status"`
	Summary       string             `json:"summary"`
	TotalSeconds  *float64           `json:"total_seconds,omitempty"`
	ObservedAt    time.Time          `json:"observed_at"`
	ExpiresAt     *time.Time         `json:"expires_at,omitempty"`
	EdgesWritten  int                `json:"edges_written"`
	// EdgesStale counts edges left alone because they already hold a value
	// observed later than this input.
	EdgesStale int                     `json:"edges_stale"`
	Edges      []edgeweights.EdgeWrite `json:"edges"`
}

// InputError lists every invalid input in a batch. Nothing is written when a
// batch has any.
type InputError struct {
	Problems []Problem `json:"problems"`
}

// Problem is one invalid input.
type Problem struct {
	Index int    `json:"index"` // position in the batch, from 0
	Error string `json:"error"`
}

func (e *InputError) Error() string {
	msgs := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		msgs[i] = fmt.Sprintf("input %d: %s", p.Index, p.Error)
	}
	return strings.Join(msgs, "; ")
}

// Pipeline validates and normalizes batches and writes them to a Store.
type Pipeline struct {
	norm  *Normalizer
	store Store
}

// NewPipeline returns a pipeline that normalizes with norm and writes to store.
func NewPipeline(norm *Normalizer, store Store) *Pipeline {
	return &Pipeline{norm: norm, store: store}
}

// Ingest normalizes every input and, unless dryRun, writes them all in one
// transaction. Any invalid input fails the whole batch with an *InputError
// listing every problem, so a corrected batch can simply be resent.
func (p *Pipeline) Ingest(ctx context.Context, b Batch, dryRun bool) (Result, error) {
	submitter := strings.TrimSpace(b.SubmittedBy)
	switch {
	case len(b.Inputs) == 0:
		return Result{}, fmt.Errorf("%w: no observations", ErrInvalidBatch)
	case len(b.Inputs) > maxBatch:
		return Result{}, fmt.Errorf("%w: %d observations; send at most %d at a time", ErrInvalidBatch, len(b.Inputs), maxBatch)
	case !sourceName.MatchString(b.Source):
		return Result{}, fmt.Errorf("%w: source %q must be lowercase letters, digits, - or _", ErrInvalidBatch, b.Source)
	case utf8.RuneCountInString(submitter) > maxSubmitterLen:
		return Result{}, fmt.Errorf("%w: submitted_by is longer than %d characters", ErrInvalidBatch, maxSubmitterLen)
	}

	obs := make([]edgeweights.Observation, len(b.Inputs))
	var bad InputError
	for i, in := range b.Inputs {
		o, err := p.norm.Normalize(in)
		if err != nil {
			bad.Problems = append(bad.Problems, Problem{Index: i, Error: err.Error()})
			continue
		}
		obs[i] = o
	}
	if len(bad.Problems) > 0 {
		return Result{}, &bad
	}

	res := Result{GraphVersion: p.norm.GraphVersion(), DryRun: dryRun, Observations: make([]ObservationResult, len(obs))}
	for i, o := range obs {
		res.Observations[i] = ObservationResult{
			Index:        i,
			Status:       o.Status,
			Summary:      o.Summary,
			TotalSeconds: o.TotalSeconds,
			ObservedAt:   o.ObservedAt,
			ExpiresAt:    o.ExpiresAt,
			Edges:        o.Edges,
		}
	}
	if dryRun {
		return res, nil
	}

	resp, err := p.store.Ingest(ctx, edgeweights.IngestRequest{
		GraphVersion: res.GraphVersion,
		Source:       b.Source,
		SubmittedBy:  submitter,
		Observations: obs,
	})
	if err != nil {
		return Result{}, fmt.Errorf("ingest: writing %d observations: %w", len(obs), err)
	}
	if len(resp.Observations) != len(obs) {
		return Result{}, fmt.Errorf("ingest: store answered for %d of %d observations", len(resp.Observations), len(obs))
	}
	for i, r := range resp.Observations {
		res.Observations[i].ObservationID = r.ObservationID
		res.Observations[i].EdgesWritten = r.EdgesWritten
		res.Observations[i].EdgesStale = r.EdgesStale
	}
	return res, nil
}
