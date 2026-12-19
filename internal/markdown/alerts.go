package markdown

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The kinds of GitHub's alerts, with their titles and icons. The icons are
// from Lucide (https://lucide.dev), like the server's; see its icons.go.
var alertKinds = map[string]struct{ title, icon string }{
	"note": {"Note", `<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>`},
	"tip": {"Tip", `<path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/>` +
		`<path d="M9 18h6"/><path d="M10 22h4"/>`},
	"important": {"Important", `<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>` +
		`<path d="M12 7v2"/><path d="M12 13h.01"/>`},
	"warning": {"Warning", `<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/>` +
		`<path d="M12 9v4"/><path d="M12 17h.01"/>`},
	"caution": {"Caution", `<path d="M12 16h.01"/><path d="M12 8v4"/>` +
		`<path d="M15.312 2a2 2 0 0 1 1.414.586l4.688 4.688A2 2 0 0 1 22 8.688v6.624a2 2 0 0 1-.586 1.414l-4.688 4.688a2 2 0 0 1-1.414.586H8.688a2 2 0 0 1-1.414-.586l-4.688-4.688A2 2 0 0 1 2 15.312V8.688a2 2 0 0 1 .586-1.414l4.688-4.688A2 2 0 0 1 8.688 2z"/>`},
}

// The marker on the first line of an alert, alone on its line
var alertMarker = regexp.MustCompile(`(?i)^\[!(note|tip|important|warning|caution)\][ \t]*(\n|$)`)

// makeAlert makes an alert of a top-level quote that starts with a marker
// like [!NOTE] on a line of its own, as GitHub does, or returns nil.
func makeAlert(quote *html.Node) *html.Node {
	if quote.Type != html.ElementNode || quote.DataAtom != atom.Blockquote {
		return nil
	}
	para := firstElementChild(quote)
	if para == nil || para.DataAtom != atom.P || para.FirstChild == nil || para.FirstChild.Type != html.TextNode {
		return nil
	}
	text := para.FirstChild
	m := alertMarker.FindStringSubmatchIndex(text.Data)
	if m == nil {
		return nil
	}
	// Like GitHub, a marker with nothing after it isn't an alert
	if !hasContentAfter(text, m[1]) {
		return nil
	}
	kind := alertKinds[strings.ToLower(text.Data[m[2]:m[3]])]
	text.Data = text.Data[m[1]:]
	// The marker may end with a hard line break
	if text.Data == "" {
		next := text.NextSibling
		para.RemoveChild(text)
		if next != nil && next.DataAtom == atom.Br {
			para.RemoveChild(next)
		}
		if next = para.FirstChild; next != nil && next.Type == html.TextNode {
			next.Data = strings.TrimLeft(next.Data, "\n")
		}
	}
	if firstElementChild(para) == nil && strings.TrimSpace(nodeText(para, "", false)) == "" {
		quote.RemoveChild(para)
	}

	class := "markdown-alert-" + strings.ToLower(kind.title)
	alert := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div,
		Attr: []html.Attribute{{Key: "class", Val: "markdown-alert " + class}}}
	title := &html.Node{Type: html.ElementNode, Data: "p", DataAtom: atom.P,
		Attr: []html.Attribute{{Key: "class", Val: "markdown-alert-title"}}}
	for _, n := range parseFragment([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" ` +
		`fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" ` +
		`aria-hidden="true">` + kind.icon + `</svg>`)) {
		title.AppendChild(n)
	}
	title.AppendChild(&html.Node{Type: html.TextNode, Data: kind.title})
	alert.AppendChild(title)
	for c := quote.FirstChild; c != nil; c = quote.FirstChild {
		quote.RemoveChild(c)
		alert.AppendChild(c)
	}
	return alert
}

// hasContentAfter reports whether the quote has anything after the marker,
// which ends at the offset in the text node.
func hasContentAfter(text *html.Node, offset int) bool {
	if strings.TrimSpace(text.Data[offset:]) != "" {
		return true
	}
	for n := text.NextSibling; n != nil; n = n.NextSibling {
		if n.DataAtom != atom.Br && (n.Type != html.TextNode || strings.TrimSpace(n.Data) != "") {
			return true
		}
	}
	for n := text.Parent.NextSibling; n != nil; n = n.NextSibling {
		if n.Type == html.ElementNode {
			return true
		}
	}
	return false
}

func firstElementChild(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}
