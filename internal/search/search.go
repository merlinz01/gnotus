// Package search indexes documents in Meilisearch and searches them.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/merlinz01/gnotus/internal/markdown"
	"github.com/merlinz01/gnotus/internal/store"
)

// Error is an error returned by Meilisearch.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("Meilisearch error %s (%d): %s", e.Code, e.Status, e.Message)
	}
	return fmt.Sprintf("Meilisearch error (%d): %s", e.Status, e.Message)
}

// IsCode reports whether err is a Meilisearch error with the code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// Client is a Meilisearch client for the documents index.
type Client struct {
	URL    string
	APIKey string
	Index  string
	HTTP   *http.Client
}

// New creates a client.
func New(baseURL, apiKey, index string) *Client {
	return &Client{
		URL:    strings.TrimRight(baseURL, "/"),
		APIKey: apiKey,
		Index:  index,
		HTTP:   &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		e := &Error{Status: resp.StatusCode}
		var payload struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		if json.Unmarshal(data, &payload) == nil && payload.Message != "" {
			e.Message, e.Code = payload.Message, payload.Code
		} else {
			e.Message = strings.TrimSpace(string(data))
		}
		return e
	}
	if result != nil {
		return json.Unmarshal(data, result)
	}
	return nil
}

func (c *Client) indexPath(suffix string) string {
	return "/indexes/" + url.PathEscape(c.Index) + suffix
}

type task struct {
	TaskUID int64  `json:"taskUid"`
	UID     int64  `json:"uid"`
	Status  string `json:"status"`
	Error   *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

// The settings that searches rely on.
var indexSettings = map[string]any{
	"searchableAttributes": []string{"title", "text", "urlpath"},
	"displayedAttributes":  []string{"id", "title", "urlpath", "text", "public"},
	"stopWords": []string{
		"the", "and", "is", "to", "a", "of", "in", "for", "on", "with", "as", "that", "by",
	},
	"rankingRules":         []string{"typo", "words", "proximity", "attribute", "exactness"},
	"filterableAttributes": filterableAttributes,
	"typoTolerance": map[string]any{
		"enabled":             true,
		"minWordSizeForTypos": map[string]int{"oneTypo": 5, "twoTypos": 10},
	},
	"pagination": map[string]int{"maxTotalHits": 1000},
}

var filterableAttributes = []string{"public"}

// CreateOrUpdateIndex creates the index if it doesn't exist and applies the settings.
func (c *Client) CreateOrUpdateIndex(ctx context.Context) error {
	// Creating an index that exists only fails the task, which isn't waited for
	var t task
	if err := c.do(ctx, http.MethodPost, "/indexes",
		map[string]string{"uid": c.Index, "primaryKey": "id"}, &t); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPatch, c.indexPath("/settings"), indexSettings, &t)
}

// Doc is a document as stored in the index.
type Doc struct {
	ID      string `json:"id"`
	URLPath string `json:"urlpath"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Public  bool   `json:"public"`
}

// IndexDoc gets the representation of a document in the index.
func IndexDoc(d *store.Doc) Doc {
	return Doc{
		ID:      strconv.FormatInt(d.ID, 10),
		URLPath: d.URLPath,
		Title:   d.Title,
		Text:    markdown.IndexText(d.HTML),
		Public:  d.Public,
	}
}

// IndexDocs adds or updates documents in the index.
func (c *Client) IndexDocs(ctx context.Context, docs ...*store.Doc) error {
	items := make([]Doc, len(docs))
	for i, d := range docs {
		items[i] = IndexDoc(d)
	}
	var t task
	return c.do(ctx, http.MethodPut, c.indexPath("/documents?primaryKey=id"), items, &t)
}

// DeleteDoc removes a document from the index.
func (c *Client) DeleteDoc(ctx context.Context, id int64) error {
	var t task
	return c.do(ctx, http.MethodDelete,
		c.indexPath("/documents/"+strconv.FormatInt(id, 10)), nil, &t)
}

// How long to wait for a full reindex to finish before leaving it to run on its own
const reindexWait = 30 * time.Second

// ReplaceAll replaces the contents of the index with the documents, which also
// removes documents that were deleted while search was disabled.
func (c *Client) ReplaceAll(ctx context.Context, docs []*store.Doc) error {
	var t task
	// Meilisearch processes the tasks in order, so the index is only briefly empty
	if err := c.do(ctx, http.MethodDelete, c.indexPath("/documents"), nil, &t); err != nil {
		return err
	}
	if len(docs) > 0 {
		items := make([]Doc, len(docs))
		for i, d := range docs {
			items[i] = IndexDoc(d)
		}
		if err := c.do(ctx, http.MethodPost, c.indexPath("/documents?primaryKey=id"), items, &t); err != nil {
			return err
		}
	}
	// Wait for the last task, so failures are reported and the index status
	// is current afterwards, unless indexing takes long
	ctx, cancel := context.WithTimeout(ctx, reindexWait)
	defer cancel()
	for {
		var status task
		err := c.do(ctx, http.MethodGet, "/tasks/"+strconv.FormatInt(t.TaskUID, 10), nil, &status)
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return nil
		} else if err != nil {
			return err
		}
		switch status.Status {
		case "succeeded":
			return nil
		case "failed", "canceled":
			message := "Unknown error"
			if status.Error != nil && status.Error.Message != "" {
				message = status.Error.Message
			}
			return &Error{Message: "indexing failed: " + message}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// IndexStatus is the state of the index. Error is set when Meilisearch
// couldn't be reached or returned an error. Configured is false when the
// index lacks the settings searches rely on, such as when it was created by
// indexing a document before a full reindex.
type IndexStatus struct {
	Error         string
	Exists        bool
	Configured    bool
	DocumentCount int
	IsIndexing    bool
	UpdatedAt     *time.Time
}

// Status gets the state of the index, without returning errors.
func (c *Client) Status(ctx context.Context) IndexStatus {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var index struct {
		UpdatedAt *time.Time `json:"updatedAt"`
	}
	var stats struct {
		NumberOfDocuments int  `json:"numberOfDocuments"`
		IsIndexing        bool `json:"isIndexing"`
	}
	var filterable []string
	err := c.do(ctx, http.MethodGet, c.indexPath(""), nil, &index)
	if err == nil {
		err = c.do(ctx, http.MethodGet, c.indexPath("/stats"), nil, &stats)
	}
	if err == nil {
		err = c.do(ctx, http.MethodGet, c.indexPath("/settings/filterable-attributes"), nil, &filterable)
	}
	if IsCode(err, "index_not_found") {
		return IndexStatus{}
	} else if err != nil {
		return IndexStatus{Error: err.Error()}
	}
	configured := true
	for _, attr := range filterableAttributes {
		found := false
		for _, f := range filterable {
			found = found || f == attr
		}
		configured = configured && found
	}
	return IndexStatus{
		Exists:        true,
		Configured:    configured,
		DocumentCount: stats.NumberOfDocuments,
		IsIndexing:    stats.IsIndexing,
		UpdatedAt:     index.UpdatedAt,
	}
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

// Private-use characters marking highlighted search matches
const (
	highlightPre  = ""
	highlightPost = ""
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

// Search searches the documents, optionally only the public ones.
func (c *Client) Search(ctx context.Context, query string, publicOnly bool) ([]Result, error) {
	filter := []string{}
	if publicOnly {
		filter = append(filter, "public = true")
	}
	var response struct {
		Hits []struct {
			ID        json.RawMessage `json:"id"`
			URLPath   string          `json:"urlpath"`
			Public    bool            `json:"public"`
			Formatted struct {
				Title string `json:"title"`
				Text  string `json:"text"`
			} `json:"_formatted"`
		} `json:"hits"`
	}
	err := c.do(ctx, http.MethodPost, c.indexPath("/search"), map[string]any{
		"q":                     query,
		"filter":                filter,
		"limit":                 20,
		"offset":                0,
		"attributesToRetrieve":  []string{"id", "title", "urlpath", "public", "text"},
		"attributesToCrop":      []string{"text"},
		"cropLength":            100,
		"cropMarker":            "...",
		"attributesToHighlight": []string{"title", "text"},
		"highlightPreTag":       highlightPre,
		"highlightPostTag":      highlightPost,
	}, &response)
	if err != nil {
		return nil, err
	}
	results := []Result{}
	for _, hit := range response.Hits {
		var idText string
		if json.Unmarshal(hit.ID, &idText) != nil {
			idText = string(hit.ID)
		}
		id, err := strconv.ParseInt(idText, 10, 64)
		if err != nil {
			continue
		}
		results = append(results, Result{
			ID:      id,
			Title:   highlightHTML(hit.Formatted.Title),
			URLPath: hit.URLPath,
			Text:    highlightHTML(hit.Formatted.Text),
			Public:  hit.Public,
		})
	}
	return results, nil
}
