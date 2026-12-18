CREATE TABLE llm_job (
    id INTEGER PRIMARY KEY,
    round_id INTEGER REFERENCES round(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    subject_id INTEGER,
    priority INTEGER NOT NULL,
    payload_json TEXT NOT NULL,
    deadline_tick INTEGER,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'running', 'done', 'fallback', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    not_before INTEGER NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    finished_at INTEGER
);

CREATE INDEX llm_job_queue ON llm_job(status, priority DESC, id);

CREATE TABLE llm_call (
    id INTEGER PRIMARY KEY,
    job_id INTEGER REFERENCES llm_job(id) ON DELETE CASCADE,
    prompt_hash TEXT NOT NULL,
    model TEXT NOT NULL,
    params_json TEXT NOT NULL,
    messages_json TEXT NOT NULL,
    schema_json TEXT,
    output TEXT NOT NULL,
    error TEXT NOT NULL,
    rejected TEXT NOT NULL DEFAULT '',
    prompt_tokens INTEGER NOT NULL,
    completion_tokens INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX llm_call_job ON llm_call(job_id);
CREATE INDEX llm_call_prompt ON llm_call(prompt_hash);

ALTER TABLE game_action ADD COLUMN job_id INTEGER REFERENCES llm_job(id) ON DELETE SET NULL;
