-- Device roles (PKG-02, docs/specs/device-roles.md): who receives the customer display, the queue board and the
-- manual "panggil". Everything runs in tenant.Tx of one business. The kitchen tables are read-only here: when
-- fnb.kitchen is off they hold no rows and the board falls back to queue_events.

-- name: InsertQueueEvent :execrows
insert into queue_events (id, business_id, outlet_id, order_id, status, actor_id, device_id)
values (@id, @business_id, @outlet_id, @order_id, @status, @actor_id, @device_id)
on conflict (id) do nothing;

-- name: LockOrderForQueue :one
select id, outlet_id, status from orders where business_id = @business_id and id = @id;

-- name: GetMemberForQueue :one
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: InsertQueueChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, 'queue_event', @entity_id, 'upsert');

-- name: QueueBoard :many
-- The orders of the outlet that are still in the queue: paid or open, made after @since, not done. The order
-- number is the device code and the sequence of the receipt ("KMG-K1-261206-0042" is shown as "K1-0042").
-- kitchen: the live tickets of the order (tickets_new > 0 means something is still cooking); a ticket that is done or
-- cancelled does not count, so an order whose tickets are all done leaves the board by itself.
select o.id, o.number, o.created_at,
       coalesce(q.status, '')::text as manual_status,
       (select count(*) from fnb_kitchen_tickets t
         where t.business_id = o.business_id and t.order_id = o.id and t.status = 'new')::bigint as tickets_new,
       (select count(*) from fnb_kitchen_tickets t
         where t.business_id = o.business_id and t.order_id = o.id and t.status = 'ready')::bigint as tickets_ready,
       (select count(*) from fnb_kitchen_tickets t
         where t.business_id = o.business_id and t.order_id = o.id and t.status = 'done')::bigint as tickets_done
from orders o
left join lateral (
    select e.status from queue_events e
    where e.business_id = o.business_id and e.order_id = o.id
    order by e.created_at desc, e.id desc limit 1
) q on true
where o.business_id = @business_id and o.outlet_id = @outlet_id
  and o.status in ('open', 'paid') and o.created_at > @since
order by o.created_at, o.id
limit 200;

-- name: DisplayDeviceCount :one
select count(*)::bigint from devices
where business_id = @business_id and outlet_id = @outlet_id and role = 'customer_display' and revoked_at is null;

-- name: CountRoleDevices :one
-- Active devices of one role in an outlet, plus codes made for that role and not used or expired yet: the technical
-- cap of PKG-02 (displays and kiosks are not plan-limited, but not unlimited either).
select (
  (select count(*) from devices d where d.business_id = @business_id and d.outlet_id = @outlet_id and d.role = @role and d.revoked_at is null)
  + (select count(*) from device_pairing_codes c where c.business_id = @business_id and c.outlet_id = @outlet_id and c.role = @role
       and c.used_at is null and c.expires_at > @now::timestamptz)
)::bigint as n;
