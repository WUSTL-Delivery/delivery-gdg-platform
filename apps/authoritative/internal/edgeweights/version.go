package edgeweights

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/routing"
)

// GraphVersion identifies a campus graph's topology. Edge IDs are indexes into
// routing.Graph.Edges, so "edge 77" only means the same edge to two processes
// whose graphs have the same version. Node coordinates and weights don't change
// it; adding, removing or reordering nodes or edges does.
//
// Layout hashed (SHA-256, little-endian): "campus-graph-topology/v1\n",
// uint32 node count, uint32 edge count, then each edge as two uint32 node ids.
// The version is the first 16 hex characters.
func GraphVersion(g *routing.Graph) string {
	h := sha256.New()
	h.Write([]byte("campus-graph-topology/v1\n"))
	var b [8]byte
	binary.LittleEndian.PutUint32(b[:4], uint32(g.NumNodes()))
	binary.LittleEndian.PutUint32(b[4:], uint32(len(g.Edges)))
	h.Write(b[:])
	for _, e := range g.Edges {
		binary.LittleEndian.PutUint32(b[:4], uint32(e[0]))
		binary.LittleEndian.PutUint32(b[4:], uint32(e[1]))
		h.Write(b[:])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
