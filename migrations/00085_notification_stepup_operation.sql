-- +goose Up
SET ROLE schema_owner;
-- The native step-up challenge operation set gains notification administration
-- so channel, route, controlled-test and retry writes require fresh
-- re-verification.
ALTER TABLE identity.step_up_challenges DROP CONSTRAINT step_up_challenges_operation_check;
ALTER TABLE identity.step_up_challenges ADD CONSTRAINT step_up_challenges_operation_check CHECK (operation IN (
  'command_execution', 'user_administration', 'mfa_enrollment', 'mfa_reset',
  'recovery_code_regenerate', 'source_administration', 'cluster_administration',
  'registry_administration', 'execution_profile_administration', 'model_administration',
  'notification_administration'
));
RESET ROLE;
