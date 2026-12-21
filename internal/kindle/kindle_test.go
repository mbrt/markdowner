package kindle

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mbrt/markdowner/internal/output"
)

const day = "Added on Saturday, August 20, 2022 "

// entry formats a clipping the way Kindle does.
func entry(book, meta, text string) string {
	return strings.Join([]string{book, "- Your " + meta, "", text, separator, ""}, "\r\n")
}

func convertOne(t *testing.T, entries ...string) output.Doc {
	t.Helper()
	results := Convert(strings.Join(entries, ""), Options{})
	require.Len(t, results, 1)
	require.NoError(t, results[0].Err)
	return results[0].Doc
}

func TestConvert_GroupsByBook(t *testing.T) {
	data := "\ufeff" +
		entry("First (Doe, Jane)", "Highlight on page 4 | Location 50-51 | "+day+"1:00:00 PM", "Later passage.") +
		entry("Second (John Smith)", "Highlight on Location 7-7 | "+day+"2:00:00 PM", "Other book.") +
		entry("Only bookmarks (Doe, Jane)", "Bookmark on page v | Location 58 | "+day+"2:30:00 PM", "") +
		"\ufeff" + entry("First (Doe, Jane)", "Highlight on page 2 | Location 20-21 | "+day+"3:00:00 PM", "Earlier passage.")

	results := Convert(data, Options{Source: "kindle", Tags: []string{"books"}})
	require.Len(t, results, 2)

	first := results[0]
	require.NoError(t, first.Err)
	assert.Equal(t, output.Frontmatter{
		Title:  "First",
		Author: "Jane Doe",
		Source: "kindle",
		Saved:  time.Date(2022, 8, 20, 15, 0, 0, 0, time.UTC),
		Tags:   []string{"books"},
	}, first.Doc.Frontmatter)
	assert.Equal(t, `> Earlier passage.

— Page 2, location 20-21

> Later passage.

— Page 4, location 50-51
`, first.Doc.Markdown)

	second := results[1]
	require.NoError(t, second.Err)
	assert.Equal(t, "Second", second.Doc.Frontmatter.Title)
	assert.Equal(t, "John Smith", second.Doc.Frontmatter.Author)
	assert.Equal(t, "> Other book.\n\n— Location 7\n", second.Doc.Markdown)
}

func TestConvert_SavedIsLatestClipping(t *testing.T) {
	doc := convertOne(t,
		entry("B (A)", "Highlight on Location 1-2 | Added on Monday, March 6, 2023 8:59:09 PM", "One."),
		entry("B (A)", "Highlight on Location 9-9 | Added on Saturday, August 20, 2022 12:04:41 AM", "Two."),
	)
	assert.Equal(t, time.Date(2023, 3, 6, 20, 59, 9, 0, time.UTC), doc.Frontmatter.Saved)
}

func TestConvert_TitleAndAuthor(t *testing.T) {
	tests := []struct {
		line, title, author string
	}{
		{"Cribsheet (The ParentData Series) (Oster, Emily)", "Cribsheet (The ParentData Series)", "Emily Oster"},
		{"Native Land (Herndon, James )", "Native Land", "James Herndon"},
		{"Two Authors (Doe, Jane;Smith, John)", "Two Authors", "Jane Doe, John Smith"},
		{"Suffix (King, Martin Luther, Jr.)", "Suffix", "King, Martin Luther, Jr."},
		{"No author", "No author", ""},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			doc := convertOne(t, entry(tt.line, "Highlight on Location 1-1 | "+day+"1:00:00 PM", "Text."))
			assert.Equal(t, tt.title, doc.Frontmatter.Title)
			assert.Equal(t, tt.author, doc.Frontmatter.Author)
		})
	}
}

func TestConvert_AdjustedHighlights(t *testing.T) {
	doc := convertOne(t,
		entry("B (A)", "Highlight on Location 10-10 | "+day+"1:00:00 PM", "The"),
		entry("B (A)", "Highlight on Location 10-12 | "+day+"1:01:00 PM", "The whole sentence. And more."),
		entry("B (A)", "Highlight on Location 12-12 | "+day+"1:02:00 PM", "And more."),
		// Overlapping, but with different text.
		entry("B (A)", "Highlight on Location 12-13 | "+day+"1:03:00 PM", "more. Then the rest."),
		// Same text, but somewhere else.
		entry("B (A)", "Highlight on Location 99-99 | "+day+"1:04:00 PM", "The"),
	)
	assert.Equal(t, `> The whole sentence. And more.

— Location 10-12

> more. Then the rest.

— Location 12-13

> The

— Location 99
`, doc.Markdown)
}

func TestConvert_Notes(t *testing.T) {
	doc := convertOne(t,
		entry("B (A)", "Note on page 9 | Location 90 | "+day+"1:00:00 PM", "Standalone."),
		entry("B (A)", "Note on page 1 | Location 12 | "+day+"1:01:00 PM", "My thoughts."),
		entry("B (A)", "Highlight on page 1 | Location 10-12 | "+day+"1:02:00 PM", "Passage."),
	)
	assert.Equal(t, `> Passage.

**Note:** My thoughts.

— Page 1, location 10-12

**Note:** Standalone.

— Page 9, location 90
`, doc.Markdown)
}

func TestConvert_PagesWithoutLocation(t *testing.T) {
	doc := convertOne(t,
		entry("B (A)", "Highlight on page 12-12 | "+day+"1:00:00 PM", "Second."),
		entry("B (A)", "Highlight on page 3-4 | "+day+"1:01:00 PM", "First."),
	)
	assert.Equal(t, "> First.\n\n— Page 3-4\n\n> Second.\n\n— Page 12\n", doc.Markdown)
}

func TestConvert_EscapesMarkdown(t *testing.T) {
	doc := convertOne(t, entry("B (A)", "Highlight on Location 1-3 | "+day+"1:00:00 PM",
		"- a *star* and snake_case\r\n\r\n1. <b>[x]"))
	assert.Equal(t, `> \- a \*star\* and snake\_case
>
> 1\. \<b>\[x]

— Location 1-3
`, doc.Markdown)
}

func TestConvert_MalformedEntries(t *testing.T) {
	results := Convert(
		entry("B (A)", "Highlight on Location 1-1 | "+day+"1:00:00 PM", "Good.")+
			"B (A)\r\n- La tua evidenziazione alla posizione 5-6\r\n\r\nTesto.\r\n==========\r\n"+
			entry("B (A)", "Highlight on Location 8-8 | Added on someday", "Bad date."),
		Options{})
	require.Len(t, results, 3)
	assert.ErrorContains(t, results[0].Err, "line 6")
	assert.ErrorContains(t, results[0].Err, "unrecognized metadata")
	assert.ErrorContains(t, results[1].Err, "line 11")
	assert.ErrorContains(t, results[1].Err, "unrecognized date")
	require.NoError(t, results[2].Err)
	assert.Contains(t, results[2].Doc.Markdown, "Good.")
}

func TestConvert_Empty(t *testing.T) {
	assert.Empty(t, Convert("", Options{}))
}
