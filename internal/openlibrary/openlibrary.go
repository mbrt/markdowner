// Package openlibrary finds books on Open Library.
package openlibrary

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	defaultBaseURL = "https://openlibrary.org"
	// Open Library allows one request per second to anonymous clients.
	defaultInterval = time.Second

	searchFields = "key,title,subtitle,author_name,author_alternative_name,edition_count,editions,editions.title,editions.subtitle"
	searchLimit  = "10"
)

// Client searches books on Open Library. It is safe for concurrent use:
// requests can overlap, but they start at least one interval apart.
type Client struct {
	baseURL  string
	interval time.Duration
	http     *http.Client

	mu   sync.Mutex
	next time.Time // when the next request can start
}

// NewClient returns a client for openlibrary.org. The timeout applies to each
// request, and doesn't include the time spent waiting for the rate limit.
func NewClient(timeout time.Duration) *Client {
	return &Client{
		baseURL:  defaultBaseURL,
		interval: defaultInterval,
		http:     &http.Client{Timeout: timeout},
	}
}

type searchResponse struct {
	Docs []work `json:"docs"`
}

type work struct {
	titled
	Key          string   `json:"key"`
	Authors      []string `json:"author_name"`
	AltAuthors   []string `json:"author_alternative_name"`
	EditionCount int      `json:"edition_count"`
	Editions     struct {
		Docs []titled `json:"docs"`
	} `json:"editions"`
}

type titled struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

// FindWork returns the URL of the work with the given title and author, or an
// empty string if there's no match for both.
func (c *Client) FindWork(ctx context.Context, title, author string) (string, error) {
	if len(words(author)) == 0 {
		// The title alone is not enough to identify a book.
		return "", nil
	}
	for _, t := range titleVariants(title) {
		works, err := c.search(ctx, strings.Join(append(words(t), words(author)...), " "))
		if err != nil {
			return "", err
		}
		if w, ok := bestMatch(works, t, author); ok {
			return defaultBaseURL + w.Key, nil
		}
	}
	return "", nil
}

func (c *Client) search(ctx context.Context, query string) ([]work, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	params := url.Values{"q": {query}, "fields": {searchFields}, "limit": {searchLimit}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search.json?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searching Open Library: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("searching Open Library: unexpected status %s", resp.Status)
	}
	var res searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("decoding Open Library response: %w", err)
	}
	return res.Docs, nil
}

// wait reserves the next free slot and blocks until it starts.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	slot := time.Now()
	if c.next.After(slot) {
		slot = c.next
	}
	c.next = slot.Add(c.interval)
	c.mu.Unlock()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(slot)):
		return nil
	}
}

// bestMatch returns the matching work with the most editions, because Open
// Library can have duplicates of the same work.
func bestMatch(works []work, title, author string) (work, bool) {
	var (
		best  work
		found bool
	)
	for _, w := range works {
		if !w.matchesTitle(title) || !w.matchesAuthor(author) {
			continue
		}
		if !found || w.EditionCount > best.EditionCount {
			best, found = w, true
		}
	}
	return best, found
}

func (w work) matchesTitle(title string) bool {
	want := words(title)
	// Translated titles are only in the editions.
	for _, t := range append([]titled{w.titled}, w.Editions.Docs...) {
		candidates := titleVariants(t.Title)
		if t.Subtitle != "" {
			candidates = append(candidates, t.Title+" "+t.Subtitle)
		}
		for _, c := range candidates {
			if slices.Equal(words(c), want) {
				return true
			}
		}
	}
	return false
}

func (w work) matchesAuthor(author string) bool {
	want := nameWords(author)
	for _, a := range slices.Concat(w.Authors, w.AltAuthors) {
		got := nameWords(a)
		if len(got) > 0 && (isSubset(got, want) || isSubset(want, got)) {
			return true
		}
	}
	return false
}

var (
	reTrailingParens = regexp.MustCompile(`\s*\([^()]*\)\s*$`)
	reVolume         = regexp.MustCompile(`(?i)\d|\b(vol|volume|book|part)\b`)
)

// titleVariants returns the title without trailing parentheses, which contain
// series and edition names, followed by the same without subtitle. Subtitles
// that identify a volume are never removed.
func titleVariants(title string) []string {
	full := title
	for {
		stripped := reTrailingParens.ReplaceAllString(full, "")
		if stripped == full || strings.TrimSpace(stripped) == "" {
			break
		}
		full = stripped
	}
	main, subtitle, ok := strings.Cut(full, ":")
	if !ok || strings.TrimSpace(main) == "" || reVolume.MatchString(subtitle) {
		return []string{full}
	}
	return []string{full, main}
}

// words splits s into lowercase words, without punctuation and diacritics.
func words(s string) []string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(s))
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// nameWords returns the words of a name without initials, which are often
// missing or written differently.
func nameWords(s string) []string {
	return slices.DeleteFunc(words(s), func(w string) bool {
		r := []rune(w)
		return len(r) == 1 && r[0] < unicode.MaxASCII
	})
}

func isSubset(sub, set []string) bool {
	if len(sub) == 0 {
		return false
	}
	for _, s := range sub {
		if !slices.Contains(set, s) {
			return false
		}
	}
	return true
}
