import pytest
from pydantic import ValidationError
from utils import TestClient

from app.models.doc import Doc
from app.models.sharelink import ShareableLink
from app.security_headers import SECURITY_HEADERS
from app.settings import Settings, settings


def test_security_headers_on_static_file(api_client: TestClient):
    response = api_client.get("/_static/app.js")
    assert response.status_code == 200
    for name, value in SECURITY_HEADERS.items():
        assert response.headers[name] == value


def test_security_headers_on_api_error(api_client: TestClient):
    response = api_client.get("/api/does-not-exist")
    assert response.status_code == 404
    for name, value in SECURITY_HEADERS.items():
        assert response.headers[name] == value


@pytest.fixture
async def guide() -> Doc:
    home = await Doc.create(
        title="Home", slug="", urlpath="/", public=True, markdown="", html=""
    )
    return await Doc.create(
        parent_id=home.id,
        title="Guide",
        slug="guide",
        urlpath="/guide",
        public=True,
        markdown="",
        html="",
    )


async def test_frame_ancestors(
    api_client: TestClient, guide: Doc, monkeypatch: pytest.MonkeyPatch
):
    monkeypatch.setattr(settings, "frame_ancestors", ["https://example.com"])
    for path in ["/?embed=1", "/guide?embed=1", "/missing?embed=1"]:
        response = api_client.get(path)
        csp = response.headers["Content-Security-Policy"]
        assert "frame-ancestors 'self' https://example.com;" in csp, path
        assert "X-Frame-Options" not in response.headers, path
    # The full pages, shared links and the app's other pages still can't be framed
    await ShareableLink.create(token="abc", doc=guide)
    for path in [
        "/",
        "/guide",
        "/guide?embed=0",
        "/_share/abc?embed=1",
        "/_login?embed=1",
        "/_admin?embed=1",
        "/_new?embed=1",
        "/_static/app.js?embed=1",
        "/api/config?embed=1",
    ]:
        response = api_client.get(path, follow_redirects=False)
        assert response.headers["X-Frame-Options"] == "DENY", path
        assert "frame-ancestors 'none'" in response.headers["Content-Security-Policy"]


def test_frame_ancestors_default(api_client: TestClient, guide: Doc):
    response = api_client.get("/guide?embed=1")
    assert response.headers["X-Frame-Options"] == "DENY"
    assert "frame-ancestors 'none'" in response.headers["Content-Security-Policy"]


@pytest.mark.parametrize(
    "source", ["https://a.com; script-src *", "https://a.com https://b.com", "'self'"]
)
def test_frame_ancestors_validation(source: str):
    with pytest.raises(ValidationError):
        Settings(frame_ancestors=[source])
