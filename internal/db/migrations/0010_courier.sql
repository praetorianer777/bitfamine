-- courier holds one edition of the Memory Courier per round day: the facts
-- of the day before and, unless wire is set, the text the LLM wrote.
CREATE TABLE courier (
    round_id     INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    day          INTEGER NOT NULL,
    edition_json TEXT    NOT NULL,
    wire         INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    PRIMARY KEY (round_id, day)
);
