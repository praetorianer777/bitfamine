# Bit Famine

A slow-paced multiplayer browser strategy game about a memory chip shortage caused by the AI boom.

Up to 10 players run small hardware companies, brokers and data centers. They fight over wafers, fabs, engineers and customers while hyperscalers buy up the world's supply. A local LLM gives the world a voice: it writes the daily trade paper, plays the rival corporations you negotiate with, spreads rumors and judges lawsuits. The deterministic game engine always has the final say.

**Status:** M1 in progress. Accounts, the tick engine, the market and the round clock work, and the first game UI is playable in the browser, in German and English.

The server is a single Go binary with the React frontend built in; data lives in one SQLite file.

## Running it

With Docker:

```sh
cp .env.example .env          # adjust BITFAMINE_BASE_URL
docker compose up -d --build
docker compose exec bitfamine bitfamine invite --admin --note "me"
```

Open the printed link to create the first (admin) account. Admins can create more invites under *Invites* and manage rounds under *Rounds (admin)*: create a round, let players found their companies, then start it. Rounds can also be managed from the command line:

```sh
bitfamine round create "Round 1" -tick-minutes 15 -days 35 -speed 1   # speed 2, 5 or 10 for faster rounds
bitfamine round list
bitfamine round start 1          # the clock starts; ticks run in the background
bitfamine round pause 1          # and: resume 1
bitfamine round advance 1 -count 10   # run ticks ahead of the clock, for testing
bitfamine round add-bot 1 -strategy trader   # while the round is open
```

Bots play with fixed strategies (`integrated`, `foundry`, `assembler`, `trader`) and
queue their actions like players. To play a whole round with bots only, without a
database:

```sh
bitfamine simulate -days 35 -bots integrated,foundry,assembler,trader -npcs all
```

The LLM can also play companies like a person: `bitfamine round add-llm 1 -style hbm`
(styles `builder`, `hbm`, `careful`) or *Add Qwen player* in the admin page. Six times a
game day it gets the rules, the scoring and its company's situation and picks up to four
actions; the engine checks them like a player's, and its rejections show up in the next
turn. These companies are ranked with everyone. Without an LLM the bot strategy for their
company type plays instead.

Companies close delivery contracts on the *Contracts* tab. A contract is a fixed set of
terms, not prose: item, units per day, days, price, prepayment, penalty per missing unit,
after how many short deliveries it counts as broken, and an exit fee. The engine delivers
at every midnight and collects payments and penalties by rule (docs/ECONOMY.md §7).
Offers go back and forth as counter-offers for up to six rounds. Bots answer by rule. AI
corporations and Qwen players answer through the LLM, within an envelope of terms their
persona or books allow, and fall back on the rule without it. They also open negotiations
themselves: the corporations at most once a day, Qwen players with one offer per turn.

AI corporations are big players of the world outside the game: Omnivore Compute (a
hyperscaler that buys HBM and server DRAM), SynthMind Labs (a startup that overpays until
its money runs out), Lithic Fabrication Co. (sells wafers) and Bitlocker & Sons (dumps
cheap DRAM). They trade on the exchange and make public statements in the *Industry
wire*. Add them to an open round with `bitfamine round add-npc 1 -persona all` or in the
admin page; they take no player's place.

Six times a game day each one takes a turn. The engine works out what it may do (which
orders, how many, at what prices), the LLM picks one option and may write a statement,
and the reply is checked against the options, the facts and the names it was given.
Without an LLM, or when it answers late or wrongly, a fixed policy decides and statements
come from templates, marked as wire reports. The chosen actions are queued like a
player's, so replays never need the model. `bitfamine llm ping` checks the connection.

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
| `BITFAMINE_SCHEDULER` | `true` | Run game ticks in the server process |
| `BITFAMINE_SCHEDULER_INTERVAL` | `10` | Seconds between checks for due ticks |
| `BITFAMINE_NTFY_URL` | empty (off) | [ntfy](https://ntfy.sh) server for push notifications, your own or `https://ntfy.sh`. Each player turns them on at the home page and gets a random topic to subscribe to in the ntfy app. Messages name companies and events; on a public server its operator can read them |
| `BITFAMINE_NTFY_TOKEN` | empty | Access token for publishing, if the server wants one |
| `BITFAMINE_LLM_URL` | empty (off) | Base URL of the llama.cpp server, e.g. `http://llm.local:8080` |
| `BITFAMINE_LLM_KEY` | empty | API key, sent as a bearer token |
| `BITFAMINE_LLM_MODEL` | empty | Model name sent with each request (llama.cpp ignores it) |
| `BITFAMINE_LLM_SLOTS` | `1` | Requests the game runs at once, and LLM jobs it works on in parallel; at most one job per company at a time |
| `BITFAMINE_LLM_FREE_SLOTS` | `1` | Idle server slots left for other services; the game waits while there are no more than this |
| `BITFAMINE_LLM_TIMEOUT` | `120` | Seconds per request |
| `BITFAMINE_LLM_RETRIES` | `3` | Retries for busy or failing servers, with growing pauses |
| `BITFAMINE_LLM_THINKING` | – | Comma-separated LLM job kinds that may reason before answering, e.g. `player_turn`; the others ask the model not to. The server must not force reasoning off (`--reasoning-budget 0`) |
| `BITFAMINE_LLM_BACKENDS` | – | Comma-separated names of further LLM servers, e.g. `q5,openrouter`, each configured like the main one as `BITFAMINE_LLM_<NAME>_URL`, `_KEY`, `_MODEL`, `_SLOTS`, `_FREE_SLOTS`, `_THINKING`. `bitfamine round add-llm -model q5` or the admin page (Rounds → LLMs of the AI companies) puts an LLM player or AI corporation on one, also during a round; everything else uses the main server. Admins can add, edit, test and remove further backends on the LLM log page without a restart; those live in the database, and their keys are never sent back to the browser |

- Concept and design: [docs/CONCEPT.md](docs/CONCEPT.md)
- Roadmap: see the GitHub milestones and issues

## License

[MIT](LICENSE)
