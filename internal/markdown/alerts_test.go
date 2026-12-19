package markdown

import (
	"strings"
	"testing"
)

func TestAlerts(t *testing.T) {
	icon := func(html string) string {
		// Leave out the icons, which are the same for every alert of a kind
		for {
			start := strings.Index(html, "<svg")
			if start < 0 {
				return html
			}
			end := strings.Index(html, "</svg>")
			html = html[:start] + html[end+len("</svg>"):]
		}
	}
	cases := map[string]string{
		"> [!NOTE]\n> Read this.": `<div class="markdown-alert markdown-alert-note">` +
			`<p class="markdown-alert-title">Note</p><p>Read this.</p></div>`,
		"> [!tip]\n> Lower case.\n> Two lines.": `<div class="markdown-alert markdown-alert-tip">` +
			`<p class="markdown-alert-title">Tip</p><p>Lower case. Two lines.</p></div>`,
		"> [!WARNING]\n>\n> First.\n>\n> - Second": `<div class="markdown-alert markdown-alert-warning">` +
			`<p class="markdown-alert-title">Warning</p><p>First.</p><ul><li>Second</li></ul></div>`,
		"> [!CAUTION]  \n> After a hard break.": `<div class="markdown-alert markdown-alert-caution">` +
			`<p class="markdown-alert-title">Caution</p><p>After a hard break.</p></div>`,
		"> [!IMPORTANT]\n> **Bold** start.": `<div class="markdown-alert markdown-alert-important">` +
			`<p class="markdown-alert-title">Important</p><p><strong>Bold</strong> start.</p></div>`,
		// Not alerts
		"> [!NOTE] On the same line.": `<blockquote><p>[!NOTE] On the same line.</p></blockquote>`,
		"> [!NOTE]":                   `<blockquote><p>[!NOTE]</p></blockquote>`,
		"> [!OTHER]\n> Unknown kind.": `<blockquote><p>[!OTHER] Unknown kind.</p></blockquote>`,
		"> Text\n> [!NOTE]":           `<blockquote><p>Text [!NOTE]</p></blockquote>`,
		"- > [!NOTE]\n  > In a list.": `<ul><li><blockquote><p>[!NOTE] In a list.</p></blockquote></li></ul>`,
	}
	for source, want := range cases {
		html, _ := Render(source)
		if normalizeHTML(icon(html)) != normalizeHTML(want) {
			t.Errorf("Render(%q):\n got: %s\nwant: %s", source, html, want)
		}
	}
}

func TestAlertIcon(t *testing.T) {
	html, _ := Render("> [!NOTE]\n> Read this.")
	if !strings.Contains(html, `<p class="markdown-alert-title"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"`) {
		t.Errorf("no icon in %s", html)
	}
	if got := Summarize(html, 160); got != "Read this." {
		t.Errorf("summary %q", got)
	}
}
