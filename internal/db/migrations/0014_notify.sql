-- The ntfy topic the account's notifications go to; empty when they are off.
ALTER TABLE account ADD COLUMN notify_topic TEXT NOT NULL DEFAULT '';
-- When the player last loaded the round, so that nobody gets a push about
-- what is already on the screen.
ALTER TABLE player ADD COLUMN viewed_at INTEGER NOT NULL DEFAULT 0;
