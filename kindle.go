package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/mbrt/markdowner/internal/kindle"
	"github.com/mbrt/markdowner/internal/openlibrary"
	"github.com/mbrt/markdowner/internal/output"
)

var kindleCmd = &cobra.Command{
	Use:   "kindle [file]",
	Short: "Convert Kindle clippings to Markdown",
	Long: `Convert a Kindle "My Clippings.txt" file to one Markdown document per book.
With no file argument, reads the clippings from stdin.

Existing files are skipped by default. Use --overwrite=md to update books that
have new clippings.

With --lookup, the url field links to the book on Open Library. This sends the
title and author of each book without a URL in its existing file to
openlibrary.org.`,
	Args: cobra.MaximumNArgs(1),
	Run:  runKindle,
}

var (
	kindleSource string
	kindleTags   []string
	kindleLookup bool
)

func init() {
	rootCmd.AddCommand(kindleCmd)
	kindleCmd.Flags().StringVar(&kindleSource, "source", "kindle", "set the source field in the output frontmatter")
	kindleCmd.Flags().StringArrayVar(&kindleTags, "tags", nil, "set tags on the output (repeatable)")
	kindleCmd.Flags().BoolVar(&kindleLookup, "lookup", false, "link each book to its Open Library page (sends titles and authors to openlibrary.org)")
}

func runKindle(cmd *cobra.Command, args []string) {
	data, err := readClippings(cmd.InOrStdin(), args)
	if err != nil {
		fatal(err)
	}

	converted := kindle.Convert(string(data), kindle.Options{
		Source: kindleSource,
		Tags:   kindleTags,
	})
	var find findBookFunc
	if kindleLookup {
		find = openlibrary.NewClient(timeout).FindWork
	}
	written, failed := writer.WriteDocs(addBookURLs(cmd.Context(), writer, converted, find, parallel))
	slog.Info("done", "written", written)
	if failed > 0 {
		fatal(fmt.Errorf("%d clipping(s) or book(s) failed to convert or write", failed))
	}
}

// findBookFunc returns the URL of a book, or an empty string if not found.
type findBookFunc func(ctx context.Context, title, author string) (string, error)

// addBookURLs sets the URL of each book, looking up to parallel books at the
// same time. The channel is closed when all books have been processed. Books
// keep their order if find is nil.
func addBookURLs(ctx context.Context, w output.Writer, books []output.Result, find findBookFunc, parallel int) <-chan output.Result {
	if find == nil || parallel <= 0 {
		parallel = 1
	}
	ch := make(chan output.Result)
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)

	go func() {
		defer close(ch)
		for _, r := range books {
			g.Go(func() error {
				if r.Err == nil {
					r.Doc.Frontmatter.URL = bookURL(ctx, w, r.Doc, find)
				}
				ch <- r
				return nil
			})
		}
		_ = g.Wait()
	}()
	return ch
}

// bookURL returns the URL in the existing file of the book, if any. Otherwise
// it looks up the book with find, unless find is nil or the writer would skip
// the book anyway. Failures are logged, because the URL is optional.
func bookURL(ctx context.Context, w output.Writer, doc output.Doc, find findBookFunc) string {
	title := doc.Frontmatter.Title
	existing, skip, err := w.Existing(doc)
	if err != nil {
		slog.Warn("reading existing book", "title", title, "err", err)
	}
	if existing != nil && existing.URL != "" {
		return existing.URL
	}
	if skip || find == nil {
		return ""
	}

	u, err := find(ctx, title, doc.Frontmatter.Author)
	if err != nil {
		slog.Warn("looking up book", "title", title, "err", err)
		return ""
	}
	if u == "" {
		slog.Info("book not found on Open Library", "title", title)
	}
	return u
}

func readClippings(stdin io.Reader, args []string) ([]byte, error) {
	if len(args) == 0 {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading stdin: %w", err)
		}
		return b, nil
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return nil, fmt.Errorf("reading clippings: %w", err)
	}
	return b, nil
}
