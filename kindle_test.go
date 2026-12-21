package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mbrt/markdowner/internal/output"
)

func TestBookURL(t *testing.T) {
	const found = "https://openlibrary.org/works/OL1W"
	const kept = "https://example.com/mine"

	tests := []struct {
		name      string
		existing  *output.Frontmatter
		overwrite output.OverwriteMode
		noLookup  bool
		findErr   error
		want      string
		wantCalls int
	}{
		{name: "new book", overwrite: output.OverwriteNone, want: found, wantCalls: 1},
		{name: "new book without lookup", overwrite: output.OverwriteNone, noLookup: true},
		{name: "failed lookup", overwrite: output.OverwriteNone, findErr: errors.New("down"), wantCalls: 1},
		{
			name:      "keeps the existing URL",
			existing:  &output.Frontmatter{Title: "Dune", Author: "Frank Herbert", URL: kept},
			overwrite: output.OverwriteMD,
			want:      kept,
		},
		{
			name:      "keeps the existing URL without lookup",
			existing:  &output.Frontmatter{Title: "Dune", Author: "Frank Herbert", URL: kept},
			overwrite: output.OverwriteMD,
			noLookup:  true,
			want:      kept,
		},
		{
			name:      "existing file without URL",
			existing:  &output.Frontmatter{Title: "Dune", Author: "Frank Herbert"},
			overwrite: output.OverwriteMD,
			want:      found,
			wantCalls: 1,
		},
		{
			name:      "skipped file without URL",
			existing:  &output.Frontmatter{Title: "Dune", Author: "Frank Herbert"},
			overwrite: output.OverwriteNone,
		},
		{
			name:      "existing file of another book",
			existing:  &output.Frontmatter{Title: "Dune", Author: "Someone Else", URL: kept},
			overwrite: output.OverwriteMD,
			want:      found,
			wantCalls: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saved := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			w := output.NewWithDir(t.TempDir(), output.ModeFlat, "")
			if tt.existing != nil {
				tt.existing.Saved = saved
				_, err := w.WriteDoc(output.Doc{Frontmatter: *tt.existing, Markdown: "Text.\n"})
				require.NoError(t, err)
			}
			w.Overwrite = tt.overwrite

			calls := 0
			find := func(context.Context, string, string) (string, error) {
				calls++
				return found, tt.findErr
			}
			if tt.noLookup {
				find = nil
			}
			doc := output.Doc{Frontmatter: output.Frontmatter{Title: "Dune", Author: "Frank Herbert", Saved: saved}}
			assert.Equal(t, tt.want, bookURL(t.Context(), w, doc, find))
			assert.Equal(t, tt.wantCalls, calls)
		})
	}
}

func TestAddBookURLs(t *testing.T) {
	const n = 3
	var books []output.Result
	for i := range n {
		books = append(books, output.Result{Doc: output.Doc{Frontmatter: output.Frontmatter{Title: strconv.Itoa(i)}}})
	}
	failed := output.Result{Err: errors.New("malformed")}
	w := output.NewWithDir(t.TempDir(), output.ModeFlat, "")

	t.Run("looks up in parallel", func(t *testing.T) {
		// Each lookup blocks until all of them have started.
		var started sync.WaitGroup
		started.Add(n)
		find := func(_ context.Context, title, _ string) (string, error) {
			started.Done()
			started.Wait()
			return "https://example.com/" + title, nil
		}
		var urls []string
		for r := range addBookURLs(t.Context(), w, books, find, n) {
			urls = append(urls, r.Doc.Frontmatter.URL)
		}
		assert.ElementsMatch(t, []string{"https://example.com/0", "https://example.com/1", "https://example.com/2"}, urls)
	})

	t.Run("keeps the order without lookup", func(t *testing.T) {
		in := append([]output.Result{failed}, books...)
		var got []output.Result
		for r := range addBookURLs(t.Context(), w, in, nil, n) {
			got = append(got, r)
		}
		assert.Equal(t, in, got)
	})
}

func TestReadClippings_File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clippings.txt")
	require.NoError(t, os.WriteFile(path, []byte("data"), 0o644))
	got, err := readClippings(nil, []string{path})
	require.NoError(t, err)
	assert.Equal(t, "data", string(got))
}
