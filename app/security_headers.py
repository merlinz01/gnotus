from starlette.datastructures import MutableHeaders, QueryParams
from starlette.types import ASGIApp, Message, Receive, Scope, Send

from .pages.rendering import EMBED_PARAM
from .settings import settings


def content_security_policy(frame_ancestors: str) -> str:
    # Same-origin scripts, styles, images, fonts and connections only.
    # Inline styles are allowed for the configurable site colors,
    # and data URIs for images.
    return (
        "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "
        "img-src 'self' data:; connect-src 'self'; font-src 'self'; "
        f"object-src 'none'; frame-ancestors {frame_ancestors}; base-uri 'self'; "
        "form-action 'self';"
    )


SECURITY_HEADERS = {
    # Only allow HTTPS for one year and allow preloading into browsers' HSTS lists.
    "Strict-Transport-Security": "max-age=31536000; preload",
    "Content-Security-Policy": content_security_policy("'none'"),
    "Referrer-Policy": "no-referrer-when-downgrade",
    "X-Content-Type-Options": "nosniff",
    "X-Frame-Options": "DENY",
    "X-Permitted-Cross-Domain-Policies": "none",
    "X-Download-Options": "noopen",
    "X-XSS-Protection": "1; mode=block",
}


def is_embeddable(path: str, query_string: bytes) -> bool:
    """
    Whether the request is for a page that may be embedded in other sites:
    the ?embed=1 versions of the document pages, which have no actions,
    but not the app's other pages or shared links, so they can't be used for clickjacking.
    """
    if QueryParams(query_string).get(EMBED_PARAM) != "1":
        return False
    return not path.startswith(("/_", "/api/")) and path != "/api"


def security_headers(path: str, query_string: bytes = b"") -> dict[str, str]:
    """
    Get the security headers for a response to the request.
    """
    if not settings.frame_ancestors or not is_embeddable(path, query_string):
        return SECURITY_HEADERS
    headers = {
        **SECURITY_HEADERS,
        "Content-Security-Policy": content_security_policy(
            " ".join(["'self'", *settings.frame_ancestors])
        ),
    }
    # It can only allow the same origin, and the CSP takes precedence anyway
    del headers["X-Frame-Options"]
    return headers


class SecurityHeadersMiddleware:
    """
    Adds security headers to every HTTP response,
    unless the route has already set them.
    """

    def __init__(self, app: ASGIApp) -> None:
        self.app = app

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return

        async def send_with_headers(message: Message) -> None:
            if message["type"] == "http.response.start":
                headers = MutableHeaders(scope=message)
                for name, value in security_headers(
                    scope["path"], scope["query_string"]
                ).items():
                    headers.setdefault(name, value)
            await send(message)

        await self.app(scope, receive, send_with_headers)
