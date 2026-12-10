-- Module fnb.kitchen. Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so the primary key and the plan stay tight).

-- name: ListStations :many
select id, name, printer_name, auto_print, late_after_min, is_default, sort, created_at
from fnb_kitchen_stations
where business_id = @business_id and archived_at is null
order by sort, created_at, id;

-- name: GetStation :one
select id, name, printer_name, auto_print, late_after_min, is_default, sort, archived_at
from fnb_kitchen_stations
where business_id = @business_id and id = @id;

-- name: LockStations :many
-- Serialises station writes of one business (default station creation, archive).
select id from fnb_kitchen_stations where business_id = @business_id order by id for update;

-- name: DefaultStation :one
select id from fnb_kitchen_stations
where business_id = @business_id and is_default and archived_at is null;

-- name: InsertStation :exec
insert into fnb_kitchen_stations (id, business_id, name, printer_name, auto_print, late_after_min, is_default, sort)
values (@id, @business_id, @name, @printer_name, @auto_print, @late_after_min, @is_default,
        (select coalesce(max(sort), 0) + 1 from fnb_kitchen_stations where business_id = @business_id))
on conflict (id) do nothing;

-- name: UpdateStation :exec
update fnb_kitchen_stations
set name = @name, printer_name = @printer_name, auto_print = @auto_print,
    late_after_min = @late_after_min, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ArchiveStation :exec
update fnb_kitchen_stations
set archived_at = now(), is_default = false, updated_at = now()
where business_id = @business_id and id = @id;

-- name: MakeDefaultStation :exec
update fnb_kitchen_stations set is_default = true, updated_at = now()
where business_id = @business_id and id = @id;

-- name: StationCategories :many
select c.station_id, c.category_id
from fnb_kitchen_station_categories c
join fnb_kitchen_stations s on s.business_id = c.business_id and s.id = c.station_id
where c.business_id = @business_id and s.archived_at is null
order by c.station_id, c.category_id;

-- name: ClearStationCategories :exec
delete from fnb_kitchen_station_categories where business_id = @business_id and station_id = @station_id;

-- name: MapCategory :exec
-- A category moves to the station it was just given.
insert into fnb_kitchen_station_categories (business_id, station_id, category_id)
values (@business_id, @station_id, @category_id)
on conflict (business_id, category_id) do update set station_id = excluded.station_id;

-- name: CountCategories :one
select count(*)::int from categories where business_id = @business_id and id = any(@ids::uuid[]);

-- name: GetOrder :one
select id, outlet_id, number, label, order_type, status
from orders where business_id = @business_id and id = @id;

-- name: UnticketedLines :many
-- Active lines of the order that are in no ticket yet, in the order they were added.
select l.id, l.category_id, l.product_name, l.variant_name, l.qty, l.note,
       coalesce((select string_agg(m ->> 'name', ', ') from jsonb_array_elements(l.modifiers) m), '')::text as options
from order_lines l
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active'
  and not exists (select 1 from fnb_kitchen_ticket_lines t where t.business_id = l.business_id and t.order_line_id = l.id)
order by l.created_at, l.id;

-- name: GetLine :one
select l.id, l.order_id, l.category_id, l.product_name, l.variant_name, l.qty, l.note, l.status,
       coalesce((select string_agg(m ->> 'name', ', ') from jsonb_array_elements(l.modifiers) m), '')::text as options
from order_lines l
where l.business_id = @business_id and l.id = @id;

-- name: InsertTicket :execrows
insert into fnb_kitchen_tickets (id, business_id, outlet_id, station_id, order_id, order_number, label, order_type, resend, created_at)
values (@id, @business_id, @outlet_id, @station_id, @order_id, @order_number, @label, @order_type, @resend, @created_at)
on conflict (id) do nothing;

-- name: InsertTicketLine :exec
insert into fnb_kitchen_ticket_lines (id, business_id, ticket_id, order_line_id, name, qty, note, options, resend)
values (@id, @business_id, @ticket_id, @order_line_id, @name, @qty, @note, @options, @resend)
on conflict do nothing;

-- name: CancelTicketsOfOrder :many
update fnb_kitchen_tickets
set status = 'cancelled', updated_at = now()
where business_id = @business_id and order_id = @order_id and status in ('new', 'ready')
returning id;

-- name: LockTicket :one
select id, order_id, station_id, outlet_id, status, created_at, ready_at, done_at
from fnb_kitchen_tickets
where business_id = @business_id and id = @id
for update;

-- name: SetTicketStatus :exec
update fnb_kitchen_tickets
set status = @status::text,
    ready_at = case when @status::text = 'ready' then @at::timestamptz when @status::text = 'new' then null else ready_at end,
    done_at = case when @status::text = 'done' then @at::timestamptz else done_at end,
    updated_at = now()
where business_id = @business_id and id = @id;

-- name: OrderTicketStatuses :many
select status from fnb_kitchen_tickets
where business_id = @business_id and order_id = @order_id and status <> 'cancelled';

-- name: ReadTickets :many
select id, station_id, order_id, order_number, label, order_type, status, resend, created_at, ready_at
from fnb_kitchen_tickets
where business_id = @business_id and outlet_id = @outlet_id and id = any(@ids::uuid[]) and status in ('new', 'ready')
order by created_at, id;

-- name: SnapshotTicketIDs :many
select id from fnb_kitchen_tickets
where business_id = @business_id and outlet_id = @outlet_id and status in ('new', 'ready') and id > @after
order by id
limit @lim;

-- name: TicketLines :many
select ticket_id, order_line_id, name, qty::text as qty, note, options
from fnb_kitchen_ticket_lines
where business_id = @business_id and ticket_id = any(@ticket_ids::uuid[])
order by ticket_id, id;

-- name: ReadStations :many
select id, name, printer_name, auto_print, late_after_min, is_default, sort
from fnb_kitchen_stations
where business_id = @business_id and archived_at is null and id = any(@ids::uuid[])
order by sort, id;

-- name: SnapshotStationIDs :many
select id from fnb_kitchen_stations
where business_id = @business_id and archived_at is null and id > @after
order by id
limit @lim;

-- name: Summary :one
-- Tickets made in [from_ts, to_ts) for the outlets in outlet_ids (nil: all). Wait = ready (or done) minus created.
select count(*)::bigint as tickets,
       count(*) filter (where status in ('new', 'ready'))::bigint as waiting,
       coalesce(avg(extract(epoch from (coalesce(ready_at, done_at) - created_at))) filter (where coalesce(ready_at, done_at) is not null), 0)::bigint as avg_wait_s,
       coalesce(max(extract(epoch from (coalesce(ready_at, done_at) - created_at))) filter (where coalesce(ready_at, done_at) is not null), 0)::bigint as max_wait_s
from fnb_kitchen_tickets
where business_id = @business_id and created_at >= @from_ts and created_at < @to_ts and status <> 'cancelled' and resend = false
  and (sqlc.narg('outlet_ids')::uuid[] is null or outlet_id = any(sqlc.narg('outlet_ids')::uuid[]));

-- name: IsMember :one
select exists (select 1 from memberships where business_id = @business_id and id = @id and status = 'active');
