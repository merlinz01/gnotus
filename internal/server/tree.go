package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"html/template"
	"strings"
	"sync"

	"github.com/merlinz01/gnotus/internal/store"
)

// docNode is a document in the document tree, without its content.
type docNode struct {
	ID       int64
	ParentID *int64
	Title    string
	URLPath  string
	Public   bool
	Children []*docNode
}

// docTree is the documents a user may see arranged as a tree, loaded with
// a single query. Trees are cached and shared between requests, so they
// mustn't be changed.
type docTree struct {
	nodes map[int64]*docNode
	// The nodes in their order
	ordered []*docNode
	home    *docNode

	// The rendered sidebar outline, cached with the tree
	outlineOnce sync.Once
	outline     *renderedOutline
}

// parents gets the parents of a document from its parent's ID, starting with
// the home page. For anonymous users, this stops below the closest private parent.
func (t *docTree) parents(parentID *int64) []*docNode {
	var parents []*docNode
	for parentID != nil {
		parent, ok := t.nodes[*parentID]
		if !ok {
			break
		}
		parents = append(parents, parent)
		parentID = parent.ParentID
	}
	for i, j := 0, len(parents)-1; i < j; i, j = i+1, j-1 {
		parents[i], parents[j] = parents[j], parents[i]
	}
	return parents
}

func (t *docTree) descendantIDs(node *docNode) map[int64]bool {
	ids := map[int64]bool{}
	stack := append([]*docNode{}, node.Children...)
	for len(stack) > 0 {
		child := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ids[child.ID] = true
		stack = append(stack, child.Children...)
	}
	return ids
}

type nodeDepth struct {
	Node  *docNode
	Depth int
}

// flatten gets all documents depth-first from the home page, with their
// depth, leaving out the excluded documents and their descendants.
func (t *docTree) flatten(exclude map[int64]bool) []nodeDepth {
	var result []nodeDepth
	var visit func(node *docNode, depth int)
	visit = func(node *docNode, depth int) {
		if exclude[node.ID] {
			return
		}
		result = append(result, nodeDepth{node, depth})
		for _, child := range node.Children {
			visit(child, depth+1)
		}
	}
	if t.home != nil {
		visit(t.home, 0)
	}
	return result
}

// treeCache keeps the trees for anonymous and logged-in users, with the
// generation they were loaded in.
type treeCache struct {
	mu         sync.Mutex
	generation int64
	trees      map[bool]*docTree
}

// invalidateDocTrees forgets the cached trees, so they're loaded again with
// the current documents. Call it whenever a document's place in the tree,
// title, URL or visibility changes. The cache is kept in memory, so the app
// must run in a single process.
func (s *Server) invalidateDocTrees() {
	s.trees.mu.Lock()
	defer s.trees.mu.Unlock()
	s.trees.generation++
	s.trees.trees = map[bool]*docTree{}
}

// loadDocTree gets the documents the user may see. Anonymous users only get
// public documents, so private ones and their titles can't end up in their
// pages. Public documents under a private one are loaded, but aren't
// reachable from the home page, so they're left out of the outline.
func (s *Server) loadDocTree(ctx context.Context, user *store.User) (*docTree, error) {
	publicOnly := user == nil
	s.trees.mu.Lock()
	tree, generation := s.trees.trees[publicOnly], s.trees.generation
	s.trees.mu.Unlock()
	if tree != nil {
		return tree, nil
	}
	rows, err := s.db.TreeRows(ctx, publicOnly)
	if err != nil {
		return nil, err
	}
	ordered := make([]*docNode, len(rows))
	tree = &docTree{nodes: map[int64]*docNode{}, ordered: ordered}
	for i, row := range rows {
		node := &docNode{ID: row.ID, ParentID: row.ParentID, Title: row.Title, URLPath: row.URLPath, Public: row.Public}
		tree.nodes[row.ID] = node
		ordered[i] = node
	}
	for _, node := range ordered {
		if node.ParentID == nil {
			if tree.home == nil {
				tree.home = node
			}
		} else if parent, ok := tree.nodes[*node.ParentID]; ok {
			parent.Children = append(parent.Children, node)
		}
	}
	s.trees.mu.Lock()
	// Documents may have changed while loading, making the tree outdated
	if s.trees.generation == generation {
		s.trees.trees[publicOnly] = tree
	}
	s.trees.mu.Unlock()
	return tree, nil
}

// renderedOutline is the sidebar outline's HTML in parts, with empty parts
// for the attributes that depend on the current page.
type renderedOutline struct {
	parts []string
	// Indexes of the parts to fill in for the current page
	openSlots   map[string]int
	activeSlots map[string]int
	digest      string
}

func (t *docTree) renderedOutline() *renderedOutline {
	t.outlineOnce.Do(func() {
		t.outline = renderOutline(t.home)
	})
	return t.outline
}

func renderOutline(home *docNode) *renderedOutline {
	o := &renderedOutline{openSlots: map[string]int{}, activeSlots: map[string]int{}}
	var b strings.Builder
	slot := func(slots map[string]int, urlpath string) {
		o.parts = append(o.parts, b.String(), "")
		slots[urlpath] = len(o.parts) - 1
		b.Reset()
	}
	link := func(node *docNode, leaf bool) {
		b.WriteString(`<a href="`)
		b.WriteString(html.EscapeString(node.URLPath))
		b.WriteString(`" class="sidebar-link`)
		if leaf {
			b.WriteString(" sidebar-link-leaf")
		}
		slot(o.activeSlots, node.URLPath)
		b.WriteString(`"><span>`)
		b.WriteString(html.EscapeString(node.Title))
		b.WriteString("</span></a>")
	}
	toggle, _ := icon("chevron-right", "sidebar-toggle-icon")
	var visit func(node *docNode)
	visit = func(node *docNode) {
		b.WriteString("<li>\n")
		if len(node.Children) > 0 {
			b.WriteString(`<details class="sidebar-node"`)
			slot(o.openSlots, node.URLPath)
			b.WriteString(">\n" + `<summary class="sidebar-item"><span class="sidebar-toggle" title="Toggle children">`)
			b.WriteString(string(toggle))
			b.WriteString("</span>")
			link(node, false)
			b.WriteString("</summary>\n" + `<ul class="menu sidebar-children">` + "\n")
			for _, child := range node.Children {
				visit(child)
			}
			b.WriteString("</ul>\n</details>\n")
		} else {
			b.WriteString(`<div class="sidebar-item">`)
			link(node, true)
			b.WriteString("</div>\n")
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("<li>\n" + `<div class="sidebar-item">`)
	link(home, true)
	b.WriteString("</div>\n</li>\n")
	for _, child := range home.Children {
		visit(child)
	}
	o.parts = append(o.parts, b.String())
	sum := sha256.Sum256([]byte(strings.Join(o.parts, "")))
	o.digest = hex.EncodeToString(sum[:])
	return o
}

// outlineHTML gets the sidebar outline's HTML for a page. Rendering it is
// slow for large outlines, so it's rendered once per tree and the page's
// parts filled in.
func (t *docTree) outlineHTML(currentPath string, openPaths []string) template.HTML {
	if t.home == nil {
		return ""
	}
	rendered := t.renderedOutline()
	parts := append([]string{}, rendered.parts...)
	for _, p := range openPaths {
		if i, ok := rendered.openSlots[p]; ok {
			parts[i] = " open"
		}
	}
	if i, ok := rendered.activeSlots[currentPath]; ok {
		parts[i] = " active"
	}
	return template.HTML(strings.Join(parts, ""))
}

// outlineVersion gets a version identifier for the sidebar, which changes
// whenever the outline or anything else the sidebar shows changes.
func (t *docTree) outlineVersion(user *store.User) string {
	var data [2]any
	if t.home != nil {
		data[0] = t.renderedOutline().digest
	}
	if user != nil {
		data[1] = []any{user.ID, user.Username, user.Role}
	}
	b, _ := json.Marshal(data)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// openPaths gets the URL paths of a page and its ancestors, which are expanded in the sidebar.
func openPaths(path string) []string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	paths := make([]string, len(segments))
	for i := range segments {
		paths[i] = "/" + strings.Join(segments[:i+1], "/")
	}
	return paths
}
