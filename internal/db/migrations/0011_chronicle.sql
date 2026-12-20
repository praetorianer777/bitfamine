-- chronicle holds the story of a finished round: the facts it was written
-- from and, unless wire is set, the LLM's text.
CREATE TABLE chronicle (
    round_id      INTEGER PRIMARY KEY REFERENCES round(id) ON DELETE CASCADE,
    chronicle_json TEXT   NOT NULL,
    wire          INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL
);
