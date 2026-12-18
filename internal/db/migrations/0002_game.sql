CREATE TABLE round (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    seed TEXT NOT NULL,
    tick_minutes INTEGER NOT NULL,
    total_ticks INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'running', 'paused', 'finished')),
    current_tick INTEGER NOT NULL DEFAULT 0,
    started_at INTEGER,
    created_at INTEGER NOT NULL
);

CREATE TABLE world_state (
    round_id INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    tick INTEGER NOT NULL,
    state_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (round_id, tick)
);

CREATE TABLE player (
    id INTEGER PRIMARY KEY,
    round_id INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL REFERENCES account(id),
    company_id INTEGER NOT NULL,
    joined_at INTEGER NOT NULL,
    UNIQUE (round_id, account_id),
    UNIQUE (round_id, company_id)
);

CREATE TABLE game_action (
    id INTEGER PRIMARY KEY,
    round_id INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    company_id INTEGER NOT NULL,
    kind TEXT NOT NULL,
    params_json TEXT NOT NULL,
    submitted_at INTEGER NOT NULL,
    applied_tick INTEGER
);

CREATE INDEX game_action_pending ON game_action(round_id, applied_tick);

CREATE TABLE game_event (
    id INTEGER PRIMARY KEY,
    round_id INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    tick INTEGER NOT NULL,
    kind TEXT NOT NULL,
    company_id INTEGER,
    payload_json TEXT NOT NULL,
    public INTEGER NOT NULL
);

CREATE INDEX game_event_feed ON game_event(round_id, company_id, tick);
CREATE INDEX game_event_public ON game_event(round_id, public, tick);
