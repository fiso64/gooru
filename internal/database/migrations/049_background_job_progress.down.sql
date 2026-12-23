DROP TABLE stopped_background_jobs;
ALTER TABLE background_operations DROP COLUMN work_failed;
ALTER TABLE background_operations DROP COLUMN work_total;
ALTER TABLE background_operations DROP COLUMN work_done;
ALTER TABLE background_operations DROP COLUMN work_unit;
ALTER TABLE background_operations DROP COLUMN work_stage;
