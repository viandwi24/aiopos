-- Digital receipt links (CORE-22, US-083, docs/specs/receipts.md).
--
-- The cashier makes a random 128-bit token on the device when an order is paid, so the wa.me link
-- works offline; mutation receipt.link brings it to the server after the order. Only the SHA-256 of
-- the token is stored: a copy of the database does not open anybody's receipt.
--
-- The public page (GET /v1/public/receipts/{token}) does not know the business. It finds the row
-- through the read-only lookup policy receipt_token_lookup (app.receipt_token_hash, set only by
-- tenant.LookupTx), like device_token_lookup in 0004_auth.sql, then reads the order in a normal
-- tenant transaction of that business. No SECURITY DEFINER function, no write path.

create table if not exists receipt_links (
    business_id     uuid not null references businesses (id),
    token_hash      text not null, -- hex SHA-256 of the token (receipts/api.HashToken)
    order_id        uuid not null,
    device_id       uuid not null,
    created_by      uuid not null,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    primary key (business_id, token_hash),
    -- The lookup comes before the business is known, so the hash itself must be unique.
    unique (token_hash),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);

create index if not exists receipt_links_order on receipt_links (business_id, order_id);

alter table receipt_links enable row level security;
alter table receipt_links force row level security;

drop policy if exists tenant_isolation on receipt_links;
create policy tenant_isolation on receipt_links
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

drop policy if exists receipt_token_lookup on receipt_links;
create policy receipt_token_lookup on receipt_links for select
    using (token_hash = nullif(current_setting('app.receipt_token_hash', true), ''));

-- A link is a fact about a sale: added, never changed or removed (append-only, like audit_log).
drop trigger if exists receipt_links_no_change on receipt_links;
create trigger receipt_links_no_change before update or delete on receipt_links
    for each row execute function forbid_change();
