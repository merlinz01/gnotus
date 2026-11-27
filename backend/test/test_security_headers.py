from utils import TestClient

from app.security_headers import SECURITY_HEADERS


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
