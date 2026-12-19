// Package search searches the documents with SQLite's full-text search.
//
// The index is the docs_search table, which reads its text from the docs
// table. Triggers on the docs table keep it up to date, so documents are
// indexed in the same transaction that changes them.
package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Index searches the documents in a database.
type Index struct {
	db *sql.DB
}

// New creates an index for the database, which must be migrated.
func New(db *sql.DB) *Index {
	return &Index{db: db}
}

// Rebuild rebuilds the index from the documents, returning the number indexed.
// The index is kept up to date as documents change, so this is only needed if
// it was damaged, such as by changing the database by hand.
func (x *Index) Rebuild(ctx context.Context) (int, error) {
	if _, err := x.db.ExecContext(ctx,
		`INSERT INTO "docs_search" ("docs_search") VALUES ('rebuild')`); err != nil {
		return 0, err
	}
	var n int
	err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "docs_search_docsize"`).Scan(&n)
	return n, err
}

// IndexStatus is the state of the index. Error is set when the status
// couldn't be checked. InSync is false when the index doesn't match the
// documents.
type IndexStatus struct {
	Error         string
	InSync        bool
	DocumentCount int
}

// Status checks the index against the documents, without returning errors.
func (x *Index) Status(ctx context.Context) IndexStatus {
	var status IndexStatus
	if err := x.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM "docs_search_docsize"`).Scan(&status.DocumentCount); err != nil {
		return IndexStatus{Error: err.Error()}
	}
	// Compares the index with the documents, failing if they differ
	_, err := x.db.ExecContext(ctx,
		`INSERT INTO "docs_search" ("docs_search", "rank") VALUES ('integrity-check', 1)`)
	if err != nil && !isCorrupt(err) {
		return IndexStatus{Error: err.Error()}
	}
	status.InSync = err == nil
	return status
}

// isCorrupt reports whether err is SQLite's error for an index that doesn't
// match its content.
func isCorrupt(err error) bool {
	var coded interface{ Code() int }
	// SQLITE_CORRUPT, possibly extended as SQLITE_CORRUPT_VTAB
	return errors.As(err, &coded) && coded.Code()&0xff == 11
}

// Result is a search result, with the matches in the title and text
// highlighted as HTML.
type Result struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	URLPath string `json:"urlpath"`
	Text    string `json:"text"`
	Public  bool   `json:"public"`
}

// Private-use characters marking highlighted search matches, which
// documents are unlikely to have.
const (
	highlightPre  = "\ue000"
	highlightPost = "\ue001"
)

// highlightHTML converts highlighted text to HTML, escaping the text itself.
func highlightHTML(text string) string {
	text = html.EscapeString(text)
	if strings.Count(text, highlightPre) != strings.Count(text, highlightPost) {
		return strings.NewReplacer(highlightPre, "", highlightPost, "").Replace(text)
	}
	return strings.NewReplacer(
		highlightPre, `<em class="search-highlight">`, highlightPost, "</em>",
	).Replace(text)
}

// The most results a search returns
const maxResults = 20

// The most words in a result's text
const snippetWords = 48

// Words that are left out of searches, since most documents have them
var stopWords = map[string]bool{
	"the": true, "and": true, "is": true, "to": true, "a": true, "of": true, "in": true,
	"for": true, "on": true, "with": true, "as": true, "that": true, "by": true,
}

// Words shorter than this only match whole words, rather than also the
// start of longer words
const minPrefixLength = 3

// The most words of a query that are searched for, since looking for
// misspellings of each word reads the whole vocabulary
const maxQueryWords = 10

// queryWords splits a query into lowercase words like the index's tokenizer,
// without stop words or repeats, keeping at most maxQueryWords.
func queryWords(query string) []string {
	var words []string
	for w := range strings.FieldsFuncSeq(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		w = strings.ToLower(w)
		if !stopWords[w] && !slices.Contains(words, w) {
			words = append(words, w)
			if len(words) == maxQueryWords {
				break
			}
		}
	}
	return words
}

// quote makes a word a string in a full-text query, matching words that
// start with it if it's long enough.
func quote(word string) string {
	q := `"` + strings.ReplaceAll(word, `"`, `""`) + `"`
	if utf8.RuneCountInString(word) >= minPrefixLength {
		q += "*"
	}
	return q
}

// Search searches the documents, optionally only the public ones. Results
// have all of the query's words, or words starting with them. If there are
// few of those, it adds results with words that are misspelled versions of
// the query's words. The misspelled words are highlighted in all results.
func (x *Index) Search(ctx context.Context, query string, publicOnly bool) ([]Result, error) {
	words := queryWords(query)
	if len(words) == 0 {
		return []Result{}, nil
	}
	exact := make([]string, len(words))
	for i, w := range words {
		exact[i] = quote(w)
	}
	match := strings.Join(exact, " AND ")
	ids, err := x.match(ctx, match, publicOnly, nil)
	if err != nil {
		return nil, err
	}
	fuzzy, err := x.fuzzyQuery(ctx, words)
	if err != nil {
		return nil, err
	}
	if fuzzy != "" {
		// Every document with the query's words also matches the fuzzy query
		match = fuzzy
		if len(ids) < maxResults {
			if ids, err = x.match(ctx, fuzzy, publicOnly, ids); err != nil {
				return nil, err
			}
		}
	}
	return x.results(ctx, match, ids)
}

// match runs a full-text query, adding the IDs of the best matches to found,
// up to maxResults.
func (x *Index) match(ctx context.Context, match string, publicOnly bool, found []int64) ([]int64, error) {
	query := `SELECT "docs"."id" FROM "docs_search" JOIN "docs" ON "docs"."id" = "docs_search"."rowid"
WHERE "docs_search" MATCH ?`
	if publicOnly {
		query += ` AND "docs"."public" = 1`
	}
	// Matches in the title count the most, then the slug (the last part of the URL path)
	query += ` ORDER BY bm25("docs_search", 10.0, 5.0, 1.0) LIMIT ?`
	rows, err := x.db.QueryContext(ctx, query, match, maxResults)
	if err != nil {
		return nil, fmt.Errorf("searching for %s: %w", match, err)
	}
	defer rows.Close()
	ids := found
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if len(ids) < maxResults && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// results gets the documents in order, highlighting the words that match the
// full-text query, which they must all match.
func (x *Index) results(ctx context.Context, match string, ids []int64) ([]Result, error) {
	results := make([]Result, 0, len(ids))
	if len(ids) == 0 {
		return results, nil
	}
	args := []any{highlightPre, highlightPost, highlightPre, highlightPost, snippetWords, match}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := x.db.QueryContext(ctx, `SELECT "docs"."id", "docs"."urlpath", "docs"."public",
    highlight("docs_search", 0, ?, ?),
    snippet("docs_search", 2, ?, ?, '...', ?)
FROM "docs_search" JOIN "docs" ON "docs"."id" = "docs_search"."rowid"
WHERE "docs_search" MATCH ? AND "docs_search"."rowid" IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("highlighting %s: %w", match, err)
	}
	defer rows.Close()
	byID := map[int64]Result{}
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.ID, &r.URLPath, &r.Public, &r.Title, &r.Text); err != nil {
			return nil, err
		}
		r.Title, r.Text = highlightHTML(r.Title), highlightHTML(r.Text)
		byID[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			results = append(results, r)
		}
	}
	return results, nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// The most misspellings of a word that a search looks for
const maxMisspellings = 10

// typos is how many typos a word may have, by its length, like Meilisearch's
// defaults: none for short words, one from 5 letters and two from 10.
func typos(word string) int {
	switch n := utf8.RuneCountInString(word); {
	case n >= 10:
		return 2
	case n >= 5:
		return 1
	}
	return 0
}

// fuzzyQuery makes a full-text query that also matches the indexed words
// within a few typos of the query's words, or "" if there aren't any.
func (x *Index) fuzzyQuery(ctx context.Context, words []string) (string, error) {
	groups := make([]string, len(words))
	hasTypos := false
	for i, w := range words {
		alternatives := []string{quote(w)}
		if k := typos(w); k > 0 {
			misspelled, err := x.similarWords(ctx, w, k)
			if err != nil {
				return "", err
			}
			for _, m := range misspelled {
				alternatives = append(alternatives, quote(m))
			}
			hasTypos = hasTypos || len(misspelled) > 0
		}
		groups[i] = "(" + strings.Join(alternatives, " OR ") + ")"
	}
	if !hasTypos {
		return "", nil
	}
	return strings.Join(groups, " AND "), nil
}

// similarWords gets the indexed words within maxDistance edits of the word,
// closest first.
func (x *Index) similarWords(ctx context.Context, word string, maxDistance int) ([]string, error) {
	n := utf8.RuneCountInString(word)
	// SQLite's length() counts characters
	rows, err := x.db.QueryContext(ctx, `SELECT "term" FROM "docs_search_vocab"
WHERE length("term") BETWEEN ? AND ?`, n-maxDistance, n+maxDistance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type candidate struct {
		word     string
		distance int
	}
	var found []candidate
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, err
		}
		if d := editDistance(word, term, maxDistance); d > 0 && d <= maxDistance {
			found = append(found, candidate{term, d})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(found, func(a, b candidate) int { return a.distance - b.distance })
	words := make([]string, 0, min(len(found), maxMisspellings))
	for _, c := range found[:min(len(found), maxMisspellings)] {
		words = append(words, c.word)
	}
	return words, nil
}

// editDistance gets the number of insertions, deletions, substitutions and
// swaps of adjacent characters that turn a into b, or more than limit if it
// exceeds limit.
func editDistance(a, b string, limit int) int {
	ra, rb := []rune(a), []rune(b)
	// Rows of the distances between prefixes of a and b
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
			rowMin = min(rowMin, cur[j])
		}
		if rowMin > limit {
			return limit + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}
