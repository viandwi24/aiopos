-- Quick-setup progress (CORE-37, docs/specs/onboarding-quick-setup.md). One row per business; no row means
-- not_started. Every query runs inside tenant.Tx, so RLS scopes it; business_id is always passed from the session.

-- name: GetBusinessSetup :one
select business_id, status, step, subtype, answers, version, started_at, completed_at, updated_at
from business_setup
where business_id = @business_id;

-- name: GetBusinessSetupForUpdate :one
-- Locked: a save compares the version it was given with this row and writes in the same transaction.
select business_id, status, step, subtype, answers, version, started_at, completed_at, updated_at
from business_setup
where business_id = @business_id
for update;

-- name: InsertBusinessSetup :one
insert into business_setup (business_id, status, step, subtype, answers, version, started_at, completed_at, updated_at)
values (@business_id, @status, @step, @subtype, @answers, 1, @started_at, @completed_at, @now)
on conflict (business_id) do nothing
returning business_id, status, step, subtype, answers, version, started_at, completed_at, updated_at;

-- name: UpdateBusinessSetup :one
update business_setup
set status = @status, step = @step, subtype = @subtype, answers = @answers,
    version = version + 1, started_at = @started_at, completed_at = @completed_at, updated_at = @now
where business_id = @business_id
returning business_id, status, step, subtype, answers, version, started_at, completed_at, updated_at;
