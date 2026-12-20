-- The highest event, action and LLM job ids before a tick ran: rolling the
-- tick back removes what came after.
ALTER TABLE world_state ADD COLUMN events_after INTEGER;
ALTER TABLE world_state ADD COLUMN actions_after INTEGER;
ALTER TABLE world_state ADD COLUMN jobs_after INTEGER;
