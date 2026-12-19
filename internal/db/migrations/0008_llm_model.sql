-- llm_model puts an LLM-played company (LLM player or NPC corporation) on a
-- named LLM backend; companies without a row use the main server.
CREATE TABLE llm_model (
    round_id   INTEGER NOT NULL REFERENCES round(id) ON DELETE CASCADE,
    company_id INTEGER NOT NULL,
    backend    TEXT    NOT NULL,
    PRIMARY KEY (round_id, company_id)
);
