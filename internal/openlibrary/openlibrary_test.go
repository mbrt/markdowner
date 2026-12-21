package openlibrary

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestClient returns a client for a server that replies with the response
// whose key is the search query, and with no results to other queries.
func newTestClient(t *testing.T, responses map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		docs := responses[r.URL.Query().Get("q")]
		_, _ = w.Write([]byte(`{"docs":[` + docs + `]}`))
	}))
	t.Cleanup(srv.Close)
	return &Client{baseURL: srv.URL, http: srv.Client()}
}

func TestFindWork(t *testing.T) {
	tests := []struct {
		name, title, author string
		query, docs         string
		want                string
	}{
		{
			name:  "duplicate works",
			title: "Neuromancer (Sprawl Trilogy) (Book 1)", author: "William Gibson",
			query: "neuromancer william gibson",
			docs: `{"key":"/works/OL1W","title":"Neuromancer","author_name":["William Gibson"],"edition_count":1},
				{"key":"/works/OL2W","title":"Neuromancer","author_name":["William Gibson"],"edition_count":65}`,
			want: "https://openlibrary.org/works/OL2W",
		},
		{
			name:  "translated title",
			title: "Der Name der Rose", author: "Umberto Eco",
			query: "der name der rose umberto eco",
			docs: `{"key":"/works/OL1W","title":"Il nome della rosa","author_name":["Umberto Eco"],
				"editions":{"docs":[{"title":"Der Name der Rose"}]}}`,
			want: "https://openlibrary.org/works/OL1W",
		},
		{
			name:  "falls back to the title without subtitle",
			title: "Neuromancer: A Novel", author: "William Gibson",
			query: "neuromancer william gibson",
			docs:  `{"key":"/works/OL1W","title":"Neuromancer","author_name":["William Gibson"]}`,
			want:  "https://openlibrary.org/works/OL1W",
		},
		{
			name:  "never drops the volume",
			title: "Saga: Volume 2", author: "Jane Doe",
			query: "saga jane doe",
			docs:  `{"key":"/works/OL1W","title":"Saga","author_name":["Jane Doe"]}`,
		},
		{
			name:  "initials, diacritics and name order",
			title: "Café", author: "Jane M. Doe",
			query: "cafe jane m doe",
			docs:  `{"key":"/works/OL1W","title":"Cafe","author_name":["Dōe Jane"]}`,
			want:  "https://openlibrary.org/works/OL1W",
		},
		{
			name:  "different author",
			title: "Dune", author: "Jane Doe",
			query: "dune jane doe",
			docs:  `{"key":"/works/OL1W","title":"Dune","author_name":["John Doe"]}`,
		},
		{
			name:  "different title",
			title: "Dune", author: "Jane Doe",
			query: "dune jane doe",
			docs:  `{"key":"/works/OL1W","title":"Study Guide: Dune","author_name":["Jane Doe"]}`,
		},
		{
			name:  "no author",
			title: "Dune",
			query: "dune",
			docs:  `{"key":"/works/OL1W","title":"Dune","author_name":["Jane Doe"]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, map[string]string{tt.query: tt.docs})
			got, err := c.FindWork(t.Context(), tt.title, tt.author)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFindWork_ConcurrentRateLimit(t *testing.T) {
	const (
		n        = 4
		interval = 50 * time.Millisecond
	)
	var (
		mu     sync.Mutex
		starts []time.Time
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		_, _ = w.Write([]byte(`{"docs":[]}`))
	}))
	defer srv.Close()

	// The last request waits longer than the timeout, which must not matter.
	c := &Client{baseURL: srv.URL, interval: interval, http: &http.Client{Timeout: 2 * interval}}
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			_, err := c.FindWork(t.Context(), "Dune", "Frank Herbert")
			assert.NoError(t, err)
		})
	}
	wg.Wait()

	require.Len(t, starts, n)
	total := slices.MaxFunc(starts, time.Time.Compare).Sub(slices.MinFunc(starts, time.Time.Compare))
	// Leave some room for the latency of the first request.
	assert.Greater(t, total, (n-2)*interval)
}

func TestFindWork_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := &Client{baseURL: srv.URL, http: srv.Client()}
	_, err := c.FindWork(t.Context(), "Dune", "Frank Herbert")
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "429"), err)
}
