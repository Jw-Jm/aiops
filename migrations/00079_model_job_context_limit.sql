-- +goose Up
SET ROLE schema_owner;
-- Do not infer a historical job limit from today's mutable connection.
-- Unreleased version-78 snapshots without this field remain unqualified.
ALTER TABLE platform.model_job_credentials ADD COLUMN context_window integer
  CHECK (context_window BETWEEN 1024 AND 1000000);
RESET ROLE;
