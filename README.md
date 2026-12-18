# Bit Famine

A slow-paced multiplayer browser strategy game about a memory chip shortage caused by the AI boom.

Up to 10 players run small hardware companies, brokers and data centers. They fight over wafers, fabs, engineers and customers while hyperscalers buy up the world's supply. A local LLM gives the world a voice: it writes the daily trade paper, plays the rival corporations you negotiate with, spreads rumors and judges lawsuits. The deterministic game engine always has the final say.

**Status:** M1 in progress. Accounts, the tick engine, the market and the round clock work; the first game UI is playable in the browser.

## Running it

With Docker:

```sh
cp .env.example .env          # adjust BITFAMINE_BASE_URL
docker compose up -d --build
docker compose exec bitfamine bitfamine invite --admin --note "me"
```

Open the printed link to create the first (admin) account. Admins can create more invites under *Invites*.

Rounds are managed from the command line for now:

```sh
bitfamine round create "Round 1" --tick-minutes 15 --days 35
bitfamine round list
bitfamine round start 1        # the clock starts; ticks run in the background
bitfamine round pause 1        # and: resume 1
bitfamine round tick 1 --count 10   # run ticks ahead of the clock, for testing
```

For development (Python 3.12+):

```sh
python -m venv .venv && . .venv/bin/activate
pip install -e ".[dev]"
BITFAMINE_SECURE_COOKIES=false bitfamine serve --port 8000
pytest && ruff check . && ruff format --check .
```

| Variable | Default | Meaning |
|---|---|---|
| `BITFAMINE_DB_PATH` | `data/bitfamine.sqlite3` | SQLite database file |
| `BITFAMINE_BASE_URL` | `http://localhost:8000` | Public URL, used for invite links |
| `BITFAMINE_SECURE_COOKIES` | `true` | Send the session cookie only over HTTPS |
| `BITFAMINE_SESSION_DAYS` | `30` | How long a login lasts |
| `BITFAMINE_SCHEDULER` | `true` | Run game ticks in the web process |
| `BITFAMINE_SCHEDULER_INTERVAL` | `10` | Seconds between checks for due ticks |

- Concept and design: [docs/CONCEPT.md](docs/CONCEPT.md)
- Roadmap: see the GitHub milestones and issues

## License

[MIT](LICENSE)
