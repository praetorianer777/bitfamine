import asyncio
import sqlite3
from collections.abc import AsyncIterator, Iterator
from contextlib import asynccontextmanager, suppress
from datetime import UTC, datetime
from pathlib import Path
from typing import Annotated

from fastapi import Depends, FastAPI, Form, HTTPException, Request
from fastapi.responses import HTMLResponse, RedirectResponse, Response
from fastapi.staticfiles import StaticFiles
from fastapi.templating import Jinja2Templates

from bitfamine import auth, db, scheduler
from bitfamine.config import Settings

SESSION_COOKIE = "bf_session"
_PACKAGE_DIR = Path(__file__).resolve().parent.parent

templates = Jinja2Templates(directory=_PACKAGE_DIR / "templates")
templates.env.filters["utc"] = lambda ts: (
    datetime.fromtimestamp(ts, UTC).strftime("%Y-%m-%d %H:%M UTC") if ts else ""
)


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


def _start_session(
    response: Response, conn: sqlite3.Connection, settings: Settings, account: auth.Account
) -> None:
    token = auth.create_session(conn, account.id, days_valid=settings.session_days)
    response.set_cookie(
        SESSION_COOKIE,
        token,
        max_age=settings.session_days * 86400,
        httponly=True,
        secure=settings.secure_cookies,
        samesite="lax",
    )


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or Settings.from_env()

    @asynccontextmanager
    async def lifespan(app: FastAPI) -> AsyncIterator[None]:
        conn = db.connect(settings.db_path)
        try:
            db.migrate(conn)
            auth.purge_expired(conn)
        finally:
            conn.close()
        ticker = None
        if settings.scheduler_enabled:
            ticker = asyncio.create_task(
                scheduler.run_forever(settings.db_path, settings.scheduler_interval_seconds)
            )
        yield
        if ticker is not None:
            ticker.cancel()
            with suppress(asyncio.CancelledError):
                await ticker

    app = FastAPI(title="Bit Famine", lifespan=lifespan, docs_url=None, redoc_url=None)
    app.state.settings = settings
    app.mount("/static", StaticFiles(directory=_PACKAGE_DIR / "static"), name="static")

    @app.exception_handler(LoginRequired)
    async def redirect_to_login(request: Request, exc: LoginRequired) -> Response:
        return RedirectResponse("/login", status_code=303)

    @app.get("/healthz")
    def healthz(conn: Conn) -> dict[str, str]:
        conn.execute("SELECT 1")
        return {"status": "ok"}

    @app.get("/", response_class=HTMLResponse)
    def home(request: Request, account: RequiredAccount) -> Response:
        return templates.TemplateResponse(request, "home.html", {"account": account})

    @app.get("/login", response_class=HTMLResponse)
    def login_form(request: Request, account: MaybeAccount) -> Response:
        if account is not None:
            return RedirectResponse("/", status_code=303)
        return templates.TemplateResponse(request, "login.html", {})

    @app.post("/login", response_class=HTMLResponse)
    def login(
        request: Request,
        conn: Conn,
        settings: Annotated[Settings, Depends(get_settings)],
        login: Annotated[str, Form(max_length=64)],
        password: Annotated[str, Form(max_length=auth.PASSWORD_MAX_LENGTH)],
    ) -> Response:
        account = auth.authenticate(conn, login.strip(), password)
        if account is None:
            return templates.TemplateResponse(
                request,
                "login.html",
                {"error": "Wrong login or password.", "login": login},
                status_code=401,
            )
        response = RedirectResponse("/", status_code=303)
        _start_session(response, conn, settings, account)
        return response

    @app.post("/logout")
    def logout(request: Request, conn: Conn) -> Response:
        token = request.cookies.get(SESSION_COOKIE)
        if token:
            auth.delete_session(conn, token)
        response = RedirectResponse("/login", status_code=303)
        response.delete_cookie(SESSION_COOKIE)
        return response

    @app.get("/invite/{token}", response_class=HTMLResponse)
    def invite_form(request: Request, token: str, conn: Conn) -> Response:
        if not auth.invite_is_open(conn, token):
            return templates.TemplateResponse(request, "invite_invalid.html", {}, status_code=404)
        return templates.TemplateResponse(request, "register.html", {"token": token})

    @app.post("/invite/{token}", response_class=HTMLResponse)
    def redeem_invite(
        request: Request,
        token: str,
        conn: Conn,
        settings: Annotated[Settings, Depends(get_settings)],
        login: Annotated[str, Form(max_length=64)],
        password: Annotated[str, Form(max_length=auth.PASSWORD_MAX_LENGTH)],
        password_repeat: Annotated[str, Form(max_length=auth.PASSWORD_MAX_LENGTH)],
    ) -> Response:
        login = login.strip()
        try:
            if password != password_repeat:
                raise auth.AuthError("The passwords do not match.")
            account = auth.redeem_invite(conn, token, login, password)
        except auth.AuthError as exc:
            return templates.TemplateResponse(
                request,
                "register.html",
                {"token": token, "error": str(exc), "login": login},
                status_code=400,
            )
        response = RedirectResponse("/", status_code=303)
        _start_session(response, conn, settings, account)
        return response

    @app.get("/admin/invites", response_class=HTMLResponse)
    def admin_invites(request: Request, account: AdminAccount, conn: Conn) -> Response:
        return _render_invites(request, conn, account, new_link=None)

    @app.post("/admin/invites", response_class=HTMLResponse)
    def admin_create_invite(
        request: Request,
        account: AdminAccount,
        conn: Conn,
        settings: Annotated[Settings, Depends(get_settings)],
        note: Annotated[str, Form(max_length=100)] = "",
    ) -> Response:
        token = auth.create_invite(conn, note=note.strip(), created_by=account.id)
        return _render_invites(
            request, conn, account, new_link=f"{settings.base_url}/invite/{token}"
        )

    return app


def _render_invites(
    request: Request, conn: sqlite3.Connection, account: auth.Account, new_link: str | None
) -> Response:
    invites = conn.execute(
        "SELECT invite.note, invite.created_at, invite.expires_at, invite.used_at,"
        " account.login AS used_by_login"
        " FROM invite LEFT JOIN account ON account.id = invite.used_by"
        " ORDER BY invite.created_at DESC LIMIT 50"
    ).fetchall()
    return templates.TemplateResponse(
        request,
        "admin_invites.html",
        {"account": account, "invites": invites, "new_link": new_link},
    )
