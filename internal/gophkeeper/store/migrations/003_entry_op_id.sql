ALTER TABLE entries ADD COLUMN op_id TEXT NOT NULL DEFAULT '';
UPDATE entries SET op_id = lower(hex(randomblob(16))) WHERE op_id = '';
