-- When a device last pushed and last pulled (issue #128): an iPad that nobody opens for a week can
-- lose its local data (WebKit), so the admin has to see which tablets went quiet.
-- Written by the server on a successful push, pull or bootstrap of an active device, at most once a
-- minute per column. last_seen_at stays: contact of any kind.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0007.
alter table devices add column last_push_at timestamptz;
alter table devices add column last_pull_at timestamptz;
