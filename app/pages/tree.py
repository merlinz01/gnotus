from dataclasses import dataclass, field
from typing import Any

from ..models.doc import Doc
from ..models.user import User


@dataclass
class DocNode:
    """
    A document in the document tree, without its content.
    """

    id: int
    parent_id: int | None
    title: str
    urlpath: str
    public: bool
    children: list["DocNode"] = field(default_factory=list)


@dataclass
class DocTree:
    """
    The documents a user may see arranged as a tree, loaded with a single query.
    Trees are cached and shared between requests, so they mustn't be changed.
    """

    nodes: dict[int, DocNode]
    home: DocNode | None
    # The rendered sidebar outline, cached with the tree
    rendered_outline: Any = None

    def parents(self, parent_id: int | None) -> list[DocNode]:
        """
        Get the parents of a document from its parent's ID, starting with the home page.
        For anonymous users, this stops below the closest private parent.
        """
        parents = []
        while parent_id is not None and parent_id in self.nodes:
            parent = self.nodes[parent_id]
            parents.append(parent)
            parent_id = parent.parent_id
        parents.reverse()
        return parents

    def descendant_ids(self, node: DocNode) -> set[int]:
        ids = set()
        stack = list(node.children)
        while stack:
            child = stack.pop()
            ids.add(child.id)
            stack.extend(child.children)
        return ids

    def flatten(
        self, exclude: frozenset[int] | set[int] = frozenset()
    ) -> list[tuple[DocNode, int]]:
        """
        Get all documents depth-first from the home page, with their depth,
        leaving out the excluded documents and their descendants.
        """
        result: list[tuple[DocNode, int]] = []

        def visit(node: DocNode, depth: int) -> None:
            if node.id in exclude:
                return
            result.append((node, depth))
            for child in node.children:
                visit(child, depth + 1)

        if self.home is not None:
            visit(self.home, 0)
        return result


# The cached trees for anonymous users (True) and logged-in users (False),
# with the generation they were loaded in
_cache: dict[bool, tuple[int, DocTree]] = {}
_generation = 0


def invalidate_doc_trees() -> None:
    """
    Forget the cached trees, so they're loaded again with the current documents.
    Call it whenever a document's place in the tree, title, URL or visibility
    changes. This only clears this process's cache, so the app must run in a
    single process.
    """
    global _generation
    _generation += 1
    _cache.clear()


async def load_doc_tree(user: User | None) -> DocTree:
    """
    Get the documents the user may see. Anonymous users only get public
    documents, so private ones and their titles can't end up in their pages.
    Public documents under a private one are loaded, but aren't reachable
    from the home page, so they're left out of the outline.
    """
    public_only = user is None
    cached = _cache.get(public_only)
    if cached is not None and cached[0] == _generation:
        return cached[1]
    generation = _generation
    tree = await _load_doc_tree(public_only)
    # Documents may have changed while loading, making the tree outdated
    if generation == _generation:
        _cache[public_only] = (generation, tree)
    return tree


async def _load_doc_tree(public_only: bool) -> DocTree:
    query = Doc.all()
    if public_only:
        query = query.filter(public=True)
    rows = await query.order_by("order", "title").values(
        "id", "parent_id", "title", "urlpath", "public"
    )
    nodes = {row["id"]: DocNode(**row) for row in rows}
    home = None
    for node in nodes.values():
        if node.parent_id is None:
            if home is None:
                home = node
        elif node.parent_id in nodes:
            nodes[node.parent_id].children.append(node)
    return DocTree(nodes=nodes, home=home)
