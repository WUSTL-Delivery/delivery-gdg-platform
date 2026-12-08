package routing

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"
	_ "time/tzdata" // the runtime image has no zoneinfo, so embed it for America/Chicago
)

// SlotLength is how often edge weights change: every minute on the clock, so routes
// follow foot traffic as it spreads.
const SlotLength = time.Minute

// CampusTimeZone is the clock the schedule follows; class times are local.
const CampusTimeZone = "America/Chicago"

// SlotStart returns the start of the minute containing t, on loc's wall clock
// (12:47:31 → 12:47:00).
func SlotStart(t time.Time, loc *time.Location) time.Time {
	lt := t.In(loc)
	return lt.Add(-time.Duration(lt.Second())*time.Second - time.Duration(lt.Nanosecond()))
}

// ClockTime is a local time of day, in minutes after midnight.
type ClockTime int

func Clock(hour, minute int) ClockTime { return ClockTime(hour*60 + minute) }

func clockOf(t time.Time) ClockTime { return Clock(t.Hour(), t.Minute()) }

func (c ClockTime) String() string { return fmt.Sprintf("%02d:%02d", int(c)/60, int(c)%60) }

// WeightSource produces the edge weights for one slot. TrafficSource is the one in use.
type WeightSource interface {
	// WeightsAt returns the weights for the slot starting at slot (as returned by SlotStart).
	WeightsAt(slot time.Time) ([]float64, error)
}

// Updater publishes the weights for each slot to a Router, on the clock.
type Updater struct {
	router *Router
	source WeightSource
	loc    *time.Location
	logf   func(format string, args ...any)
	last   time.Time // slot most recently applied by Run
}

func NewUpdater(r *Router, src WeightSource, loc *time.Location) *Updater {
	return &Updater{router: r, source: src, loc: loc, logf: log.Printf}
}

func (u *Updater) Location() *time.Location { return u.loc }

// Preview returns the slot containing t and its weights, without publishing them.
func (u *Updater) Preview(t time.Time) (time.Time, []float64, error) {
	slot := SlotStart(t, u.loc)
	w, err := u.source.WeightsAt(slot)
	return slot, w, err
}

// Apply publishes the weights for the slot containing t. On error the current weights
// stay in place. It logs only when the weights change, not every minute.
func (u *Updater) Apply(t time.Time) error {
	slot, w, err := u.Preview(t)
	if err != nil {
		return fmt.Errorf("weights for %s: %w", slot.Format("15:04"), err)
	}
	prev := u.router.Snapshot()
	if err := u.router.SetWeights(w, slot); err != nil {
		return fmt.Errorf("weights for %s: %w", slot.Format("15:04"), err)
	}
	if prev == nil || !slices.Equal(prev.Weights, w) {
		s := u.router.Snapshot()
		u.logf("routing: weights changed at %s (version %d, %d edges slowed)",
			slot.Format("Mon 15:04 MST"), s.Version, len(ChangedEdges(u.router.Graph().FileWeights, s.Weights)))
	}
	return nil
}

// Run applies the current slot now, then again at every minute mark until ctx ends.
// The slot is always worked out from the wall clock, so a late or early wakeup, a
// suspended machine or a daylight saving change can't leave the weights out of step.
func (u *Updater) Run(ctx context.Context) {
	for {
		now := time.Now()
		if slot := SlotStart(now, u.loc); !slot.Equal(u.last) {
			if err := u.Apply(now); err != nil {
				u.logf("routing: %v; keeping the previous weights", err)
			}
			u.last = slot
		}
		next := SlotStart(now, u.loc).Add(SlotLength)
		t := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// ChangedEdges lists the edges whose weight in w differs from base.
func ChangedEdges(base, w []float64) []int32 {
	var out []int32
	for e := range w {
		if w[e] != base[e] {
			out = append(out, int32(e))
		}
	}
	return out
}
