// Package kindle converts Kindle clippings files to Markdown documents.
package kindle

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const separator = "=========="

type kind string

const (
	kindHighlight kind = "highlight"
	kindNote      kind = "note"
	kindBookmark  kind = "bookmark"
)

// span is an inclusive range of positions in a book.
type span struct {
	start, end int
}

func (s span) overlaps(o span) bool {
	return s.start <= o.end && o.start <= s.end
}

// clipping is a single entry of the clippings file.
type clipping struct {
	// book is the unparsed title line, which identifies the book.
	book string
	kind kind
	// position is the human readable position, e.g. "page 3, location 40-41".
	position string
	// span is the location range, or the page range when there's no location.
	span  span
	added time.Time
	text  string
}

var (
	reMeta     = regexp.MustCompile(`^- Your (Highlight|Note|Bookmark) (?:on|at) (.+?)\s*\| Added on (.+)$`)
	reLocation = regexp.MustCompile(`(?i)\blocation (\d+)(?:-(\d+))?`)
	rePage     = regexp.MustCompile(`(?i)\bpage (\d+)(?:-(\d+))?`)
	reAuthor   = regexp.MustCompile(`^(.+?)\s*\(([^()]+)\)$`)
)

// Kindle writes dates differently for US and international English.
var dateLayouts = []string{
	"Monday, January 2, 2006 3:04:05 PM",
	"Monday, January 2, 2006 15:04:05",
	"Monday, 2 January 2006 15:04:05",
	"Monday, 2 January 2006 3:04:05 PM",
}

// parse splits a clippings file into entries. Entries that cannot be parsed
// are reported as errors and don't prevent parsing the others.
func parse(data string) ([]clipping, []error) {
	// Kindle can write a byte order mark at the start of any entry.
	data = strings.ReplaceAll(data, "\ufeff", "")
	data = strings.ReplaceAll(data, "\r\n", "\n")

	var (
		clippings []clipping
		errs      []error
		entry     []string
		startLine = 1
	)
	flush := func(nextLine int) {
		if strings.TrimSpace(strings.Join(entry, "")) != "" {
			c, err := parseEntry(entry)
			if err != nil {
				errs = append(errs, fmt.Errorf("clipping at line %d: %w", startLine, err))
			} else {
				clippings = append(clippings, c)
			}
		}
		entry = nil
		startLine = nextLine
	}

	lines := strings.Split(data, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == separator {
			flush(i + 2)
			continue
		}
		entry = append(entry, line)
	}
	flush(len(lines) + 1)
	return clippings, errs
}

func parseEntry(lines []string) (clipping, error) {
	if len(lines) < 2 {
		return clipping{}, fmt.Errorf("missing metadata line")
	}
	meta := strings.TrimSpace(lines[1])
	m := reMeta.FindStringSubmatch(meta)
	if m == nil {
		return clipping{}, fmt.Errorf("unrecognized metadata %q (only English is supported)", meta)
	}
	added, err := parseAdded(m[3])
	if err != nil {
		return clipping{}, err
	}
	return clipping{
		book:     strings.TrimSpace(lines[0]),
		kind:     kind(strings.ToLower(m[1])),
		position: formatPosition(m[2]),
		span:     parseSpan(m[2]),
		added:    added,
		text:     strings.TrimSpace(strings.Join(lines[2:], "\n")),
	}, nil
}

func parseAdded(s string) (time.Time, error) {
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date %q", s)
}

// formatPosition turns "page 3 | Location 40-41" into "page 3, location 40-41".
func formatPosition(s string) string {
	parts := strings.Split(s, "|")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Replace(p, "Location", "location", 1)
		// Single-position highlights are written as "557-557".
		if label, rng, ok := strings.Cut(p, " "); ok {
			if start, end, ok := strings.Cut(rng, "-"); ok && start == end {
				p = label + " " + start
			}
		}
		parts[i] = p
	}
	return strings.Join(parts, ", ")
}

func parseSpan(s string) span {
	m := reLocation.FindStringSubmatch(s)
	if m == nil {
		m = rePage.FindStringSubmatch(s)
	}
	if m == nil {
		return span{}
	}
	// The regexes only match digits.
	start, _ := strconv.Atoi(m[1])
	end, _ := strconv.Atoi(m[2])
	return span{start: start, end: max(start, end)}
}

// parseBook splits a title line, "Title (Last, First)", into title and author.
// The author is empty if the line has no trailing parentheses.
func parseBook(s string) (title, author string) {
	m := reAuthor.FindStringSubmatch(s)
	if m == nil {
		return s, ""
	}
	var authors []string
	for a := range strings.SplitSeq(m[2], ";") {
		if a = strings.TrimSpace(a); a != "" {
			authors = append(authors, displayName(a))
		}
	}
	return m[1], strings.Join(authors, ", ")
}

// displayName turns "Last, First" into "First Last". Other forms are ambiguous
// and are returned as they are.
func displayName(s string) string {
	if strings.Count(s, ",") != 1 {
		return s
	}
	last, first, _ := strings.Cut(s, ",")
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}
