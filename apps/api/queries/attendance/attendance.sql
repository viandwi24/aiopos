-- Module staff.attendance. Every query runs inside a tenant transaction (row level security decides
-- the business; business_id is still passed so the primary key and the plan stay tight).

-- name: GetSettings :one
select late_tolerance_min, early_tolerance_min, breaks_enabled, max_offline_hours, attendance_radius_m
from staff_attendance_settings
where business_id = @business_id;

-- name: UpsertSettings :exec
insert into staff_attendance_settings (business_id, late_tolerance_min, early_tolerance_min, breaks_enabled, max_offline_hours, attendance_radius_m)
values (@business_id, @late_tolerance_min, @early_tolerance_min, @breaks_enabled, @max_offline_hours, @attendance_radius_m)
on conflict (business_id) do update
set late_tolerance_min = excluded.late_tolerance_min,
    early_tolerance_min = excluded.early_tolerance_min,
    breaks_enabled = excluded.breaks_enabled,
    max_offline_hours = excluded.max_offline_hours,
    attendance_radius_m = excluded.attendance_radius_m,
    updated_at = now();

-- name: ListStaff :many
-- The staff the caller may see: active members, plus disabled ones who have clock events in the window
-- (someone who left mid-period still belongs in the recap). all_outlets true: no outlet filter.
select m.id, m.display_name, m.role, m.status
from memberships m
where m.business_id = @business_id
  and (m.status = 'active' or exists (
        select 1 from staff_attendance_events e
        where e.business_id = m.business_id and e.membership_id = m.id
          and e.effective_at >= @from_at and e.effective_at < @to_at))
  and (@all_outlets::bool or m.all_outlets or exists (
        select 1 from membership_outlets mo
        where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = any(@outlets::uuid[])))
order by lower(m.display_name), m.id;

-- name: ListSchedules :many
select id, membership_id, work_date, to_char(start_time, 'HH24:MI')::text as start_time, to_char(end_time, 'HH24:MI')::text as end_time
from staff_attendance_schedules
where business_id = @business_id and work_date >= @from_date and work_date <= @to_date
order by work_date, membership_id;

-- name: DeleteSchedules :exec
-- Only days from from_date on: a day that already passed keeps the schedule it was judged against.
delete from staff_attendance_schedules
where business_id = @business_id and work_date >= @from_date and work_date <= @to_date
  and membership_id = any(@membership_ids::uuid[]);

-- name: UpsertSchedule :exec
insert into staff_attendance_schedules (id, business_id, membership_id, work_date, start_time, end_time)
values (@id, @business_id, @membership_id, @work_date, cast(@start_time as text)::time, cast(@end_time as text)::time)
on conflict (business_id, membership_id, work_date) do update
set start_time = excluded.start_time, end_time = excluded.end_time, updated_at = now();

-- name: IsMemberAt :one
-- The staff member is active and may work at the outlet.
select exists (
    select 1 from memberships m
    where m.business_id = @business_id and m.id = @id and m.status = 'active'
      and (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = @outlet_id))
)::bool;

-- name: InsertDeviceEvent :execrows
-- effective_at: the earlier of the device clock and now, so a clock that runs ahead never writes the future.
-- distance_m and outside_radius: what the tablet measured against the outlet, both null when not checked.
insert into staff_attendance_events (id, business_id, outlet_id, device_id, membership_id, kind, device_time, effective_at, source, flag, created_by, distance_m, outside_radius)
values (@id, @business_id, @outlet_id, @device_id, @membership_id, @kind, @device_time, least(@device_time::timestamptz, now()), 'device', @flag, @membership_id, @distance_m, @outside_radius)
on conflict (id) do nothing;

-- name: InsertManagerEvent :execrows
insert into staff_attendance_events (id, business_id, outlet_id, membership_id, kind, device_time, effective_at, source, corrects_id, voided, reason, created_by)
values (@id, @business_id, @outlet_id, @membership_id, @kind, @at, @at, 'manager', @corrects_id, @voided, @reason, @created_by)
on conflict (id) do nothing;

-- name: GetEvent :one
select e.id, e.outlet_id, e.membership_id, e.kind, e.effective_at, e.corrects_id, e.voided, e.created_by,
       exists (select 1 from staff_attendance_events c where c.business_id = e.business_id and c.corrects_id = e.id)::bool as superseded
from staff_attendance_events e
where e.business_id = @business_id and e.id = @id;

-- name: ListEvents :many
-- Every row whose effective time is in the window, corrections and voided rows included (the day list
-- shows the trace). superseded: a later row corrects this one. ids empty: every staff member.
select e.id, e.outlet_id, e.membership_id, e.kind, e.device_time, e.received_at, e.effective_at, e.source,
       e.corrects_id, e.voided, coalesce(e.reason, '')::text as reason,
       coalesce(e.flag, '')::text as flag, e.device_id, e.distance_m, e.outside_radius,
       coalesce((select d.name from devices d where d.business_id = e.business_id and d.id = e.device_id), '')::text as device_name,
       coalesce((select display_name from memberships b where b.business_id = e.business_id and b.id = e.created_by), '')::text as created_by_name,
       exists (select 1 from staff_attendance_events c where c.business_id = e.business_id and c.corrects_id = e.id)::bool as superseded
from staff_attendance_events e
where e.business_id = @business_id
  and e.effective_at >= @from_at and e.effective_at < @to_at
  and (cardinality(@ids::uuid[]) = 0 or e.membership_id = any(@ids::uuid[]))
order by e.membership_id, e.effective_at, e.id;

-- name: ReadMembers :many
select id, display_name from memberships
where business_id = @business_id and status = 'active' and id = any(@ids::uuid[]);

-- name: SnapshotStatusIDs :many
-- Staff with a clock event since the given time, the ones a device needs a status for.
select distinct e.membership_id
from staff_attendance_events e
join memberships m on m.business_id = e.business_id and m.id = e.membership_id and m.status = 'active'
where e.business_id = @business_id and e.effective_at >= @since and e.membership_id > @after
order by e.membership_id
limit @lim;

-- name: MemberVisible :one
-- The staff member exists in the business and works where the caller may look (all_outlets true: anywhere).
select exists (
    select 1 from memberships m
    where m.business_id = @business_id and m.id = @id
      and (@all_outlets::bool or m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = any(@outlets::uuid[])))
)::bool;

-- name: ListLocations :many
-- Active outlets the caller may see, with the coordinates when set (outlets is read only here).
select o.id, o.name, l.latitude as latitude, l.longitude as longitude
from outlets o
left join staff_attendance_locations l on l.business_id = o.business_id and l.outlet_id = o.id
where o.business_id = @business_id and o.archived_at is null
  and (@all_outlets::bool or o.id = any(@outlets::uuid[]))
order by o.code;

-- name: GetOutletLocation :one
select latitude, longitude from staff_attendance_locations
where business_id = @business_id and outlet_id = @outlet_id;

-- name: OutletActive :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null)::bool;

-- name: UpsertLocation :exec
insert into staff_attendance_locations (business_id, outlet_id, latitude, longitude)
values (@business_id, @outlet_id, @latitude, @longitude)
on conflict (business_id, outlet_id) do update
set latitude = excluded.latitude, longitude = excluded.longitude, updated_at = now();

-- name: DeleteLocation :exec
delete from staff_attendance_locations where business_id = @business_id and outlet_id = @outlet_id;

-- name: ListScheduleKeys :many
-- Existing shifts of the given staff in a window, to count what a bulk apply creates, changes or leaves.
select membership_id, work_date, to_char(start_time, 'HH24:MI')::text as start_time, to_char(end_time, 'HH24:MI')::text as end_time
from staff_attendance_schedules
where business_id = @business_id and work_date >= @from_date and work_date <= @to_date
  and membership_id = any(@membership_ids::uuid[]);
