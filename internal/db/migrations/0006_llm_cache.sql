-- cached_tokens counts the prompt tokens the LLM server took from its cache.
ALTER TABLE llm_call ADD COLUMN cached_tokens INTEGER NOT NULL DEFAULT 0;
