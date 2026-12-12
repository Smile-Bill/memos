ALTER TABLE memo ADD COLUMN diary INTEGER NOT NULL DEFAULT 0 CONSTRAINT memo_diary_private CHECK (NOT diary OR visibility = 'PRIVATE');
