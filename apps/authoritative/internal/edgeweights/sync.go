package edgeweights

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// ChangeSource is where a Syncer reads edge_weights rows from. *Client is one.
type ChangeSource interface {
	// Changes returns up to limit rows of graphVersion with a revision
	// greater than afterRevision, in ascending revision order.
	Changes(ctx context.Context, graphVersion string, afterRevision int64, limit int) ([]Change, error)
}

// SyncOptions configures a Syncer. Zero values get the defaults.
type SyncOptions struct {
	Interval time.Duration // time between polls; default 15 s
	PageSize int           // rows per request; default 500
	Logger   *slog.Logger  // default slog.Default()
}

// Syncer keeps a LiveGraph in step with the edge_weights table. Each poll asks
// for rows with a revision above the last one applied, so a poll after a quiet
// period costs one small request. Revisions are assigned in commit order (see
// the migration), so no row is ever skipped.
type Syncer struct {
	src   ChangeSource
	graph *LiveGraph
	opts  SyncOptions
	log   *slog.Logger
	now   func() time.Time

	mu     sync.Mutex   // one SyncOnce at a time
	cursor atomic.Int64 // highest revision applied; readable during a sync
}

// NewSyncer returns a Syncer that applies rows from src to g. Call SyncOnce
// before serving routes to start from the current weights, then Run.
func NewSyncer(src ChangeSource, g *LiveGraph, opts SyncOptions) *Syncer {
	if opts.Interval <= 0 {
		opts.Interval = 15 * time.Second
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 500
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Syncer{src: src, graph: g, opts: opts, log: log, now: time.Now}
}

// SyncOnce applies every row newer than the last one applied and then returns
// expired overrides to their base weight; expiry happens even when the read
// fails. It reads pages until one comes back empty, so a server-side row cap
// (PostgREST's max-rows) can't end it early. It returns how many rows it
// applied. After an error the next call resumes from the last page applied.
func (s *Syncer) SyncOnce(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		if n := s.graph.ExpireDue(s.now()); n > 0 {
			s.log.Info("edge weight overrides expired", "edges", n)
		}
	}()

	total := 0
	for {
		cursor := s.cursor.Load()
		rows, err := s.src.Changes(ctx, s.graph.Version(), cursor, s.opts.PageSize)
		if err != nil {
			return total, fmt.Errorf("edgeweights: reading changes after revision %d: %w", cursor, err)
		}
		if len(rows) == 0 {
			return total, nil
		}
		top := cursor
		for _, r := range rows {
			top = max(top, r.Revision)
		}
		if top == cursor {
			return total, fmt.Errorf("edgeweights: source returned %d rows at or below revision %d", len(rows), cursor)
		}

		applied, skipped := s.graph.Apply(rows, s.now())
		for _, err := range skipped {
			s.log.Warn("edge weight row skipped", "err", err)
		}
		total += applied
		s.cursor.Store(top)
	}
}

// Run calls SyncOnce now and then every Interval until ctx is done. A failed
// poll is logged and retried on the next tick; routes keep using the weights
// already applied.
func (s *Syncer) Run(ctx context.Context) {
	t := time.NewTicker(s.opts.Interval)
	defer t.Stop()
	for {
		n, err := s.SyncOnce(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			s.log.Warn("edge weight sync failed; retrying next tick", "err", err, "interval", s.opts.Interval)
		case n > 0:
			s.log.Info("edge weights updated", "rows", n, "revision", s.Cursor())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Cursor is the highest revision applied so far.
func (s *Syncer) Cursor() int64 { return s.cursor.Load() }
