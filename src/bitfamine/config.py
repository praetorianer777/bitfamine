import os
from dataclasses import dataclass
from pathlib import Path


def _env_bool(name: str, default: bool) -> bool:
    value = os.environ.get(name)
    if value is None:
        return default
    return value.strip().lower() in {"1", "true", "yes", "on"}


@dataclass(frozen=True)
class Settings:
    db_path: Path
    base_url: str
    secure_cookies: bool
    session_days: int = 30
    scheduler_enabled: bool = True
    scheduler_interval_seconds: float = 10.0

    @classmethod
    def from_env(cls) -> "Settings":
        return cls(
            db_path=Path(os.environ.get("BITFAMINE_DB_PATH", "data/bitfamine.sqlite3")),
            base_url=os.environ.get("BITFAMINE_BASE_URL", "http://localhost:8000").rstrip("/"),
            secure_cookies=_env_bool("BITFAMINE_SECURE_COOKIES", True),
            session_days=int(os.environ.get("BITFAMINE_SESSION_DAYS", "30")),
            scheduler_enabled=_env_bool("BITFAMINE_SCHEDULER", True),
            scheduler_interval_seconds=float(os.environ.get("BITFAMINE_SCHEDULER_INTERVAL", "10")),
        )
