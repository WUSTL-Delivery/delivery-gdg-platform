package routing

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLocationsReadsNamedPointsFromCampusGraph(t *testing.T) {
	locs, err := LoadLocations("data/campus_graph.npz")
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 54 {
		t.Fatalf("got %d locations, want 54", len(locs))
	}
	// Hand-checked against location_node / location_flags / location_name_* with numpy.
	// Flags: bit 0 = pickup, bit 1 = drop-off.
	checks := map[int]Location{
		0:  {Node: 205, Pickup: false, Dropoff: true, Name: "Sumers Recreation Center"},
		14: {Node: 90, Pickup: true, Dropoff: true, Name: "DUC Dining"},
		50: {Node: 820, Pickup: true, Dropoff: true, Name: "McKelvey Hall/Fattened Caf"},
		53: {Node: 1320, Pickup: false, Dropoff: true, Name: "Kemper Art Museum"},
	}
	for i, want := range checks {
		if locs[i] != want {
			t.Errorf("locs[%d] = %+v, want %+v", i, locs[i], want)
		}
	}
}

func TestLoadLocationsFailsWhenArraysAreMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.npz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := zip.NewWriter(f).Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	_, err = LoadLocations(path)
	if err == nil || !strings.Contains(err.Error(), "location_node") {
		t.Fatalf("err = %v, want one naming the missing location_node array", err)
	}
}
