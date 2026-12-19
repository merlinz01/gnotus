package markdown

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// testdata/python.json has the output of the Python version of Gnotus for
// Markdown covering its features and edge cases.
func TestRenderMatchesPython(t *testing.T) {
	data, err := os.ReadFile("testdata/python.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Markdown  string
		HTML      string
		Subtitles []Subtitle
		Summary   string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		html, subtitles := Render(c.Markdown)
		// Unlike the Python version's, table cells keep their alignment, and
		// task lists have checkboxes
		if normalizeHTML(withoutTaskCheckboxes(withoutCellAlignment(html))) != normalizeHTML(c.HTML) {
			t.Errorf("Render(%q):\n got: %s\nwant: %s", c.Markdown, html, c.HTML)
		}
		if c.Subtitles == nil {
			c.Subtitles = []Subtitle{}
		}
		if !reflect.DeepEqual(subtitles, c.Subtitles) {
			t.Errorf("Render(%q) subtitles:\n got: %v\nwant: %v", c.Markdown, subtitles, c.Subtitles)
		}
		if got := Summarize(html, 160); got != c.Summary {
			t.Errorf("Summarize(%q):\n got: %q\nwant: %q", c.Markdown, got, c.Summary)
		}
	}
}

var cellAlignment = regexp.MustCompile(`(<t[hd]) align="(left|center|right)"`)

func withoutCellAlignment(html string) string { return cellAlignment.ReplaceAllString(html, "$1") }

var taskCheckboxes = strings.NewReplacer(`<input disabled="" type="checkbox"/> `, "[ ] ",
	`<input checked="" disabled="" type="checkbox"/> `, "[x] ")

func withoutTaskCheckboxes(html string) string { return taskCheckboxes.Replace(html) }

var spaceBetweenTags = regexp.MustCompile(`>\s+<`)

// normalizeHTML reserializes HTML with sorted attributes and collapsed
// whitespace, so that equivalent HTML compares equal.
func normalizeHTML(s string) string {
	nodes := parseFragment([]byte(s))
	for _, n := range nodes {
		walk(n, func(n *html.Node) {
			for i := 1; i < len(n.Attr); i++ {
				for j := i; j > 0 && n.Attr[j].Key < n.Attr[j-1].Key; j-- {
					n.Attr[j], n.Attr[j-1] = n.Attr[j-1], n.Attr[j]
				}
			}
		})
	}
	out := strings.Join(strings.Fields(renderNodes(nodes)), " ")
	return spaceBetweenTags.ReplaceAllString(out, "><")
}

func TestRenderDifferences(t *testing.T) {
	// Unlike the Python version, bare domains aren't links, since names of
	// files like main.py would become links too
	html, _ := Render("Run main.py, see example.org or www.example.org.")
	if strings.Contains(html, `href="http://main.py"`) || strings.Contains(html, `href="http://example.org"`) {
		t.Errorf("bare domain was linked: %s", html)
	}
	if !strings.Contains(html, `<a href="http://www.example.org" rel="noopener noreferrer">`) {
		t.Errorf("www link missing: %s", html)
	}
	// Unsafe links lose their URL
	html, _ = Render("[js](javascript:alert(1))")
	if strings.Contains(html, "javascript") {
		t.Errorf("unsafe link kept: %s", html)
	}
}

func TestImageSize(t *testing.T) {
	cases := map[string]string{
		"![diagram|300](a.png)":           `<p><img src="a.png" alt="diagram" width="300"/></p>`,
		"![a *b* | small](a.png)":         `<p><img src="a.png" alt="a b" class="img-small"/></p>`,
		"![|large](a.png \"t\")":          `<p><img src="a.png" alt="" class="img-large" title="t"/></p>`,
		"![diagram|0](a.png)":             `<p><img src="a.png" alt="diagram|0"/></p>`,
		"![diagram|300px](a.png)":         `<p><img src="a.png" alt="diagram|300px"/></p>`,
		"![diagram\\|300](a.png)":         `<p><img src="a.png" alt="diagram|300"/></p>`,
		"<img src=a.png class=img-small>": `<img src="a.png" class="img-small"/>`,
		"<img src=a.png class=other>":     `<img src="a.png"/>`,
	}
	for source, want := range cases {
		html, _ := Render(source)
		if normalizeHTML(html) != normalizeHTML(want) {
			t.Errorf("Render(%q):\n got: %s\nwant: %s", source, html, want)
		}
	}
}

func TestTableAlignment(t *testing.T) {
	html, _ := Render("| a | b | c | d |\n| :- | :-: | -: | - |\n| 1 | 2 | 3 | 4 |")
	for _, want := range []string{
		`<th align="left">a</th>`, `<th align="center">b</th>`, `<th align="right">c</th>`, `<th>d</th>`,
		`<td align="left">1</td>`, `<td align="center">2</td>`, `<td align="right">3</td>`, `<td>4</td>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("no %s in %s", want, html)
		}
	}
}

func TestTaskList(t *testing.T) {
	cases := map[string]string{
		"- [ ] todo\n- [x] done\n- not a task": `<ul><li><input disabled="" type="checkbox"/> todo</li>` +
			`<li><input checked="" disabled="" type="checkbox"/> done</li><li>not a task</li></ul>`,
		"- [ ] loose\n\n- [X] task": `<ul><li><p><input disabled="" type="checkbox"/> loose</p></li>` +
			`<li><p><input checked="" disabled="" type="checkbox"/> task</p></li></ul>`,
		// Raw HTML checkboxes can't be ticked either, and other inputs are removed
		`<p><input type="checkbox" checked> a <input> b <input type="text" checked> c</p>`: `<p>` +
			`<input checked="" disabled="" type="checkbox"/> a  b  c</p>`,
		`<input checked>`: ``,
	}
	for source, want := range cases {
		html, _ := Render(source)
		if normalizeHTML(html) != normalizeHTML(want) {
			t.Errorf("Render(%q):\n got: %s\nwant: %s", source, html, want)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Hello World":                   "hello-world",
		"  Hello,   World!  ":           "hello-world",
		"a ! b":                         "a-b",
		"trail !":                       "trail-",
		"! lead":                        "-lead",
		"Ünïcödé Tïtle_x 123":           "ünïcödé-tïtle_x-123",
		"!!!":                           "",
		strings.Repeat("abcdefghij", 6): strings.Repeat("abcdefghij", 5),
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSummarize(t *testing.T) {
	html := `<h1 id="x">Title<a class="heading-anchor" href="#x">#</a></h1><p>Some   text</p>`
	if got := Summarize(html, 160); got != "Title Some text" {
		t.Errorf("got %q", got)
	}
	long := "<p>" + strings.Repeat("word ", 50) + "</p>"
	got := Summarize(long, 22)
	if got != "word word word word…" {
		t.Errorf("got %q", got)
	}
}

func TestIndexText(t *testing.T) {
	got := IndexText("<h1>Title<a class=\"heading-anchor\">#</a></h1>\n<p>A &amp; <b>B</b></p>")
	if want := "Title\n#\nA &\nB"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
