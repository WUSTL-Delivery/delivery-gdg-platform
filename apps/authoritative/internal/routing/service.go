package routing

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"time"
)

// The campus graph is built into the binary, so deployments don't need the data file.
//
//go:embed data/campus_graph.npz
var embeddedGraph []byte

// ServiceConfig configures StartService.
type ServiceConfig struct {
	GraphPath string        // .npz to load; "" uses the graph built into the binary
	Traffic   TrafficConfig // foot traffic applied on top of the file's weights
}

// StartService loads the graph, publishes the current minute's weights, keeps them
// updated every minute until ctx ends, and registers the routing HTTP API on mux.
func StartService(ctx context.Context, mux *http.ServeMux, cfg ServiceConfig) (*Router, error) {
	var (
		g   *Graph
		err error
	)
	source := "built-in graph"
	if cfg.GraphPath != "" {
		g, err = Load(cfg.GraphPath)
		source = cfg.GraphPath
	} else {
		g, err = LoadBytes(embeddedGraph)
	}
	if err != nil {
		return nil, fmt.Errorf("routing: loading %s: %w", source, err)
	}
	loc, err := time.LoadLocation(CampusTimeZone)
	if err != nil {
		return nil, fmt.Errorf("routing: %w", err)
	}
	r, err := NewRouter(g)
	if err != nil {
		return nil, fmt.Errorf("routing: %w", err)
	}
	traffic, warnings, err := NewTrafficSource(g, g.FileWeights, cfg.Traffic)
	if err != nil {
		return nil, fmt.Errorf("routing: %w", err)
	}
	for _, w := range warnings {
		log.Printf("routing: warning: %s", w)
	}
	u := NewUpdater(r, traffic, loc)
	now := time.Now()
	if err := u.Apply(now); err != nil {
		return nil, fmt.Errorf("routing: %w", err)
	}
	u.last = SlotStart(now, loc)
	go u.Run(ctx)
	RegisterHTTP(mux, r, u)
	log.Printf("routing: loaded %s (%d nodes, %d edges, %d buildings)", source, g.NumNodes(), len(g.Edges), len(g.Buildings))
	return r, nil
}
