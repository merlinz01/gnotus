import hashlib
import json
import secrets
from dataclasses import dataclass

from markupsafe import Markup

from ..models.user import User
from .rendering import render_template
from .tree import DocTree

# Marks the slots in the rendered outline. It's random so titles can't contain it.
_SLOT = f"<!--slot-{secrets.token_hex(16)}-->"


@dataclass
class _RenderedOutline:
    parts: list[str]
    # Indexes of the parts to fill in for the current page
    open_slots: dict[str, int]
    active_slots: dict[str, int]
    digest: str


def _render(tree: DocTree) -> _RenderedOutline:
    slots: list[tuple[str, str]] = []

    def slot(kind: str, urlpath: str) -> Markup:
        slots.append((kind, urlpath))
        return Markup(_SLOT)

    html = render_template("sidebar_outline.html", {"outline": tree.home, "slot": slot})
    pieces = html.split(_SLOT)
    # Interleave the pieces with empty slots
    parts = [pieces[0]]
    open_slots: dict[str, int] = {}
    active_slots: dict[str, int] = {}
    for (kind, urlpath), piece in zip(slots, pieces[1:], strict=True):
        (open_slots if kind == "open" else active_slots)[urlpath] = len(parts)
        parts += ["", piece]
    digest = hashlib.sha256(html.encode("utf-8")).hexdigest()
    return _RenderedOutline(parts, open_slots, active_slots, digest)


def _rendered(tree: DocTree) -> _RenderedOutline:
    if tree.rendered_outline is None:
        tree.rendered_outline = _render(tree)
    return tree.rendered_outline


def outline_html(tree: DocTree, current_path: str, open_paths: set[str]) -> Markup:
    """
    Get the sidebar outline's HTML for a page. Rendering it is slow for large
    outlines, so it's rendered once per tree and the page's parts filled in.
    """
    if tree.home is None:
        return Markup("")
    rendered = _rendered(tree)
    parts = rendered.parts.copy()
    for path in open_paths:
        if (index := rendered.open_slots.get(path)) is not None:
            parts[index] = " open"
    if (index := rendered.active_slots.get(current_path)) is not None:
        parts[index] = " active"
    return Markup("".join(parts))


def outline_version(tree: DocTree, user: User | None) -> str:
    """
    Get a version identifier for the sidebar, which changes whenever
    the outline or anything else the sidebar shows changes.
    """
    data = [
        _rendered(tree).digest if tree.home else None,
        [user.id, user.username, user.role] if user else None,
    ]
    return hashlib.sha256(json.dumps(data).encode("utf-8")).hexdigest()[:16]
