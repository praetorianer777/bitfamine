ALTER TABLE round ADD COLUMN speed INTEGER NOT NULL DEFAULT 1;

-- at is the second of round time an instant action took effect; it is NULL
-- for actions that wait for a tick.
ALTER TABLE game_action ADD COLUMN at INTEGER;
