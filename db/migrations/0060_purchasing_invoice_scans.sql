-- 0060 (PAR-22): module inventory.purchasing, invoice from a photo or PDF. Expand only.
-- Spec: docs/specs/modules/inventory-purchasing.md ("Faktur dari foto"). Not mirrored in docs/architecture/schema.sql,
-- like 0003 to 0059.
--
-- One row per uploaded supplier invoice. The bytes live in the object store under storage_key (the same store as the
-- product photos, docs/specs/platform.md "Penyimpanan berkas"), never in the table. An image is decoded and written
-- again by the server (EXIF gone, pixel limit); a PDF is kept as sent and is never rendered by the server.
--
-- The text reader (an adaptor behind INVOICE_AI_PROVIDER; only a mock is built) returns a draft in `result`. That
-- column is what the provider said and is never edited; `lines` is the working copy the owner reviews and maps to
-- items. Reading and mapping write no stock and no document: only a human pressing "Buat draf pembelian" creates a
-- draft purchase order (status draft, still no stock), after which the scan is 'converted' for good.

create table purchasing_invoice_scans (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    -- ready: read and waiting for review. failed: the reader gave nothing. converted: a draft purchase order was
    -- made from it (order_id). discarded: the owner dropped it.
    status        text        not null check (status in ('ready', 'failed', 'converted', 'discarded')),
    provider      text        not null check (length(provider) between 1 and 30),
    -- Only shown back to the owner; never used as a path.
    file_name     text        check (file_name is null or length(file_name) <= 200),
    content_type  text        not null check (content_type in ('image/jpeg', 'image/png', 'application/pdf')),
    storage_key   text        not null check (length(storage_key) between 1 and 300),
    thumb_key     text        check (thumb_key is null or length(thumb_key) between 1 and 300),
    bytes         bigint      not null check (bytes > 0),
    thumb_bytes   bigint      not null default 0 check (thumb_bytes >= 0),
    width         integer     check (width is null or width > 0),
    height        integer     check (height is null or height > 0),
    sha256        text        not null check (length(sha256) = 64),
    supplier_text text        check (supplier_text is null or length(supplier_text) <= 200),
    invoice_no    text        check (invoice_no is null or length(invoice_no) <= 60),
    invoice_date  date,
    result        jsonb       not null default '{}',
    lines         jsonb       not null default '[]',
    supplier_id   uuid,
    order_id      uuid,
    error         text        check (error is null or length(error) <= 300),
    created_by    uuid,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    converted_at  timestamptz,
    unique (business_id, id),
    unique (business_id, storage_key),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, order_id) references purchase_orders (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index purchasing_invoice_scans_list on purchasing_invoice_scans (business_id, status, created_at desc);
create index purchasing_invoice_scans_sha on purchasing_invoice_scans (business_id, sha256);
create unique index purchasing_invoice_scans_order on purchasing_invoice_scans (business_id, order_id)
    where order_id is not null;

-- A scan is never deleted. What was uploaded never changes; a converted or discarded scan is final.
create function purchasing_invoice_scans_guard() returns trigger
    language plpgsql
    as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'purchasing_invoice_scans tidak boleh dihapus';
    end if;
    if new.id is distinct from old.id or new.business_id is distinct from old.business_id
        or new.provider is distinct from old.provider or new.content_type is distinct from old.content_type
        or new.storage_key is distinct from old.storage_key or new.thumb_key is distinct from old.thumb_key
        or new.bytes is distinct from old.bytes or new.thumb_bytes is distinct from old.thumb_bytes
        or new.sha256 is distinct from old.sha256 or new.result is distinct from old.result
        or new.created_by is distinct from old.created_by or new.created_at is distinct from old.created_at then
        raise exception 'purchasing_invoice_scans: berkas dan hasil bacaan tidak boleh diubah';
    end if;
    if old.status in ('converted', 'discarded') then
        raise exception 'purchasing_invoice_scans: faktur yang sudah dibuat pembelian atau dibuang tidak bisa diubah lagi';
    end if;
    if new.status = 'converted' and (new.order_id is null or new.converted_at is null) then
        raise exception 'purchasing_invoice_scans: status converted butuh order_id dan converted_at';
    end if;
    return new;
end
$$;
create trigger purchasing_invoice_scans_guard before update or delete on purchasing_invoice_scans
    for each row execute function purchasing_invoice_scans_guard();

alter table purchasing_invoice_scans enable row level security;
alter table purchasing_invoice_scans force row level security;
create policy tenant_isolation on purchasing_invoice_scans
    using (business_id = app_business_id()) with check (business_id = app_business_id());
