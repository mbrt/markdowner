package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"github.com/mbrt/markdowner/internal/kindle"
	"github.com/mbrt/markdowner/internal/output"
)

var kindleCmd = &cobra.Command{
	Use:   "kindle [file]",
	Short: "Convert Kindle clippings to Markdown",
	Long: `Convert a Kindle "My Clippings.txt" file to one Markdown document per book.
With no file argument, reads the clippings from stdin.

Existing files are skipped by default. Use --overwrite=md to update books that
have new clippings.`,
	Args: cobra.MaximumNArgs(1),
	Run:  runKindle,
}

var (
	kindleSource string
	kindleTags   []string
)

func init() {
	rootCmd.AddCommand(kindleCmd)
	kindleCmd.Flags().StringVar(&kindleSource, "source", "kindle", "set the source field in the output frontmatter")
	kindleCmd.Flags().StringArrayVar(&kindleTags, "tags", nil, "set tags on the output (repeatable)")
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
	results := make(chan output.Result, len(converted))
	for _, r := range converted {
		results <- r
	}
	close(results)

	written, failed := writer.WriteDocs(results)
	slog.Info("done", "written", written)
	if failed > 0 {
		fatal(fmt.Errorf("%d clipping(s) or book(s) failed to convert or write", failed))
	}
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
