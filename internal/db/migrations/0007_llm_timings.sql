-- prompt_ms and generation_ms are the LLM server's own timings for reading
-- the uncached prompt and writing the reply; 0 when it reports none.
ALTER TABLE llm_call ADD COLUMN prompt_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE llm_call ADD COLUMN generation_ms INTEGER NOT NULL DEFAULT 0;
