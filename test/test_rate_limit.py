import time
from collections import deque

import pytest
from fastapi import status
from utils import TestClient

from app.rate_limit import rate_limiter
from app.settings import settings


@pytest.fixture(autouse=True)
def small_limit(monkeypatch: pytest.MonkeyPatch):
    monkeypatch.setattr(settings, "rate_limit_requests", 3)
    monkeypatch.setattr(settings, "rate_limit_window", 60)


def test_rate_limit_blocks_excess_requests(api_client: TestClient):
    for _ in range(3):
        response = api_client.post("/api/auth/login", json={})
        assert response.status_code != status.HTTP_429_TOO_MANY_REQUESTS
    response = api_client.post("/api/auth/login", json={})
    assert response.status_code == status.HTTP_429_TOO_MANY_REQUESTS
    assert 1 <= int(response.headers["Retry-After"]) <= 60
    assert response.headers["X-Frame-Options"] == "DENY"


def test_rate_limit_ignores_get_and_exempt_paths(api_client: TestClient):
    for _ in range(5):
        api_client.get("/api/config")
        api_client.post("/api/auth/logout")
        api_client.post("/api/docs/preview", json={"markdown": ""})
    response = api_client.post("/api/auth/login", json={})
    assert response.status_code != status.HTTP_429_TOO_MANY_REQUESTS


def test_rate_limit_window_expires(api_client: TestClient):
    for _ in range(3):
        api_client.post("/api/auth/login", json={})
    # Move the counted requests out of the window
    for hits in rate_limiter.hits.values():
        for i in range(len(hits)):
            hits[i] -= 61
    response = api_client.post("/api/auth/login", json={})
    assert response.status_code != status.HTTP_429_TOO_MANY_REQUESTS
    assert sum(len(hits) for hits in rate_limiter.hits.values()) == 1


def test_rate_limit_forgets_idle_clients():
    # Relative to now, since the monotonic clock may start near zero
    long_ago = time.monotonic() - 120
    rate_limiter.hits["192.0.2.1"] = deque([long_ago])
    rate_limiter.last_prune = long_ago
    assert rate_limiter.hit("192.0.2.2") is None
    assert list(rate_limiter.hits) == ["192.0.2.2"]


def test_rate_limit_disabled(api_client: TestClient, monkeypatch: pytest.MonkeyPatch):
    monkeypatch.setattr(settings, "rate_limit_requests", 0)
    for _ in range(5):
        response = api_client.post("/api/auth/login", json={})
        assert response.status_code != status.HTTP_429_TOO_MANY_REQUESTS
