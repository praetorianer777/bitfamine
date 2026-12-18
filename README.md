# Bit Famine

A slow-paced multiplayer browser strategy game about a memory chip shortage caused by the AI boom.

Up to 10 players run small hardware companies, brokers and data centers. They fight over wafers, fabs, engineers and customers while hyperscalers buy up the world's supply. A local LLM gives the world a voice: it writes the daily trade paper, plays the rival corporations you negotiate with, spreads rumors and judges lawsuits. The deterministic game engine always has the final say.

**Status:** M0. Accounts with invite links work, in German and English. The game itself follows.

The server is a single Go binary with the React frontend built in; data lives in one SQLite file.

## Running it

With Docker:

```sh
cp .env.example .env          # adjust BITFAMINE_BASE_URL
docker compose up -d --build
docker compose exec bitfamine bitfamine invite --admin --note "me"
```

Open the printed link to create the first (admin) account. Admins can create more invites under *Invites*.

## Development

You need Go 1.26 and Node 26.

```sh
make build          # frontend, then the Go binary with the frontend embedded
make check          # gofmt, go vet, go test, biome, tsc
```

For working on the UI, run the Go server and the Vite dev server side by side; Vite proxies `/api` to Go and reloads on every change:

```sh
make dev-backend    # http://localhost:8000
make dev-frontend   # http://localhost:5173 (open this one)
```

UI texts live in `frontend/src/i18n/en.ts` and `de.ts`; the German catalog has to provide every key of the English one, or the build fails. The server answers refusals with codes (`{"error": "login_taken"}`), which the frontend translates under `errors.*`.

| Variable | Default | Meaning |
|---|---|---|
| `BITFAMINE_DB_PATH` | `data/bitfamine.sqlite3` | SQLite database file |
| `BITFAMINE_BASE_URL` | `http://localhost:8000` | Public URL, used for invite links |
| `BITFAMINE_SECURE_COOKIES` | `true` | Send the session cookie only over HTTPS |
| `BITFAMINE_SESSION_DAYS` | `30` | How long a login lasts |

- Concept and design: [docs/CONCEPT.md](docs/CONCEPT.md)
- Roadmap: see the GitHub milestones and issues

## License

[MIT](LICENSE)
