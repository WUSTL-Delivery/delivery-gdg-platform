package ingest

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
)

const (
	// maxSeconds is the longest time one observation may report. Anything
	// longer is almost certainly a unit mistake; block the edge instead.
	maxSeconds = 24 * 60 * 60
	// futureSkew is how far ahead of this server's clock observed_at may be.
	futureSkew = 5 * time.Minute
	maxNoteLen = 1000
	// zeroLengthEdgeSeconds is what a zero-length edge inside a span gets: its
	// share by length would be 0, and the database requires a positive weight.
	zeroLengthEdgeSeconds = 1e-6
)

// Normalizer validates Inputs against one campus graph and turns them into
// edgeweights.Observations: it resolves edges and location names, converts
// every measure to seconds, splits a span's time across its edges, and checks
// times. It is safe for concurrent use.
type Normalizer struct {
	g       *routing.Graph
	byLen   routing.Graph // g weighted by edge length, for finding spans
	version string
	pairs   map[[2]int32]int // (lower node, higher node) → edge id
	locs    []routing.Location
	names   map[int32]string // node → location name(s)
	// linked are the locations connected to each other in the unmodified
	// graph: a block must not separate any of them from the rest.
	linked []routing.Location
	// isolates[e] is true when edge e alone is the only way to reach some
	// location, like the path to a building's door.
	isolates []bool
	now      func() time.Time
}

// NewNormalizer returns a Normalizer for g, whose named locations are locs.
func NewNormalizer(g *routing.Graph, locs []routing.Location) (*Normalizer, error) {
	n := &Normalizer{
		g:       g,
		version: edgeweights.GraphVersion(g),
		pairs:   make(map[[2]int32]int, len(g.Edges)),
		locs:    slices.Clone(locs),
		names:   map[int32]string{},
		now:     time.Now,
	}
	for e, uv := range g.Edges {
		// With parallel edges keep the shorter one, the one a span would take.
		k := ordered(uv[0], uv[1])
		if old, ok := n.pairs[k]; !ok || g.EdgeLengthPx[e] < g.EdgeLengthPx[old] {
			n.pairs[k] = e
		}
	}
	for _, l := range locs {
		if l.Node < 0 || int(l.Node) >= g.NumNodes() {
			return nil, fmt.Errorf("ingest: location %q is node %d, but the graph has %d nodes", l.Name, l.Node, g.NumNodes())
		}
		if old, ok := n.names[l.Node]; ok {
			n.names[l.Node] = old + " / " + l.Name
		} else {
			n.names[l.Node] = l.Name
		}
	}
	n.byLen = *g
	n.byLen.Weights = slices.Clone(g.EdgeLengthPx)
	if err := n.byLen.RecomputeScale(); err != nil {
		return nil, err
	}
	n.linked = slices.DeleteFunc(slices.Clone(n.locs), func(l routing.Location) bool {
		return slices.Contains(n.cutOff(nil), l)
	})
	n.isolates = make([]bool, len(g.Edges))
	for e := range g.Edges {
		n.isolates[e] = len(n.cutOff([]int{e})) > 0
	}
	return n, nil
}

// GraphVersion is the version of the graph inputs are resolved against.
func (n *Normalizer) GraphVersion() string { return n.version }

// Locations lists the location names inputs can use.
func (n *Normalizer) Locations() []routing.Location { return slices.Clone(n.locs) }

// Normalize validates one input and resolves it to per-edge values.
func (n *Normalizer) Normalize(in Input) (edgeweights.Observation, error) {
	if in.invalid != nil {
		return edgeweights.Observation{}, in.invalid
	}
	from, to, path, err := n.resolveEdges(in)
	if err != nil {
		return edgeweights.Observation{}, err
	}
	status, measured, total, err := measure(in)
	if err != nil {
		return edgeweights.Observation{}, err
	}
	observed, expires, err := n.times(in, status)
	if err != nil {
		return edgeweights.Observation{}, err
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		return edgeweights.Observation{}, fmt.Errorf("note is longer than %d characters", maxNoteLen)
	}
	// A blocked span means the stretch between its ends is closed, not the
	// buildings at its ends: edges that are a location's only way in stay open.
	// A block that would still leave a location unreachable is refused unless
	// allow_cutoff confirms it, and then blocks exactly the edges asked for.
	var cut []routing.Location
	kept := 0
	switch {
	case in.AllowCutoff && status != edgeweights.StatusBlocked:
		return edgeweights.Observation{}, errors.New("allow_cutoff only applies to blocked")
	case status == edgeweights.StatusBlocked && in.AllowCutoff:
		cut = n.cutOff(path)
	case status == edgeweights.StatusBlocked:
		inner := n.trimAccess(path)
		if len(inner) == 0 || len(n.cutOff(inner)) > 0 {
			blocked := inner
			if len(blocked) == 0 {
				blocked = path
			}
			return edgeweights.Observation{}, fmt.Errorf(
				"blocking %s would cut off %s from the other locations; block a different stretch, "+
					`or add "allow_cutoff": true if that's intended`, edgeCount(path), n.labels(n.cutOff(blocked)))
		}
		kept, path = len(path)-len(inner), inner
	}

	obs := edgeweights.Observation{
		Status:     status,
		ObservedAt: observed,
		ExpiresAt:  expires,
		FromNode:   from,
		ToNode:     to,
		Note:       note,
		Raw:        in.Raw,
		Edges:      n.split(path, status, total),
	}
	if status == edgeweights.StatusSet {
		obs.TotalSeconds = &total
	}
	obs.Summary = n.summary(in, from, to, path, status, measured, total)
	switch {
	case len(cut) > 0:
		obs.Summary += " (cuts off " + n.labels(cut) + ")"
	case kept == 1:
		obs.Summary += " (kept 1 access edge at its ends open)"
	case kept > 1:
		obs.Summary += fmt.Sprintf(" (kept %d access edges at its ends open)", kept)
	}
	return obs, nil
}

// trimAccess drops the edges at either end of path that are some location's
// only way in, keeping the stretch between them.
func (n *Normalizer) trimAccess(path []int) []int {
	lo, hi := 0, len(path)
	for lo < hi && n.isolates[path[lo]] {
		lo++
	}
	for hi > lo && n.isolates[path[hi-1]] {
		hi--
	}
	return path[lo:hi]
}

// cutOff returns the linked locations that removing the given edges would
// separate from the rest: the connected piece of the network holding the most
// locations (on a tie, the most nodes).
func (n *Normalizer) cutOff(removed []int) []routing.Location {
	gone := make([]bool, len(n.g.Edges))
	for _, e := range removed {
		gone[e] = true
	}
	comp := make([]int32, n.g.NumNodes())
	for i := range comp {
		comp[i] = -1
	}
	size := map[int32]int{}
	var queue []int32
	for start := range comp {
		if comp[start] >= 0 {
			continue
		}
		label := int32(start)
		comp[start] = label
		queue = append(queue[:0], int32(start))
		for len(queue) > 0 {
			u := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			size[label]++
			for k := n.g.Indptr[u]; k < n.g.Indptr[u+1]; k++ {
				if v := n.g.Indices[k]; !gone[n.g.EdgeID[k]] && comp[v] < 0 {
					comp[v] = label
					queue = append(queue, v)
				}
			}
		}
	}

	candidates := n.linked
	if removed == nil {
		candidates = n.locs
	}
	count := map[int32]int{}
	for _, l := range candidates {
		count[comp[l.Node]]++
	}
	best := int32(-1)
	for c := range count {
		if best < 0 || count[c] > count[best] || (count[c] == count[best] && size[c] > size[best]) {
			best = c
		}
	}
	var cut []routing.Location
	for _, l := range candidates {
		if comp[l.Node] != best {
			cut = append(cut, l)
		}
	}
	return cut
}

// labels lists locations for a message, naming at most five.
func (n *Normalizer) labels(locs []routing.Location) string {
	var parts []string
	for i, l := range locs {
		if i == 5 {
			parts = append(parts, fmt.Sprintf("and %d more", len(locs)-5))
			break
		}
		parts = append(parts, fmt.Sprintf("%s (node %d)", l.Name, l.Node))
	}
	return strings.Join(parts, ", ")
}

func edgeCount(path []int) string {
	if len(path) == 1 {
		return fmt.Sprintf("edge %d", path[0])
	}
	return fmt.Sprintf("these %d edges", len(path))
}

// resolveEdges returns the input's endpoints and its edges in travel order.
func (n *Normalizer) resolveEdges(in Input) (from, to int32, path []int, err error) {
	switch {
	case in.EdgeID != nil && (in.From != nil || in.To != nil):
		return 0, 0, nil, errors.New("give edge_id or from/to, not both")
	case in.EdgeID != nil:
		e := *in.EdgeID
		if e < 0 || e >= len(n.g.Edges) {
			return 0, 0, nil, fmt.Errorf("edge_id %d is not an edge (the graph has %d, numbered from 0)", e, len(n.g.Edges))
		}
		return n.g.Edges[e][0], n.g.Edges[e][1], []int{e}, nil
	case in.From == nil && in.To == nil:
		return 0, 0, nil, errors.New("give edge_id, or from and to")
	case in.From == nil:
		return 0, 0, nil, errors.New("to needs a from")
	case in.To == nil:
		return 0, 0, nil, errors.New("from needs a to")
	}

	if from, err = n.node(*in.From); err != nil {
		return 0, 0, nil, fmt.Errorf("from: %w", err)
	}
	if to, err = n.node(*in.To); err != nil {
		return 0, 0, nil, fmt.Errorf("to: %w", err)
	}
	if from == to {
		return 0, 0, nil, fmt.Errorf("from and to are the same node (%d)", from)
	}
	if e, ok := n.pairs[ordered(from, to)]; ok {
		return from, to, []int{e}, nil
	}
	res, err := n.byLen.AStar(from, to)
	if errors.Is(err, routing.ErrUnreachable) {
		return 0, 0, nil, fmt.Errorf("no path from node %d to node %d", from, to)
	}
	if err != nil {
		return 0, 0, nil, err
	}
	for i := 1; i < len(res.Path); i++ {
		path = append(path, n.pairs[ordered(res.Path[i-1], res.Path[i])])
	}
	return from, to, path, nil
}

// node resolves a node id or location name.
func (n *Normalizer) node(ref NodeRef) (int32, error) {
	s := strings.TrimSpace(string(ref))
	if s == "" {
		return 0, errors.New("empty node")
	}
	if id, err := strconv.ParseInt(s, 10, 64); err == nil {
		if id < 0 || id >= int64(n.g.NumNodes()) {
			return 0, fmt.Errorf("node %d is not in the graph (it has %d nodes, numbered from 0)", id, n.g.NumNodes())
		}
		return int32(id), nil
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return 0, fmt.Errorf("node %s: node ids are whole numbers", s)
	}
	return n.location(s)
}

// location finds the node of a location by its name, ignoring case and extra
// spaces. A unique part of a name ("Kaldi", "corner 17") also works.
func (n *Normalizer) location(name string) (int32, error) {
	q := fold(name)
	var exact, partial []routing.Location
	for _, l := range n.locs {
		switch ln := fold(l.Name); {
		case ln == q:
			exact = append(exact, l)
		case strings.Contains(ln, q):
			partial = append(partial, l)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	nodes := map[int32]bool{}
	var names []string
	for _, l := range matches {
		nodes[l.Node] = true
		names = append(names, strconv.Quote(l.Name))
	}
	switch len(nodes) {
	case 0:
		return 0, fmt.Errorf("unknown location %q (GET /v1/locations lists them)", name)
	case 1:
		return matches[0].Node, nil
	default:
		slices.Sort(names)
		return 0, fmt.Errorf("location %q matches %s; be more specific", name, strings.Join(names, ", "))
	}
}

// measure returns the input's status, the name of the field it came from and,
// for a set value, its time in seconds.
func measure(in Input) (edgeweights.Status, string, float64, error) {
	var given []string
	status, seconds := edgeweights.StatusSet, 0.0
	var parseErr error
	if in.Seconds != nil {
		given, seconds = append(given, "seconds"), *in.Seconds
	}
	if in.Minutes != nil {
		given, seconds = append(given, "minutes"), *in.Minutes*60
	}
	if in.Duration != "" {
		given = append(given, "duration")
		seconds, parseErr = parseDuration(in.Duration)
	}
	if in.Weight != nil {
		given, seconds = append(given, "weight"), *in.Weight
	}
	if in.Blocked {
		given, status = append(given, "blocked"), edgeweights.StatusBlocked
	}
	if in.Clear {
		given, status = append(given, "clear"), edgeweights.StatusCleared
	}
	switch {
	case len(given) == 0:
		return "", "", 0, errors.New("give one of seconds, minutes, duration, weight, blocked or clear")
	case len(given) > 1:
		return "", "", 0, fmt.Errorf("give only one of seconds, minutes, duration, weight, blocked or clear (got %s)",
			strings.Join(given, ", "))
	case parseErr != nil:
		return "", "", 0, parseErr
	}
	if status == edgeweights.StatusSet {
		if !(seconds > 0) || math.IsInf(seconds, 0) {
			return "", "", 0, fmt.Errorf("%s must be greater than 0 (use clear to remove an override)", given[0])
		}
		if seconds > maxSeconds {
			return "", "", 0, fmt.Errorf("%s must be at most 24h (%d s); block the edge instead", given[0], maxSeconds)
		}
	}
	return status, given[0], seconds, nil
}

// parseDuration reads a Go duration ("90s", "1m30s", "1.5h") or a clock time
// ("m:ss", "h:mm:ss") as seconds.
func parseDuration(s string) (float64, error) {
	bad := fmt.Errorf("duration %q: use a form like 90s, 1m30s or 1:30", s)
	s = strings.TrimSpace(s)
	if !strings.Contains(s, ":") {
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0, bad
		}
		return d.Seconds(), nil
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, bad
	}
	total := 0.0
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 10, 32)
		if err != nil || (i > 0 && v >= 60) {
			return 0, bad
		}
		total = total*60 + float64(v)
	}
	return total, nil
}

// times returns when the input was observed and when it expires, in UTC.
func (n *Normalizer) times(in Input, status edgeweights.Status) (time.Time, *time.Time, error) {
	// Postgres keeps microseconds; compare what will actually be stored.
	now := n.now()
	observed := now.UTC().Truncate(time.Microsecond)
	if in.ObservedAt != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(in.ObservedAt))
		if err != nil {
			return time.Time{}, nil, fmt.Errorf("observed_at %q: use RFC 3339, like 2026-11-06T14:30:00-06:00", in.ObservedAt)
		}
		if t.After(now.Add(futureSkew)) {
			return time.Time{}, nil, fmt.Errorf("observed_at %s is in the future", in.ObservedAt)
		}
		observed = t.UTC().Truncate(time.Microsecond)
	}

	var expires *time.Time
	switch {
	case in.TTL != "" && in.ExpiresAt != "":
		return time.Time{}, nil, errors.New("give ttl or expires_at, not both")
	case in.TTL != "":
		d, err := time.ParseDuration(strings.TrimSpace(in.TTL))
		if err != nil || d < time.Second {
			return time.Time{}, nil, fmt.Errorf("ttl %q: use a duration of at least 1s, such as 30m or 2h", in.TTL)
		}
		t := observed.Add(d).Truncate(time.Microsecond)
		expires = &t
	case in.ExpiresAt != "":
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(in.ExpiresAt))
		if err != nil {
			return time.Time{}, nil, fmt.Errorf("expires_at %q: use RFC 3339, like 2026-11-06T18:00:00-06:00", in.ExpiresAt)
		}
		t = t.UTC().Truncate(time.Microsecond)
		expires = &t
	}
	if expires != nil {
		switch {
		case status == edgeweights.StatusCleared:
			return time.Time{}, nil, errors.New("clear can't expire; drop ttl and expires_at")
		case !expires.After(now):
			return time.Time{}, nil, fmt.Errorf("expires_at %s has already passed", expires.Format(time.RFC3339))
		case !expires.After(observed):
			return time.Time{}, nil, errors.New("expires_at must be after observed_at")
		}
	}
	return observed, expires, nil
}

// split gives each edge of path its share of total, in proportion to length.
func (n *Normalizer) split(path []int, status edgeweights.Status, total float64) []edgeweights.EdgeWrite {
	sum := 0.0
	for _, e := range path {
		sum += n.g.EdgeLengthPx[e]
	}
	out := make([]edgeweights.EdgeWrite, len(path))
	for i, e := range path {
		k := ordered(n.g.Edges[e][0], n.g.Edges[e][1])
		out[i] = edgeweights.EdgeWrite{EdgeID: e, NodeA: k[0], NodeB: k[1]}
		if status == edgeweights.StatusSet {
			w := total / float64(len(path))
			if sum > 0 {
				w = total * n.g.EdgeLengthPx[e] / sum
			}
			if !(w > 0) {
				w = zeroLengthEdgeSeconds
			}
			out[i].WeightSeconds = &w
		}
	}
	return out
}

// summary is one readable line describing a normalized input.
func (n *Normalizer) summary(in Input, from, to int32, path []int, status edgeweights.Status, measured string, total float64) string {
	var what string
	switch status {
	case edgeweights.StatusSet:
		what = strconv.FormatFloat(total, 'f', -1, 64) + "s"
		if measured == "weight" {
			what = "weight " + strconv.FormatFloat(total, 'f', -1, 64)
		}
	default:
		what = string(status)
	}
	if in.EdgeID != nil {
		return fmt.Sprintf("edge %d (nodes %d–%d): %s", *in.EdgeID, from, to, what)
	}
	edges := "1 edge"
	if len(path) != 1 {
		edges = fmt.Sprintf("%d edges", len(path))
	}
	return fmt.Sprintf("%s → %s: %s over %s", n.label(from), n.label(to), what, edges)
}

func (n *Normalizer) label(node int32) string {
	if name, ok := n.names[node]; ok {
		return fmt.Sprintf("%s (node %d)", name, node)
	}
	return fmt.Sprintf("node %d", node)
}

func ordered(a, b int32) [2]int32 {
	if a > b {
		a, b = b, a
	}
	return [2]int32{a, b}
}

// fold lowercases s and collapses runs of spaces, for name matching.
func fold(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
