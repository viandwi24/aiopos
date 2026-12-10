-- Option groups (CORE-09) managed by the catalog service and served to devices, and the record
-- of product imports (CORE-10). Design: docs/specs/catalog.md.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0011.

-- Groups get an order of their own on the admin list; options already have one.
alter table modifier_groups add column sort integer not null default 0;

-- An option change is sent to devices as a change of its group; the column tells admins when.
alter table modifiers add column updated_at timestamptz not null default now();

-- Reading the options of a group, and the products that use a group (archiving a group tells
-- every product that uses it). Both start with business_id like every tenant index.
create index modifiers_group on modifiers (business_id, group_id, sort);
create index product_modifier_groups_group on product_modifier_groups (business_id, group_id);

-- One row per committed product import: who, which file (sha256), what came of it. A dry run
-- writes nothing. Rows are never updated or deleted.
create table product_imports (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    file_name       text not null,
    file_sha256     text not null,
    mode            text not null check (mode in ('all_or_nothing', 'valid_only')),
    total_rows      integer not null check (total_rows >= 0),
    created_count   integer not null check (created_count >= 0),
    updated_count   integer not null check (updated_count >= 0),
    skipped_count   integer not null check (skipped_count >= 0),
    error_count     integer not null check (error_count >= 0),
    outlet_id       uuid,
    created_by      uuid,
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
create index product_imports_recent on product_imports (business_id, created_at desc);

alter table product_imports enable row level security;
alter table product_imports force row level security;
create policy tenant_isolation on product_imports
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

create trigger product_imports_append_only
    before update or delete on product_imports
    for each row execute function forbid_change();
