package routing

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
)

// RegisterHTTP adds the read-only routing API to mux:
//
//	GET /routing/weights[?at=T]             weights routes use now, or a preview of the slot containing T
//	GET /routing/route?from=N&to=M[&at=T]   cheapest path now, or under the weights for T
//
// T is "HH:MM" (today, campus time) or RFC 3339. Responses allow any origin so the graph
// editor can call the API from a local file; nothing here changes server state.
func RegisterHTTP(mux *http.ServeMux, r *Router, u *Updater) {
	h := &httpAPI{r: r, u: u}
	mux.HandleFunc("GET /routing/weights", h.weights)
	mux.HandleFunc("GET /routing/route", h.route)
	mux.HandleFunc("OPTIONS /routing/", preflight)
}

// preflight answers CORS preflight requests. Chrome sends one before a page that isn't
// itself on localhost (such as the editor opened as a local file) may call a server on
// localhost, and blocks the call unless the server allows private network access.
func preflight(w http.ResponseWriter, _ *http.Request) {
	allowCORS(w)
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

func allowCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

type httpAPI struct {
	r *Router
	u *Updater
}

type weightsResponse struct {
	Slot    string        `json:"slot"`    // RFC 3339 start of the slot; "" if the weights aren't from the schedule
	Clock   string        `json:"clock"`   // slot start as HH:MM campus time
	Live    bool          `json:"live"`    // true: the weights routes use now; false: a preview
	Version uint64        `json:"version"` // snapshot version; 0 for a preview
	Nodes   int           `json:"nodes"`
	Edges   int           `json:"edges"`
	Weights jsonWeights   `json:"weights"` // one per edge; null marks a blocked (+Inf) edge
	Changed []int32       `json:"changed"` // edges whose weight differs from the graph file's
	Traffic []EdgeTraffic `json:"traffic"` // pedestrians on each edge this minute, including uncrowded ones
}

type routeResponse struct {
	Path     []int32 `json:"path"`
	Cost     float64 `json:"cost"`
	Expanded int     `json:"expanded"`
	Slot     string  `json:"slot"`
	Clock    string  `json:"clock"`
	Live     bool    `json:"live"`
	Version  uint64  `json:"version"`
}

func (h *httpAPI) weights(w http.ResponseWriter, req *http.Request) {
	s, live, err := h.snapshotFor(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	g := h.r.Graph()
	slot, clock := slotStrings(s.Slot)
	traffic := []EdgeTraffic{}
	if ts, ok := h.u.source.(interface{ TrafficAt(time.Time) []EdgeTraffic }); ok && !s.Slot.IsZero() {
		traffic = ts.TrafficAt(s.Slot)
	}
	writeJSON(w, http.StatusOK, weightsResponse{
		Slot: slot, Clock: clock, Live: live, Version: s.Version,
		Nodes: g.NumNodes(), Edges: len(g.Edges),
		Weights: s.Weights, Changed: nonNil(ChangedEdges(g.FileWeights, s.Weights)),
		Traffic: traffic,
	})
}

func (h *httpAPI) route(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	from, err1 := strconv.ParseInt(q.Get("from"), 10, 32)
	to, err2 := strconv.ParseInt(q.Get("to"), 10, 32)
	if err1 != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, errors.New("from and to must be node numbers"))
		return
	}
	s, live, err := h.snapshotFor(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.AStar(int32(from), int32(to))
	switch {
	case errors.Is(err, ErrUnreachable):
		writeError(w, http.StatusNotFound, err)
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
		return
	}
	slot, clock := slotStrings(s.Slot)
	writeJSON(w, http.StatusOK, routeResponse{
		Path: res.Path, Cost: res.Cost, Expanded: res.Expanded,
		Slot: slot, Clock: clock, Live: live, Version: s.Version,
	})
}

// snapshotFor returns the live snapshot, or, when the request has ?at=, an unpublished
// snapshot of the weights for that time.
func (h *httpAPI) snapshotFor(req *http.Request) (*Snapshot, bool, error) {
	at := req.URL.Query().Get("at")
	if at == "" {
		return h.r.Snapshot(), true, nil
	}
	t, err := parseAt(at, h.u.Location())
	if err != nil {
		return nil, false, err
	}
	slot, weights, err := h.u.Preview(t)
	if err != nil {
		return nil, false, err
	}
	s, err := NewSnapshot(h.r.Graph(), weights)
	if err != nil {
		return nil, false, err
	}
	s.Slot = slot
	return s, false, nil
}

// parseAt reads "HH:MM" as today on loc's clock, or a full RFC 3339 time.
func parseAt(s string, loc *time.Location) (time.Time, error) {
	if c, err := time.ParseInLocation("15:04", s, loc); err == nil {
		now := time.Now().In(loc)
		return time.Date(now.Year(), now.Month(), now.Day(), c.Hour(), c.Minute(), 0, 0, loc), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("at=%q: use HH:MM or an RFC 3339 time", s)
}

func slotStrings(slot time.Time) (string, string) {
	if slot.IsZero() {
		return "", ""
	}
	return slot.Format(time.RFC3339), slot.Format("15:04")
}

// jsonWeights encodes +Inf (a blocked edge) as null, which JSON numbers can't express.
type jsonWeights []float64

func (ws jsonWeights) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, 4*len(ws)+2)
	b = append(b, '[')
	for i, v := range ws {
		if i > 0 {
			b = append(b, ',')
		}
		if math.IsInf(v, 0) || math.IsNaN(v) {
			b = append(b, "null"...)
		} else {
			b = strconv.AppendFloat(b, v, 'g', -1, 64)
		}
	}
	return append(b, ']'), nil
}

func nonNil(e []int32) []int32 {
	if e == nil {
		return []int32{}
	}
	return e
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	allowCORS(w)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
