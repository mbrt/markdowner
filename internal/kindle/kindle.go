package kindle

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mbrt/markdowner/internal/output"
)

// Options customizes the frontmatter of the converted books.
type Options struct {
	Source string
	Tags   []string
}

// Convert parses the contents of a Kindle "My Clippings.txt" file and returns
// one result per book with highlights or notes, in order of first appearance.
// Each malformed entry produces an additional result with an error.
func Convert(data string, opts Options) []output.Result {
	clippings, errs := parse(data)

	var results []output.Result
	for _, err := range errs {
		results = append(results, output.Result{Err: err})
	}

	var books []string
	byBook := map[string][]clipping{}
	for _, c := range clippings {
		if c.kind == kindBookmark || c.text == "" {
			continue
		}
		if _, ok := byBook[c.book]; !ok {
			books = append(books, c.book)
		}
		byBook[c.book] = append(byBook[c.book], c)
	}
	for _, b := range books {
		results = append(results, output.Result{Doc: newDoc(b, byBook[b], opts)})
	}
	return results
}

func newDoc(book string, clippings []clipping, opts Options) output.Doc {
	var (
		highlights, notes []clipping
		saved             time.Time
	)
	for _, c := range clippings {
		if c.added.After(saved) {
			saved = c.added
		}
		if c.kind == kindNote {
			notes = append(notes, c)
		} else {
			highlights = append(highlights, c)
		}
	}

	title, author := parseBook(book)
	return output.Doc{
		Frontmatter: output.Frontmatter{
			Title:  title,
			Author: author,
			Source: opts.Source,
			Saved:  saved,
			Tags:   opts.Tags,
		},
		Markdown: render(dedupe(highlights), dedupe(notes)),
	}
}

// dedupe drops clippings whose text is contained in an overlapping one. Kindle
// never updates entries: adjusting a highlight appends a new one instead.
func dedupe(clippings []clipping) []clipping {
	// Visit the longest first, so that only the most complete ones are kept.
	byLength := slices.Clone(clippings)
	slices.SortStableFunc(byLength, func(a, b clipping) int {
		return cmp.Compare(len(b.text), len(a.text))
	})
	var kept []clipping
	for _, c := range byLength {
		if !slices.ContainsFunc(kept, func(k clipping) bool {
			return k.span.overlaps(c.span) && strings.Contains(k.text, c.text)
		}) {
			kept = append(kept, c)
		}
	}
	return kept
}

// section is a highlight with its notes, or notes without a highlight.
type section struct {
	clipping
	notes []clipping
}

func render(highlights, notes []clipping) string {
	sortByPosition(highlights)
	sortByPosition(notes)

	var sections []section
	for _, h := range highlights {
		sections = append(sections, section{clipping: h})
	}
	for _, n := range notes {
		if i := findHighlight(highlights, n); i >= 0 {
			sections[i].notes = append(sections[i].notes, n)
		} else {
			sections = append(sections, section{clipping: n})
		}
	}
	slices.SortStableFunc(sections, func(a, b section) int {
		return comparePosition(a.clipping, b.clipping)
	})

	var blocks []string
	for _, s := range sections {
		text := escape(s.text)
		if s.kind == kindNote {
			text = "**Note:** " + text
		} else {
			text = quote(text)
		}
		blocks = append(blocks, text)
		for _, n := range s.notes {
			blocks = append(blocks, "**Note:** "+escape(n.text))
		}
		blocks = append(blocks, "— "+strings.ToUpper(s.position[:1])+s.position[1:])
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// findHighlight returns the index of the highlight a note belongs to, or -1.
// Kindle puts notes at the end of their highlight, so when several overlap,
// prefer the one ending closest to the note.
func findHighlight(highlights []clipping, note clipping) int {
	best := -1
	for i, h := range highlights {
		if !h.span.overlaps(note.span) {
			continue
		}
		if best < 0 || h.span.end < highlights[best].span.end {
			best = i
		}
	}
	return best
}

func sortByPosition(clippings []clipping) {
	slices.SortStableFunc(clippings, comparePosition)
}

func comparePosition(a, b clipping) int {
	return cmp.Or(
		cmp.Compare(a.span.start, b.span.start),
		cmp.Compare(a.span.end, b.span.end),
		a.added.Compare(b.added),
	)
}

func quote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n")
}

var (
	inlineEscaper = strings.NewReplacer(
		`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `<`, `\<`,
	)
	reBlockMarker = regexp.MustCompile(`(?m)^(\s*)([#>+\-=~])`)
	reListNumber  = regexp.MustCompile(`(?m)^(\s*\d+)([.)])`)
)

// escape makes plain text render literally in Markdown.
func escape(s string) string {
	s = inlineEscaper.Replace(s)
	s = reBlockMarker.ReplaceAllString(s, `$1\$2`)
	return reListNumber.ReplaceAllString(s, `$1\$2`)
}
