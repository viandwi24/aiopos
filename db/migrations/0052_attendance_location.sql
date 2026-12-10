-- PAR-14: staff.attendance location radius, overtime inputs and nothing else. Spec: docs/specs/modules/staff-attendance.md.
-- Privacy (decision Q21 spirit): the tablet measures the distance to the outlet itself and sends only that
-- integer; no staff coordinates are sent, stored or logged. The outlet coordinates are business data, not
-- personal data. Expand only.

alter table staff_attendance_settings
    add column attendance_radius_m int not null default 100 check (attendance_radius_m between 20 and 300);

-- Where an outlet is, for the radius check. No row (or no coordinates) means the location is not checked.
-- Kept in the module (not on outlets) so the module changes no core table.
create table staff_attendance_locations (
    business_id uuid             not null references businesses (id),
    outlet_id   uuid             not null,
    latitude    double precision not null check (latitude between -90 and 90),
    longitude   double precision not null check (longitude between -180 and 180),
    updated_at  timestamptz      not null default now(),
    primary key (business_id, outlet_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);

alter table staff_attendance_locations enable row level security;
alter table staff_attendance_locations force row level security;
create policy tenant_isolation on staff_attendance_locations
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- Clock rows keep only the distance the tablet measured and whether it was beyond the radius at receipt.
-- Both null: not checked (no outlet coordinates, no permission, a manager row). Rows stay append-only.
alter table staff_attendance_events
    add column distance_m      int check (distance_m is null or distance_m between 0 and 20000000),
    add column outside_radius  boolean,
    add constraint staff_attendance_events_location_pair check ((distance_m is null) = (outside_radius is null)),
    add constraint staff_attendance_events_location_device check (source = 'device' or distance_m is null);

-- Devices learn the outlet coordinates and radius through the settings entity (business wide): a change
-- of either tells them. The settings trigger of 0036 already covers the radius column.
create or replace function staff_attendance_location_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (coalesce(new.business_id, old.business_id), null, 'staff_attendance_settings',
            coalesce(new.business_id, old.business_id), 'upsert');
    return null;
end
$$;
create trigger staff_attendance_locations_change_log after insert or update or delete on staff_attendance_locations
    for each row execute function staff_attendance_location_change_log();
