package main

// Runs only the routing service and its HTTP API, for trying weight schedules with the
// graph editor without Supabase or the robot manager.
//
// Usage (from apps/authoritative):
//
//	go run ./cmd/routingdev
//	go run ./cmd/routingdev -graph ~/npz-editor/campus_graph.npz -addr localhost:8765
import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
)

func main() {
	graphPath := flag.String("graph", "", "campus graph .npz; empty uses the graph built into the binary")
	// Not 8080: the authoritative server uses that, and so do many other local tools.
	addr := flag.String("addr", "localhost:8765", "address to serve the routing API on")
	flag.Parse()

	// Claim the port first, so a clash is reported before anything else starts.
	lis, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("can't listen on %s: %v\nAnother program is probably using that port. Pick a free one with -addr localhost:PORT and use the same address in the editor.", *addr, err)
	}
	mux := http.NewServeMux()
	if _, err := routing.StartService(context.Background(), mux, routing.ServiceConfig{
		GraphPath: *graphPath,
		Traffic:   routing.TestTraffic,
	}); err != nil {
		log.Fatal(err)
	}
	log.Printf("routing API ready: in the graph editor, use http://%s under Server weights", *addr)
	log.Fatal(http.Serve(lis, mux))
}
