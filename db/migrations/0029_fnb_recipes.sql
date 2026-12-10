-- Module fnb.recipes (MOD-03): bahan baku, resep per varian, and the ledger of ingredient stock.
-- Spec: docs/specs/modules/fnb-recipes.md. Module tables carry the prefix fnb_, business_id and RLS
-- (module-system.md section 3.1). Not mirrored in docs/architecture/schema.sql, like 0003 to 0010.
--
-- Quantities are whole numbers of the smallest unit (g, ml, pcs): no fractions, ever. Cost is whole
-- rupiah per 1000 units (cost_per_k), so Rp 120 per gram is 120000 and nothing needs a decimal.

create table fnb_ingredients (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    name          text        not null check (length(btrim(name)) between 1 and 80),
    unit          text        not null check (unit in ('g', 'ml', 'pcs')),
    cost_per_k    bigint      not null default 0 check (cost_per_k >= 0),
    min_qty       bigint      not null default 0 check (min_qty >= 0),
    -- on_hand is the sum of fnb_ingredient_movements, kept in the same transaction as each movement.
    on_hand       bigint      not null default 0,
    archived_at   timestamptz,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (business_id, id)
);
create unique index fnb_ingredients_name on fnb_ingredients (business_id, lower(name)) where archived_at is null;

create table fnb_recipes (
    business_id   uuid        not null references businesses (id),
    variant_id    uuid        not null,
    ingredient_id uuid        not null,
    qty           bigint      not null check (qty > 0),
    updated_at    timestamptz not null default now(),
    primary key (business_id, variant_id, ingredient_id),
    foreign key (business_id, variant_id) references product_variants (business_id, id),
    foreign key (business_id, ingredient_id) references fnb_ingredients (business_id, id)
);
create index fnb_recipes_ingredient on fnb_recipes (business_id, ingredient_id);

create table fnb_ingredient_movements (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    ingredient_id uuid        not null,
    outlet_id     uuid,
    qty_delta     bigint      not null check (qty_delta <> 0),
    reason        text        not null check (reason in
                    ('initial', 'receive', 'adjustment', 'opname', 'consume', 'void_return', 'refund_return')),
    ref_type      text        check (ref_type in ('order', 'refund')),
    ref_id        uuid,
    ref_line_id   uuid,
    note          text,
    created_by    uuid,
    created_at    timestamptz not null,
    recorded_at   timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, ingredient_id) references fnb_ingredients (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    -- Sales moves are keyed by their source line: a redelivered event writes nothing a second time.
    check ((reason in ('consume', 'void_return', 'refund_return')) = (ref_line_id is not null))
);
create unique index fnb_ingredient_movements_source
    on fnb_ingredient_movements (business_id, reason, ref_line_id, ingredient_id) where ref_line_id is not null;
create index fnb_ingredient_movements_history
    on fnb_ingredient_movements (business_id, ingredient_id, created_at desc, id);

create trigger fnb_ingredient_movements_append_only
    before update or delete on fnb_ingredient_movements
    for each row execute function forbid_change();

alter table fnb_ingredients enable row level security;
alter table fnb_ingredients force row level security;
create policy tenant_isolation on fnb_ingredients
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_recipes enable row level security;
alter table fnb_recipes force row level security;
create policy tenant_isolation on fnb_recipes
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_ingredient_movements enable row level security;
alter table fnb_ingredient_movements force row level security;
create policy tenant_isolation on fnb_ingredient_movements
    using (business_id = app_business_id()) with check (business_id = app_business_id());
