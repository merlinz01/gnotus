import pytest
from fastapi import status
from utils import TestClient

from app.models.doc import Doc
from app.models.user import User


async def test_csrf_protected_endpoint(api_client: TestClient, user_admin: User):
    """
    Test that a CSRF-protected endpoint returns 200 OK when accessed with a valid CSRF token.
    """
    api_client.set_session_user(user_admin)
    home = await Doc.create(
        title="Home",
        slug="",
        urlpath="/",
        public=True,
        markdown="",
        html="",
    )
    response = api_client.post(
        "/api/docs",
        json={
            "title": "Test Document",
            "slug": "test-document",
            "parent_id": home.id,
        },
    )
    assert response.status_code == status.HTTP_201_CREATED, response.text


async def test_csrf_protected_endpoint_invalid_token(
    api_client: TestClient, user_admin: User
):
    """
    Test that a CSRF-protected endpoint returns 403 Forbidden when accessed with an invalid CSRF token.
    """
    api_client.set_session_user(user_admin)
    api_client.headers["x-csrftoken"] = "invalid_token"
    response = api_client.post(
        "/api/docs",
        json={
            "title": "Test Document",
            "content": "This is a test.",
            "slug": "test-document",
        },
    )
    assert response.status_code == status.HTTP_403_FORBIDDEN
    assert response.json() == {"detail": "CSRF token is missing or invalid"}


def test_csrf_cookie_set_on_pages_and_api(api_client: TestClient):
    """
    Test that pages and API responses set the CSRF cookie when the request has none.
    """
    for path in ["/_login", "/api/auth/user"]:
        api_client.cookies.clear()
        response = api_client.get(path)
        assert "csrftoken=" in response.headers.get("set-cookie", ""), path


@pytest.mark.parametrize(
    "path, headers",
    [
        ("/_static/app.js", {"sec-fetch-dest": "script"}),
        ("/_static/gnotus.css", {"sec-fetch-dest": "style"}),
        ("/api/icon", {"sec-fetch-dest": "image"}),
        ("/?embed=1", {}),
    ],
)
def test_csrf_cookie_not_set(api_client: TestClient, path: str, headers: dict):
    """
    Test that subresources and embedded pages don't set the CSRF cookie,
    which browsers reject in embedded pages.
    """
    api_client.cookies.clear()
    response = api_client.get(path, headers=headers)
    assert response.status_code in (200, 404), response.text
    assert "csrftoken=" not in response.headers.get("set-cookie", "")
