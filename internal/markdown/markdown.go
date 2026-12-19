// Package markdown renders document Markdown to sanitized HTML, and gets
// text from the HTML for summaries and search.
package markdown

import (
	"bytes"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Subtitle is a heading of a document, linked to by its hash.
type Subtitle struct {
	Title string `json:"title"`
	Hash  string `json:"hash"`
}

var md = newMarkdown()

// newMarkdown creates a CommonMark renderer with GitHub's tables,
// strikethrough, autolinks and task lists. Indented code blocks are disabled, so that
// indented text isn't shown as code by accident; fenced code blocks still work.
func newMarkdown() goldmark.Markdown {
	codeBlockType := reflect.TypeOf(parser.NewCodeBlockParser())
	var blockParsers []util.PrioritizedValue
	for _, p := range parser.DefaultBlockParsers() {
		if reflect.TypeOf(p.Value) != codeBlockType {
			blockParsers = append(blockParsers, p)
		}
	}
	// After the paragraph parser, so it only gets the indented lines no other parser accepts
	blockParsers = append(blockParsers, util.Prioritized(indentedParagraphParser{parser.NewParagraphParser()}, 1001))
	p := parser.NewParser(
		parser.WithBlockParsers(blockParsers...),
		parser.WithInlineParsers(parser.DefaultInlineParsers()...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		parser.WithInlineParsers(util.Prioritized(strikethroughParser{}, 500)),
		parser.WithASTTransformers(util.Prioritized(imageSizeTransformer{}, 500)),
	)
	return goldmark.New(
		goldmark.WithParser(p),
		goldmark.WithExtensions(
			// The sanitizer removes style attributes, so the alignment goes in align
			extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
			extension.Linkify,
			extension.TaskList,
		),
		goldmark.WithRendererOptions(
			ghtml.WithUnsafe(), // Raw HTML is sanitized afterwards
			renderer.WithNodeRenderers(util.Prioritized(strikethroughRenderer{}, 500)),
		),
	)
}

// indentedParagraphParser starts paragraphs on indented lines,
// which would otherwise be indented code blocks.
type indentedParagraphParser struct {
	parser.BlockParser
}

func (indentedParagraphParser) CanAcceptIndentedLine() bool { return true }

// strikethroughParser parses strikethrough text between double tildes,
// unlike GitHub's, which also accepts single tildes.
type strikethroughParser struct{}

type strikethroughDelimiter struct{}

func (strikethroughDelimiter) IsDelimiter(b byte) bool { return b == '~' }

func (strikethroughDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

func (strikethroughDelimiter) OnMatch(int) ast.Node { return east.NewStrikethrough() }

func (strikethroughParser) Trigger() []byte { return []byte{'~'} }

func (strikethroughParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 1, strikethroughDelimiter{})
	if node == nil || node.OriginalLength != 2 || before == '~' {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	pc.PushDelimiter(node)
	return node
}

func (strikethroughParser) CloseBlock(ast.Node, parser.Context) {}

// imageSizes are the named image sizes, as classes that size images to a
// percentage of the content width.
var imageSizes = map[string]string{"small": "img-small", "medium": "img-medium", "large": "img-large"}

var imageSizePattern = regexp.MustCompile(`\|\s*(small|medium|large|[1-9][0-9]{0,4})\s*$`)

// imageSizeTransformer sizes images whose alt text ends with "|" and a width
// in pixels or a named size, like ![diagram|300](url) or ![diagram|small](url),
// removing the size from the alt text.
type imageSizeTransformer struct{}

func (imageSizeTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		img, ok := n.(*ast.Image)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		t, ok := img.LastChild().(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		value := t.Segment.Value(source)
		m := imageSizePattern.FindSubmatchIndex(value)
		// An escaped \| is part of the alt text
		if m == nil || m[0] > 0 && value[m[0]-1] == '\\' {
			return ast.WalkContinue, nil
		}
		size := string(value[m[2]:m[3]])
		if class, ok := imageSizes[size]; ok {
			img.SetAttributeString("class", class)
		} else {
			img.SetAttributeString("width", size)
		}
		alt := t.Segment.WithStop(t.Segment.Start + m[0])
		t.Segment = alt.TrimRightSpace(source)
		return ast.WalkContinue, nil
	})
}

// strikethroughRenderer renders strikethrough text with <s> elements.
type strikethroughRenderer struct{}

func (strikethroughRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(east.KindStrikethrough, func(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
		tag := "</s>"
		if entering {
			tag = "<s>"
		}
		_, err := w.WriteString(tag)
		return ast.WalkContinue, err
	})
}

// The elements, attributes and URL schemes allowed by default by ammonia,
// the sanitizer the Python version of Gnotus used.
var policy = newPolicy()

func newPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	tags := []string{
		"a", "abbr", "acronym", "area", "article", "aside", "b", "bdi", "bdo", "blockquote", "br",
		"caption", "center", "cite", "code", "col", "colgroup", "data", "dd", "del", "details",
		"dfn", "div", "dl", "dt", "em", "figcaption", "figure", "footer", "h1", "h2", "h3", "h4",
		"h5", "h6", "header", "hgroup", "hr", "i", "img", "ins", "kbd", "li", "map", "mark",
		"nav", "ol", "p", "pre", "q", "rp", "rt", "rtc", "ruby", "s", "samp", "small", "span",
		"strike", "strong", "sub", "summary", "sup", "table", "tbody", "td", "th", "thead",
		"time", "tr", "tt", "u", "ul", "var", "wbr",
	}
	p.AllowElements(tags...)
	p.AllowNoAttrs().OnElements(tags...)
	p.AllowAttrs("lang", "title").Globally()
	p.AllowAttrs("href", "hreflang").OnElements("a")
	p.AllowAttrs("dir").OnElements("bdo")
	p.AllowAttrs("cite").OnElements("blockquote", "q")
	p.AllowAttrs("align", "char", "charoff", "span").OnElements("col", "colgroup")
	p.AllowAttrs("cite", "datetime").OnElements("del", "ins")
	p.AllowAttrs("align", "size", "width").OnElements("hr")
	p.AllowAttrs("align", "alt", "height", "src", "width").OnElements("img")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^img-(small|medium|large)$`)).OnElements("img")
	p.AllowAttrs("start").OnElements("ol")
	p.AllowAttrs("align", "char", "charoff", "summary").OnElements("table")
	p.AllowAttrs("align", "char", "charoff").OnElements("tbody", "tfoot", "thead", "tr")
	p.AllowAttrs("align", "char", "charoff", "colspan", "headers", "rowspan").OnElements("td", "th")
	p.AllowAttrs("scope").OnElements("th")
	// Task list checkboxes, which Render makes read-only
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowURLSchemes(
		"bitcoin", "ftp", "ftps", "geo", "http", "https", "im", "irc", "ircs", "magnet", "mailto",
		"mms", "mx", "news", "nntp", "openpgp4fpr", "sip", "sms", "smsto", "ssh", "tel", "url",
		"webcal", "wtai", "xmpp",
	)
	p.AllowRelativeURLs(true)
	return p
}

// Sanitize removes the elements and attributes that aren't allowed in
// document content from HTML.
func Sanitize(s string) string {
	return policy.Sanitize(s)
}

// Render renders Markdown to sanitized HTML, giving each heading a unique ID
// and an anchor link. It returns the HTML and the headings.
func Render(source string) (string, []Subtitle) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(source), &buf); err != nil {
		// Rendering to a buffer doesn't fail
		panic(err)
	}
	nodes := parseFragment(policy.SanitizeBytes(buf.Bytes()))
	for i, n := range nodes {
		if alert := makeAlert(n); alert != nil {
			nodes[i] = alert
		}
	}
	subtitles := []Subtitle{}
	hashes := map[string]bool{}
	var inputs []*html.Node
	for _, n := range nodes {
		walk(n, func(n *html.Node) {
			if n.Type == html.ElementNode && n.DataAtom == atom.A && !hasClass(n, "heading-anchor") {
				setAttr(n, "rel", "noopener noreferrer")
			}
			if n.Type == html.ElementNode && n.DataAtom == atom.Input {
				inputs = append(inputs, n)
			}
		})
	}
	// Only read-only checkboxes are kept; an input in raw HTML that doesn't
	// say it's a checkbox would be a text box
	for _, n := range inputs {
		if getAttr(n, "type") != "checkbox" {
			if n.Parent != nil {
				n.Parent.RemoveChild(n)
			} else {
				nodes = slices.DeleteFunc(nodes, func(m *html.Node) bool { return m == n })
			}
			continue
		}
		setAttr(n, "disabled", "")
	}
	for _, n := range nodes {
		walk(n, func(n *html.Node) {
			if n.Type != html.ElementNode {
				return
			}
			switch n.DataAtom {
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				text := nodeText(n, "", false)
				if text == "" {
					return
				}
				slug := getAttr(n, "id")
				if slug == "" {
					slug = Slugify(text)
				}
				if slug == "" {
					return
				}
				hash := "section-" + slug
				for count := 1; hashes[hash]; count++ {
					hash = "section-" + slug + "-" + strconv.Itoa(count)
				}
				hashes[hash] = true
				setAttr(n, "id", hash)
				anchor := &html.Node{
					Type: html.ElementNode, Data: "a", DataAtom: atom.A,
					Attr: []html.Attribute{{Key: "class", Val: "heading-anchor"}, {Key: "href", Val: "#" + hash}},
				}
				anchor.AppendChild(&html.Node{Type: html.TextNode, Data: "#"})
				n.AppendChild(anchor)
				subtitles = append(subtitles, Subtitle{Title: text, Hash: hash})
			}
		})
	}
	return renderNodes(nodes), subtitles
}

// Slugify converts text to a URL-friendly slug of at most 50 characters.
func Slugify(text string) string {
	text = strings.ToLower(strings.TrimFunc(text, unicode.IsSpace))
	// Remove the characters other than word characters and whitespace,
	// then replace each run of whitespace with a hyphen
	var runes []rune
	space := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			if !space {
				runes = append(runes, '-')
			}
			space = true
		} else if isWordChar(r) {
			runes = append(runes, r)
			space = false
		}
	}
	if len(runes) > 50 {
		runes = runes[:50]
	}
	return string(runes)
}

// isWordChar reports whether the character matches \w in Python's regular expressions.
func isWordChar(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// Summarize gets a plain-text summary of HTML content for the meta description,
// of at most length characters, ending with an ellipsis if shortened.
func Summarize(content string, length int) string {
	nodes := parseFragment([]byte(content))
	var texts []string
	for _, n := range nodes {
		collectText(n, &texts, true)
	}
	text := strings.Join(strings.Fields(strings.Join(texts, " ")), " ")
	runes := []rune(text)
	if len(runes) <= length {
		return text
	}
	cut := string(runes[:length])
	if i := strings.LastIndex(cut, " "); i >= 0 {
		cut = cut[:i]
	}
	return cut + "…"
}

// IndexText gets the text of HTML content for the search index, with each
// piece of text on its own line.
func IndexText(content string) string {
	nodes := parseFragment([]byte(content))
	var texts []string
	for _, n := range nodes {
		collectText(n, &texts, false)
	}
	var lines []string
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			lines = append(lines, t)
		}
	}
	return strings.Join(lines, "\n")
}

func parseFragment(content []byte) []*html.Node {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(bytes.NewReader(content), body)
	if err != nil {
		// Parsing from memory doesn't fail
		panic(err)
	}
	return nodes
}

func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; {
		// The function may append children
		next := c.NextSibling
		walk(c, fn)
		c = next
	}
}

// collectText gets the text in the node, optionally leaving out heading
// anchors and alert titles.
func collectText(n *html.Node, texts *[]string, skipAnchors bool) {
	switch n.Type {
	case html.TextNode:
		*texts = append(*texts, n.Data)
	case html.ElementNode, html.DocumentNode:
		if skipAnchors && (n.DataAtom == atom.A && hasClass(n, "heading-anchor") ||
			hasClass(n, "markdown-alert-title")) {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectText(c, texts, skipAnchors)
		}
	}
}

func nodeText(n *html.Node, sep string, skipAnchors bool) string {
	var texts []string
	collectText(n, &texts, skipAnchors)
	return strings.Join(texts, sep)
}

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(getAttr(n, "class")), class)
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

// renderNodes serializes HTML nodes.
func renderNodes(nodes []*html.Node) string {
	var b strings.Builder
	for _, n := range nodes {
		// Writing to a strings.Builder doesn't fail
		_ = html.Render(&b, n)
	}
	return b.String()
}
