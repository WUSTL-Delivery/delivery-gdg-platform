package routing

import (
	"archive/zip"
	"fmt"
	"io"
	"strings"
)

// LoadLocations reads the named pickup and drop-off points stored next to the
// graph in a campus .npz file (location_node, location_flags,
// location_name_offsets, location_name_utf8). Flags: bit 0 = pickup,
// bit 1 = drop-off.
func LoadLocations(path string) ([]Location, error) {
	arrs, err := readNpzArrays(path)
	if err != nil {
		return nil, err
	}
	get := func(k string) (*npyArray, error) {
		if a, ok := arrs[k]; ok {
			return a, nil
		}
		return nil, fmt.Errorf("campusgraph: %s: missing array %q", path, k)
	}
	ints := func(k string) ([]int64, error) {
		a, err := get(k)
		if err != nil {
			return nil, err
		}
		return a.ints()
	}

	nodes, err := ints("location_node")
	if err != nil {
		return nil, err
	}
	flags, err := ints("location_flags")
	if err != nil {
		return nil, err
	}
	offsets, err := ints("location_name_offsets")
	if err != nil {
		return nil, err
	}
	names, err := get("location_name_utf8")
	if err != nil {
		return nil, err
	}
	if names.descr != "|u1" || len(names.data) < names.count() {
		return nil, fmt.Errorf("campusgraph: %s: location_name_utf8 is not a complete uint8 array", path)
	}
	buf := names.data[:names.count()]
	if len(flags) != len(nodes) || len(offsets) != len(nodes)+1 {
		return nil, fmt.Errorf("campusgraph: %s: %d location nodes, %d flags, %d name offsets",
			path, len(nodes), len(flags), len(offsets))
	}

	locs := make([]Location, len(nodes))
	for i := range nodes {
		lo, hi := offsets[i], offsets[i+1]
		if lo < 0 || hi < lo || hi > int64(len(buf)) {
			return nil, fmt.Errorf("campusgraph: %s: location %d has name bytes [%d:%d] outside the %d-byte buffer",
				path, i, lo, hi, len(buf))
		}
		locs[i] = Location{
			Node:    int32(nodes[i]),
			Pickup:  flags[i]&1 != 0,
			Dropoff: flags[i]&2 != 0,
			Name:    string(buf[lo:hi]),
		}
	}
	return locs, nil
}

// readNpzArrays parses every .npy entry in an .npz archive, keyed by name
// without the extension.
func readNpzArrays(path string) (map[string]*npyArray, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	arrs := map[string]*npyArray{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		a, err := parseNpy(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		arrs[strings.TrimSuffix(f.Name, ".npy")] = a
	}
	return arrs, nil
}
