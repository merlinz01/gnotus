package search

import "testing"

// Ported from test_highlight_html in test/test_pages.py
func TestHighlightHTML(t *testing.T) {
	text := "<b>" + highlightPre + "match" + highlightPost + "</b>"
	if got, want := highlightHTML(text), `&lt;b&gt;<em class="search-highlight">match</em>&lt;/b&gt;`; got != want {
		t.Fatalf("highlightHTML(%q) = %q, want %q", text, got, want)
	}
	if got := highlightHTML("a " + highlightPre + "b"); got != "a b" {
		t.Fatalf("unbalanced highlight gave %q", got)
	}
}
