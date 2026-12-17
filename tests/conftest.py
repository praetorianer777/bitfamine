import sqlite3
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from bitfamine import db
from bitfamine.config import Settings
from bitfamine.web.app import create_app


@pytest.fixture
def settings(tmp_path: Path) -> Settings:
    return Settings(
        db_path=tmp_path / "test.sqlite3",
        base_url="http://testserver",
        secure_cookies=False,
        scheduler_enabled=False,
    )


@pytest.fixture
def conn(settings: Settings) -> sqlite3.Connection:
    connection = db.connect(settings.db_path)
    db.migrate(connection)
    yield connection
    connection.close()


@pytest.fixture
def client(settings: Settings, conn: sqlite3.Connection) -> TestClient:
    with TestClient(create_app(settings)) as test_client:
        yield test_client
