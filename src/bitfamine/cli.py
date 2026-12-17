import argparse
import sys

from bitfamine import auth, db
from bitfamine.config import Settings


def _cmd_migrate(settings: Settings, args: argparse.Namespace) -> int:
    conn = db.connect(settings.db_path)
    applied = db.migrate(conn)
    print(f"applied migrations: {applied}" if applied else "database is up to date")
    return 0


def _cmd_invite(settings: Settings, args: argparse.Namespace) -> int:
    conn = db.connect(settings.db_path)
    db.migrate(conn)
    token = auth.create_invite(conn, days_valid=args.days, grants_admin=args.admin, note=args.note)
    print(f"{settings.base_url}/invite/{token}")
    return 0


def _cmd_serve(settings: Settings, args: argparse.Namespace) -> int:
    import uvicorn

    uvicorn.run(
        "bitfamine.web.app:create_app",
        factory=True,
        host=args.host,
        port=args.port,
        proxy_headers=True,
    )
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="bitfamine")
    commands = parser.add_subparsers(dest="command", required=True)

    commands.add_parser("migrate", help="apply pending database migrations")

    invite = commands.add_parser("invite", help="create a single-use invite link")
    invite.add_argument("--admin", action="store_true", help="the new account becomes an admin")
    invite.add_argument("--days", type=int, default=7, help="days until the link expires")
    invite.add_argument("--note", default="", help="who the invite is for")

    serve = commands.add_parser("serve", help="run the web server")
    serve.add_argument("--host", default="127.0.0.1")
    serve.add_argument("--port", type=int, default=8000)

    args = parser.parse_args(argv)
    handlers = {"migrate": _cmd_migrate, "invite": _cmd_invite, "serve": _cmd_serve}
    return handlers[args.command](Settings.from_env(), args)


if __name__ == "__main__":
    sys.exit(main())
