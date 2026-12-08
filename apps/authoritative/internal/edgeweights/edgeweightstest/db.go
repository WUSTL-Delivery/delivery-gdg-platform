// Package edgeweightstest connects integration tests to the throwaway
// Postgres + PostgREST started by scripts/test-edge-weights.sh.
package edgeweightstest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/WUSTL-Delivery/delivery-gdg-platform/main/apps/authoritative/internal/edgeweights"
)

// DB is the integration database's REST API.
type DB struct {
	URL    string
	secret string
}

// Open returns the integration database, or skips the test when
// scripts/test-edge-weights.sh didn't set it up.
func Open(t testing.TB) DB {
	t.Helper()
	url, secret := os.Getenv("EDGEWEIGHTS_TEST_REST_URL"), os.Getenv("EDGEWEIGHTS_TEST_JWT_SECRET")
	if url == "" || secret == "" {
		t.Skip("integration database not configured; run scripts/test-edge-weights.sh")
	}
	return DB{URL: url, secret: secret}
}

// Token returns a JWT for a database role: service_role, anon or authenticated.
func (db DB) Token(role string) string {
	enc := base64.RawURLEncoding.EncodeToString
	head := enc([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body := enc([]byte(fmt.Sprintf(`{"role":%q,"exp":%d}`, role, time.Now().Add(time.Hour).Unix())))
	mac := hmac.New(sha256.New, []byte(db.secret))
	mac.Write([]byte(head + "." + body))
	return head + "." + body + "." + enc(mac.Sum(nil))
}

// Client returns an edgeweights client that acts as service_role.
func (db DB) Client(t testing.TB) *edgeweights.Client {
	t.Helper()
	c, err := edgeweights.NewClient(db.URL, db.Token("service_role"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Do sends a request to path (e.g. "/edge_weights?edge_id=eq.3") as role.
func (db DB) Do(t testing.TB, role, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, db.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+db.Token(role))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// NewVersion returns a graph version no other test uses, so tests don't
// share rows.
func NewVersion(t testing.TB) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}
