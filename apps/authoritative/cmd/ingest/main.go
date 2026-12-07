// Command ingest is the edge weight ingestion service. It accepts reports of
// how long campus path edges take to traverse (or that they're blocked),
// normalizes them against the campus graph, and writes them to Supabase,
// where the routing service picks them up. See docs/EDGE_WEIGHTS.md.
//
// Environment:
//
//	SUPABASE_URL          project URL (or SUPABASE_REST_URL: a PostgREST root, for local testing)
//	SUPABASE_SECRET_KEY   secret key; the edge weight tables are closed to other roles
//	INGEST_API_TOKEN      bearer token callers must send (at least 16 characters)
//	INGEST_ADDR           listen address, default :8095
//	CAMPUS_GRAPH_PATH     campus graph .npz, default internal/routing/data/campus_graph.npz
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/ingest"
	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
	"github.com/joho/godotenv"
)

const minTokenLen = 16

type config struct {
	Addr        string
	GraphPath   string
	RESTURL     string
	SupabaseKey string
	Token       string
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		Addr:        getenv("INGEST_ADDR"),
		GraphPath:   getenv("CAMPUS_GRAPH_PATH"),
		RESTURL:     getenv("SUPABASE_REST_URL"),
		SupabaseKey: getenv("SUPABASE_SECRET_KEY"),
		Token:       getenv("INGEST_API_TOKEN"),
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8095"
	}
	if cfg.GraphPath == "" {
		cfg.GraphPath = "internal/routing/data/campus_graph.npz"
	}
	if cfg.RESTURL == "" {
		u := getenv("SUPABASE_URL")
		if u == "" {
			return config{}, errors.New("set SUPABASE_URL")
		}
		cfg.RESTURL = edgeweights.SupabaseRESTURL(u)
	}
	switch {
	case cfg.SupabaseKey == "":
		return config{}, errors.New("set SUPABASE_SECRET_KEY")
	case cfg.Token == "":
		return config{}, errors.New("set INGEST_API_TOKEN (for example: openssl rand -hex 24)")
	case len(cfg.Token) < minTokenLen:
		return config{}, fmt.Errorf("INGEST_API_TOKEN must be at least %d characters", minTokenLen)
	}
	return cfg, nil
}

func main() {
	_ = godotenv.Load(".env")
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		log.Error("bad configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg, log); err != nil {
		log.Error("ingest stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config, log *slog.Logger) error {
	g, err := routing.Load(cfg.GraphPath)
	if err != nil {
		return fmt.Errorf("loading campus graph %s: %w", cfg.GraphPath, err)
	}
	locs, err := routing.LoadLocations(cfg.GraphPath)
	if err != nil {
		return fmt.Errorf("loading locations from %s: %w", cfg.GraphPath, err)
	}
	norm, err := ingest.NewNormalizer(g, locs)
	if err != nil {
		return err
	}
	client, err := edgeweights.NewClient(cfg.RESTURL, cfg.SupabaseKey, nil)
	if err != nil {
		return err
	}
	handler, err := ingest.NewHandler(ingest.NewPipeline(norm, client), cfg.Token, log)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("edge weight ingest listening", "addr", cfg.Addr, "graph_version", norm.GraphVersion(),
		"nodes", g.NumNodes(), "edges", len(g.Edges), "locations", len(locs))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
