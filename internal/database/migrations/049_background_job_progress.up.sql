-- What a long job is doing, in files or bytes. The progress_ columns count tasks
-- and decide when an operation is finished, so they cannot say this.
ALTER TABLE background_operations ADD COLUMN work_stage TEXT NOT NULL DEFAULT '';
ALTER TABLE background_operations ADD COLUMN work_unit TEXT NOT NULL DEFAULT '';
ALTER TABLE background_operations ADD COLUMN work_done INTEGER NOT NULL DEFAULT 0;
ALTER TABLE background_operations ADD COLUMN work_total INTEGER NOT NULL DEFAULT 0;
ALTER TABLE background_operations ADD COLUMN work_failed INTEGER NOT NULL DEFAULT 0;

-- Jobs that a user has canceled. They do not start by themselves until a user
-- starts them again.
CREATE TABLE stopped_background_jobs (
    kind TEXT PRIMARY KEY
) WITHOUT ROWID;
