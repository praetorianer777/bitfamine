import argparse
import logging
import sys

from bitfamine import auth, db, game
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


def _cmd_round(settings: Settings, args: argparse.Namespace) -> int:
    conn = db.connect(settings.db_path)
    db.migrate(conn)
    try:
        if args.round_command == "create":
            round_id = game.create_round(
                conn, args.name, tick_minutes=args.tick_minutes, days=args.days, seed=args.seed
            )
            print(f"created round {round_id}")
        elif args.round_command == "list":
            for r in game.list_rounds(conn):
                print(f"{r.id}\t{r.status}\ttick {r.current_tick}/{r.total_ticks}\t{r.name}")
        elif args.round_command == "start":
            game.start_round(conn, args.round_id)
        elif args.round_command == "pause":
            game.set_paused(conn, args.round_id, True)
        elif args.round_command == "resume":
            game.set_paused(conn, args.round_id, False)
        elif args.round_command == "tick":
            for _ in range(args.count):
                tick = game.run_tick(conn, args.round_id)
            print(f"round {args.round_id} is at tick {tick}")
    except game.GameError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    return 0


def _cmd_serve(settings: Settings, args: argparse.Namespace) -> int:
    import uvicorn

    logging.basicConfig(level=logging.INFO, format="%(levelname)s:     %(name)s: %(message)s")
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

    round_parser = commands.add_parser("round", help="manage game rounds")
    rounds = round_parser.add_subparsers(dest="round_command", required=True)
    create = rounds.add_parser("create", help="create a round that players can join")
    create.add_argument("name")
    create.add_argument("--tick-minutes", type=int, default=15)
    create.add_argument("--days", type=int, default=35)
    create.add_argument("--seed", default=None)
    rounds.add_parser("list", help="list all rounds")
    for name, text in (
        ("start", "start an open round"),
        ("pause", "pause a running round"),
        ("resume", "resume a paused round"),
    ):
        rounds.add_parser(name, help=text).add_argument("round_id", type=int)
    force = rounds.add_parser("tick", help="run ticks right now, ahead of the clock (testing)")
    force.add_argument("round_id", type=int)
    force.add_argument("--count", type=int, default=1)

    serve = commands.add_parser("serve", help="run the web server")
    serve.add_argument("--host", default="127.0.0.1")
    serve.add_argument("--port", type=int, default=8000)

    args = parser.parse_args(argv)
    handlers = {
        "migrate": _cmd_migrate,
        "invite": _cmd_invite,
        "round": _cmd_round,
        "serve": _cmd_serve,
    }
    return handlers[args.command](Settings.from_env(), args)


if __name__ == "__main__":
    sys.exit(main())
