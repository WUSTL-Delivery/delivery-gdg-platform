package edgeweights

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"
)

// fakeSource serves rows the way the edge_weights query does: revision
// greater than after, ascending, at most limit.
type fakeSource struct {
	mu      sync.Mutex
	rows    []Change
	calls   []call
	failOn  map[int]error // call index → error to return
	maxRows int           // like PostgREST's max-rows: caps every page when set
}

type call struct {
	version string
	after   int64
	limit   int
}

func (f *fakeSource) Changes(_ context.Context, version string, after int64, limit int) ([]Change, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := len(f.calls)
	f.calls = append(f.calls, call{version, after, limit})
	if err := f.failOn[i]; err != nil {
		return nil, err
	}
	if f.maxRows > 0 {
		limit = min(limit, f.maxRows)
	}
	var out []Change
	for _, r := range f.rows {
		if r.Revision > after && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeSource) afters() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var a []int64
	for _, c := range f.calls {
		a = append(a, c.after)
	}
	return a
}

func rev(c Change, r int64) Change {
	c.Revision = r
	return c
}

func newSyncer(src ChangeSource, l *LiveGraph, pageSize int, clock *time.Time) *Syncer {
	s := NewSyncer(src, l, SyncOptions{
		Interval: 10 * time.Millisecond,
		PageSize: pageSize,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	s.now = func() time.Time { return *clock }
	return s
}

func TestSyncOnceAppliesNewRowsAndRemembersWhereItStopped(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{rows: []Change{rev(set(l, 1, 1, 2, 2), 3), rev(set(l, 0, 0, 1, 1), 7)}}
	s := newSyncer(src, l, 100, &clock)

	n, err := s.SyncOnce(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("SyncOnce = %d, %v; want 2, nil", n, err)
	}
	wantRoute(t, l, 0, 2, 3, 0, 1, 2) // 1 + 2

	src.rows = append(src.rows, rev(set(l, 1, 1, 2, 4), 8))
	if n, err := s.SyncOnce(context.Background()); err != nil || n != 1 {
		t.Fatalf("second SyncOnce = %d, %v; want 1, nil", n, err)
	}
	wantRoute(t, l, 0, 2, 5, 0, 1, 2) // 1 + 4

	// Each sync reads until a page comes back empty.
	if got, want := src.afters(), []int64{0, 7, 7, 8}; !reflect.DeepEqual(got, want) {
		t.Fatalf("requested revisions after %v, want %v", got, want)
	}
	for _, c := range src.calls {
		if c.version != l.Version() || c.limit != 100 {
			t.Fatalf("call %+v, want version %s and limit 100", c, l.Version())
		}
	}
}

func TestSyncOncePagesThroughABacklog(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{}
	for i := range 5 {
		src.rows = append(src.rows, rev(set(l, 1, 1, 2, float64(i+1)), int64(10+i)))
	}
	s := newSyncer(src, l, 2, &clock)

	n, err := s.SyncOnce(context.Background())
	if err != nil || n != 5 {
		t.Fatalf("SyncOnce = %d, %v; want 5, nil", n, err)
	}
	if got, want := src.afters(), []int64{0, 11, 13, 14}; !reflect.DeepEqual(got, want) {
		t.Fatalf("requested revisions after %v, want %v", got, want)
	}
	wantRoute(t, l, 0, 2, 10, 0, 1, 2) // e1 ends at 5 s, the last row's value
}

func TestSyncOnceResumesAfterTheLastAppliedPageWhenAReadFails(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{failOn: map[int]error{1: errors.New("supabase down")}}
	for i := range 3 {
		src.rows = append(src.rows, rev(set(l, 1, 1, 2, float64(i+1)), int64(i+1)))
	}
	s := newSyncer(src, l, 2, &clock)

	n, err := s.SyncOnce(context.Background())
	if err == nil || n != 2 {
		t.Fatalf("SyncOnce = %d, %v; want 2 and an error", n, err)
	}
	if n, err := s.SyncOnce(context.Background()); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want 1, nil", n, err)
	}
	if got, want := src.afters(), []int64{0, 2, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("requested revisions after %v, want %v", got, want)
	}
}

func TestSyncOnceExpiresOverridesWhileTheSourceIsDown(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{
		rows:   []Change{rev(expiring(set(l, 1, 1, 2, 2), t0.Add(time.Hour)), 1)},
		failOn: map[int]error{2: errors.New("supabase down")}, // calls 0–1 are the first sync
	}
	s := newSyncer(src, l, 100, &clock)
	if _, err := s.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantRoute(t, l, 0, 2, 7, 0, 1, 2)

	clock = t0.Add(time.Hour)
	if _, err := s.SyncOnce(context.Background()); err == nil {
		t.Fatal("SyncOnce succeeded, want the source's error")
	}
	wantRoute(t, l, 0, 2, 10, 0, 1, 2)
}

func TestSyncOnceStopsWhenTheSourceDoesNotMovePastTheCursor(t *testing.T) {
	l := newLive(t)
	clock := t0
	stuck := stuckSource{row: rev(set(l, 1, 1, 2, 2), 5)}
	s := newSyncer(&stuck, l, 1, &clock)
	s.cursor.Store(5)
	if _, err := s.SyncOnce(context.Background()); err == nil {
		t.Fatal("SyncOnce succeeded, want an error about rows at or below the cursor")
	}
}

// stuckSource ignores the cursor and always returns the same row.
type stuckSource struct{ row Change }

func (s *stuckSource) Changes(context.Context, string, int64, int) ([]Change, error) {
	return []Change{s.row}, nil
}

func TestRunPollsUntilTheContextIsCancelled(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{}
	s := newSyncer(src, l, 100, &clock)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for len(src.afters()) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("Run polled %d times in 5 s, want at least 3", len(src.afters()))
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestSyncOnceReadsEverythingWhenTheServerCapsThePageSize(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &fakeSource{maxRows: 2}
	for i := range 5 {
		src.rows = append(src.rows, rev(set(l, 1, 1, 2, float64(i+1)), int64(i+1)))
	}
	n, err := newSyncer(src, l, 100, &clock).SyncOnce(context.Background())
	if err != nil || n != 5 {
		t.Fatalf("SyncOnce = %d, %v; want all 5 rows although pages hold 2", n, err)
	}
}

// blockingSource holds every read until released.
type blockingSource struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingSource) Changes(context.Context, string, int64, int) ([]Change, error) {
	b.entered <- struct{}{}
	<-b.release
	return nil, nil
}

func TestCursorDoesNotWaitForARunningSync(t *testing.T) {
	l := newLive(t)
	clock := t0
	src := &blockingSource{entered: make(chan struct{}), release: make(chan struct{})}
	s := newSyncer(src, l, 100, &clock)
	go s.SyncOnce(context.Background())
	<-src.entered
	defer close(src.release)

	got := make(chan int64)
	go func() { got <- s.Cursor() }()
	select {
	case c := <-got:
		if c != 0 {
			t.Fatalf("Cursor = %d, want 0", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Cursor blocked behind a running sync")
	}
}
