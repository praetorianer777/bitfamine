-- advisor_note holds a player's daily note from their advisor: the figures
-- and hints the engine computed and, unless wire is set, the LLM's text.
CREATE TABLE advisor_note (
    round_id   INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    company_id INTEGER NOT NULL,
    day        INTEGER NOT NULL,
    note_json  TEXT    NOT NULL,
    wire       INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (round_id, company_id, day)
);
