-- llm_backend holds the LLM servers an admin adds at runtime, next to the
-- ones in the environment. api_key is never sent to the browser.
CREATE TABLE llm_backend (
    name            TEXT    PRIMARY KEY,
    url             TEXT    NOT NULL,
    api_key         TEXT    NOT NULL DEFAULT '',
    model           TEXT    NOT NULL DEFAULT '',
    slots           INTEGER NOT NULL DEFAULT 1,
    timeout_seconds INTEGER NOT NULL DEFAULT 120,
    thinking        TEXT    NOT NULL DEFAULT '',
    updated_at      INTEGER NOT NULL
);
