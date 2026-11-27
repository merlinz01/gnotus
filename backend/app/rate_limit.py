import math
import time
from collections import deque

from starlette.responses import JSONResponse
from starlette.types import ASGIApp, Receive, Scope, Send

from .settings import settings

# Paths exempt from rate limiting
EXEMPT_PATHS = {
    "/api/auth/logout",
    # Sent while typing in the editor, which only editors can do
    "/api/docs/preview",
}


def is_rate_limited(scope: Scope) -> bool:
    """
    Whether the request counts against the rate limit:
    API requests other than GET that aren't exempt.
    """
    path: str = scope["path"]
    return (
        scope["method"] != "GET"
        and path.startswith("/api/")
        and path not in EXEMPT_PATHS
    )


class RateLimiter:
    """
    Sliding-window request counts per client, kept in memory.
    The counts aren't shared between processes, so run a single worker.
    """

    def __init__(self) -> None:
        self.hits: dict[str, deque[float]] = {}
        self.last_prune = time.monotonic()

    def hit(self, key: str) -> int | None:
        """
        Count a request from the client, returning None if it's allowed,
        or the number of seconds until it would be if it's over the limit.
        """
        limit = settings.rate_limit_requests
        window = settings.rate_limit_window
        now = time.monotonic()
        cutoff = now - window
        if now - self.last_prune > window:
            self.prune(cutoff)
        hits = self.hits.setdefault(key, deque())
        while hits and hits[0] <= cutoff:
            hits.popleft()
        if len(hits) >= limit:
            # Retry once enough of the counted requests have left the window
            oldest = hits[len(hits) - limit]
            return max(1, math.ceil(oldest + window - now))
        hits.append(now)
        return None

    def prune(self, cutoff: float) -> None:
        """
        Forget clients with no requests in the window.
        """
        self.hits = {k: v for k, v in self.hits.items() if v and v[-1] > cutoff}
        self.last_prune = time.monotonic()

    def reset(self) -> None:
        self.hits.clear()


rate_limiter = RateLimiter()


class RateLimitMiddleware:
    """
    Limits each client IP address to a number of rate-limited requests
    within a sliding window, responding with 429 Too Many Requests beyond that.
    """

    def __init__(self, app: ASGIApp) -> None:
        self.app = app

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if (
            scope["type"] == "http"
            and settings.rate_limit_requests > 0
            and is_rate_limited(scope)
        ):
            client = scope.get("client")
            retry_after = rate_limiter.hit(client[0] if client else "unknown")
            if retry_after is not None:
                response = JSONResponse(
                    {"detail": "Too many requests"},
                    status_code=429,
                    headers={"Retry-After": str(retry_after)},
                )
                await response(scope, receive, send)
                return
        await self.app(scope, receive, send)
