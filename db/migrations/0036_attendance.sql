-- Module staff.attendance (MOD-08 Absensi dan jadwal): shift schedules, clock events and settings.
-- Spec: docs/specs/modules/staff-attendance.md. No wage, salary or tax data lives here.
-- Clock events are append-only (trigger): a manager's correction is a new row that points at the
-- row it replaces or voids, so the original is always kept. Schedules and settings are plain
-- configuration and may change. Not mirrored in docs/architecture/schema.sql, like 0003 to 0010.

-- One row per business once the owner changes a default; no row means the defaults below.
create table staff_attendance_settings (
    business_id         uuid primary key references businesses (id),
    late_tolerance_min  int         not null default 10 check (late_tolerance_min between 0 and 120),
    early_tolerance_min int         not null default 10 check (early_tolerance_min between 0 and 120),
    breaks_enabled      boolean     not null default false,
    -- A clock whose device time is older than this at the moment the server receives it goes to review.
    max_offline_hours   int         not null default 12 check (max_offline_hours between 1 and 168),
    updated_at          timestamptz not null default now()
);

-- One shift per staff member per day. Times are the business's local wall clock; an end time that
-- is not after the start time means the shift ends the next day.
create table staff_attendance_schedules (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    membership_id uuid        not null,
    work_date     date        not null,
    start_time    time        not null,
    end_time      time        not null check (end_time <> start_time),
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, membership_id, work_date),
    foreign key (business_id, membership_id) references memberships (business_id, id)
);
create index staff_attendance_schedules_day on staff_attendance_schedules (business_id, work_date);

-- Clock events. device_time is what the tablet clock said, received_at when the server got it,
-- effective_at the time that counts (a device event: the earlier of the two, so a tablet clock that
-- runs ahead never writes the future; a manager row: the time the manager entered).
-- corrects_id: the row this one replaces (voided: removes). A row is corrected once; to change a
-- correction, correct the correction.
create table staff_attendance_events (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    outlet_id     uuid        not null,
    device_id     uuid,
    membership_id uuid        not null,
    kind          text        not null check (kind in ('clock_in', 'clock_out', 'break_start', 'break_end')),
    device_time   timestamptz not null,
    received_at   timestamptz not null default now(),
    effective_at  timestamptz not null,
    source        text        not null check (source in ('device', 'manager')),
    corrects_id   uuid,
    voided        boolean     not null default false,
    reason        text        check (reason is null or length(btrim(reason)) between 1 and 200),
    -- Set by the server on a device row it accepted but wants a manager to look at (the device clock is too old).
    flag          text        check (flag is null or flag = 'device_clock_old'),
    created_by    uuid        not null,
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    foreign key (business_id, membership_id) references memberships (business_id, id),
    foreign key (business_id, corrects_id) references staff_attendance_events (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    check (source = 'device' or reason is not null),
    check (not voided or corrects_id is not null),
    check (source = 'manager' or (corrects_id is null and not voided)),
    check (source = 'device' or flag is null)
);
create index staff_attendance_events_staff on staff_attendance_events (business_id, membership_id, effective_at);
create index staff_attendance_events_time on staff_attendance_events (business_id, effective_at);
-- A row is corrected at most once (two managers correcting the same row at once: one wins, 409).
create unique index staff_attendance_events_once on staff_attendance_events (business_id, corrects_id)
    where corrects_id is not null;

alter table staff_attendance_settings enable row level security;
alter table staff_attendance_settings force row level security;
create policy tenant_isolation on staff_attendance_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table staff_attendance_schedules enable row level security;
alter table staff_attendance_schedules force row level security;
create policy tenant_isolation on staff_attendance_schedules
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table staff_attendance_events enable row level security;
alter table staff_attendance_events force row level security;
create policy tenant_isolation on staff_attendance_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

create trigger staff_attendance_events_append_only
    before update or delete on staff_attendance_events
    for each row execute function forbid_change();

-- Devices pull who is clocked in (entity staff_attendance_status, id = the staff member) and the
-- settings (entity staff_attendance_settings, id = the business); triggers tell them so no writer
-- can forget. Both are business wide (outlet null).
create or replace function staff_attendance_event_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (new.business_id, null, 'staff_attendance_status', new.membership_id, 'upsert');
    return null;
end
$$;
create trigger staff_attendance_events_change_log after insert on staff_attendance_events
    for each row execute function staff_attendance_event_change_log();

create or replace function staff_attendance_schedule_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (coalesce(new.business_id, old.business_id), null, 'staff_attendance_status',
            coalesce(new.membership_id, old.membership_id), 'upsert');
    return null;
end
$$;
create trigger staff_attendance_schedules_change_log after insert or update or delete on staff_attendance_schedules
    for each row execute function staff_attendance_schedule_change_log();

create or replace function staff_attendance_settings_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (new.business_id, null, 'staff_attendance_settings', new.business_id, 'upsert');
    return null;
end
$$;
create trigger staff_attendance_settings_change_log after insert or update on staff_attendance_settings
    for each row execute function staff_attendance_settings_change_log();
