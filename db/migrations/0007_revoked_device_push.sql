-- Push from a revoked device (CORE-04, issue #72): the mutations are kept for the owner to review,
-- not applied. Design: docs/specs/devices.md, docs/architecture/offline-sync.md.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0006.

-- The receipt says where the mutation came from; its result stays 'needs_review' while it is held.
alter table sync_receipts add column from_revoked_device boolean not null default false;

-- A tenant table points at its parent with business_id on both sides (see the isolation tests).
alter table sync_receipts add constraint sync_receipts_business_mutation_key unique (business_id, mutation_id);

-- The mutation itself, kept until the owner decides. 'accepted' means the owner chose to apply it
-- (the receipt then shows what the handler answered); 'rejected' means it will never be applied.
create table sync_held_mutations (
    mutation_id  uuid primary key,
    business_id  uuid not null references businesses (id),
    device_id    uuid not null,
    device_seq   bigint not null,
    type         text not null,
    created_at   timestamptz not null,
    actor_id     uuid not null,
    approved_by  uuid,
    payload      jsonb not null,
    status       text not null default 'held' check (status in ('held', 'accepted', 'rejected')),
    received_at  timestamptz not null default now(),
    resolved_at  timestamptz,
    resolved_by  uuid,
    foreign key (business_id, mutation_id) references sync_receipts (business_id, mutation_id)
);
create index sync_held_by_device on sync_held_mutations (business_id, device_id, device_seq) where status = 'held';

alter table sync_held_mutations enable row level security;
alter table sync_held_mutations force row level security;
create policy tenant_isolation on sync_held_mutations
    using (business_id = app_business_id())
    with check (business_id = app_business_id());
