package imdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/netclient"
)

// newTestRating builds a Rating whose ratings endpoint points at the given
// test server, with rate limiting disabled so tests stay fast.
func newTestRating(t *testing.T, serverURL string) *Rating {
	t.Helper()
	log, err := logging.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	log.SetLevel(logging.LevelError)

	net := netclient.New(log)
	net.SetRateLimit(false)
	return &Rating{net: net, log: log, ratingsURL: serverURL}
}

func TestFetchRating(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"imdbId":"tt0111161","rating":9.3,"votes":3273350}]`))
	}))
	defer server.Close()

	r := newTestRating(t, server.URL)
	got, err := r.Fetch(context.Background(), "tt0111161")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != 9.3 {
		t.Fatalf("rating = %v, want 9.3", got)
	}
	if gotQuery != "id=tt0111161" {
		t.Errorf("query = %q, want id=tt0111161", gotQuery)
	}
}

func TestFetchNullRating(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"imdbId":"tt9999999","rating":null,"votes":null}]`))
	}))
	defer server.Close()

	r := newTestRating(t, server.URL)
	got, err := r.Fetch(context.Background(), "tt9999999")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("expected nil rating for null, got %v", *got)
	}
}

func TestFetchEmptyArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	r := newTestRating(t, server.URL)
	got, err := r.Fetch(context.Background(), "tt0111161")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("expected nil rating for empty array, got %v", *got)
	}
}

func TestFetchHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	r := newTestRating(t, server.URL)
	if _, err := r.Fetch(context.Background(), "tt0111161"); err == nil ||
		!strings.Contains(err.Error(), "500") {
		t.Fatalf("expected HTTP 500 to surface as error, got %v", err)
	}
}

func TestFetchInvalidBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`<html>not json</html>`))
	}))
	defer server.Close()

	r := newTestRating(t, server.URL)
	if _, err := r.Fetch(context.Background(), "tt0111161"); err == nil {
		t.Fatal("expected invalid JSON body to be reported")
	}
}

func TestFetchInvalidID(t *testing.T) {
	r := newTestRating(t, "http://127.0.0.1:1")
	if _, err := r.Fetch(context.Background(), "not-a-tt-id"); err == nil {
		t.Fatal("expected invalid IMDb ID to be rejected")
	}
}
