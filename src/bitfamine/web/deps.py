import sqlite3
from collections.abc import Iterator
from datetime import UTC, datetime
from pathlib import Path
from typing import Annotated

from fastapi import Depends, HTTPException, Request
from fastapi.templating import Jinja2Templates

from bitfamine import auth, db
from bitfamine.config import Settings
from bitfamine.web import formatting

SESSION_COOKIE = "bf_session"
_PACKAGE_DIR = Path(__file__).resolve().parent.parent

templates = Jinja2Templates(directory=_PACKAGE_DIR / "templates")
templates.env.filters["utc"] = lambda ts: (
    datetime.fromtimestamp(ts, UTC).strftime("%Y-%m-%d %H:%M UTC") if ts else ""
)
templates.env.filters["credits"] = formatting.credits
templates.env.filters["item"] = formatting.item_label
templates.env.filters["label"] = formatting.label
templates.env.filters["duration"] = formatting.duration


class LoginRequired(Exception):
    pass


def get_settings(request: Request) -> Settings:
    return request.app.state.settings


def get_conn(settings: Annotated[Settings, Depends(get_settings)]) -> Iterator[sqlite3.Connection]:
    conn = db.connect(settings.db_path)
    try:
        yield conn
    finally:
        conn.close()


Conn = Annotated[sqlite3.Connection, Depends(get_conn)]


def current_account(request: Request, conn: Conn) -> auth.Account | None:
    token = request.cookies.get(SESSION_COOKIE)
    if not token:
        return None
    return auth.account_for_session(conn, token)


MaybeAccount = Annotated[auth.Account | None, Depends(current_account)]


def require_account(account: MaybeAccount) -> auth.Account:
    if account is None:
        raise LoginRequired()
    return account


RequiredAccount = Annotated[auth.Account, Depends(require_account)]


def require_admin(account: RequiredAccount) -> auth.Account:
    if not account.is_admin:
        raise HTTPException(status_code=403)
    return account


AdminAccount = Annotated[auth.Account, Depends(require_admin)]
