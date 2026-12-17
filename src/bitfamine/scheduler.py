import asyncio
import logging
from pathlib import Path

from bitfamine import db, game

log = logging.getLogger(__name__)


def tick_once(db_path: Path) -> int:
    conn = db.connect(db_path)
    try:
        return game.run_due_ticks(conn)
    finally:
        conn.close()


async def run_forever(db_path: Path, interval_seconds: float) -> None:
    """Run due ticks every `interval_seconds` until cancelled.

    Errors are logged and retried on the next round; a single bad tick must not stop
    the clock for every round.
    """
    while True:
        try:
            ran = await asyncio.to_thread(tick_once, db_path)
            if ran:
                log.info("ran %d tick(s)", ran)
        except Exception:
            log.exception("tick failed")
        await asyncio.sleep(interval_seconds)
