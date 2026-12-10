-- CORE-37 quick setup (onboarding): the progress of the guided setup, one row per business. Expand only.
-- Spec: docs/specs/onboarding-quick-setup.md ("Progres, lewati, kembali"). No row = not_started; the server
-- reports that without writing. The wizard only suggests and never removes anything, so nothing here is a
-- fact of the books: it is plain configuration, updated in place with `version` as an optimistic lock.
-- `answers` never holds a PIN, password or account number (the domain refuses those keys) and stays small
-- (the domain caps the compact JSON at 6 KB; this check counts jsonb::text, which adds spaces, so it is 16 KB). No guard trigger, so the seed wipe needs no change.

create table business_setup (
    business_id  uuid        primary key references businesses (id),
    status       text        not null default 'not_started'
                             check (status in ('not_started', 'in_progress', 'done', 'dismissed')),
    step         text        check (step is null or step ~ '^[a-z][a-z0-9_]{0,31}$'),
    subtype      text        check (subtype is null or subtype in (
                                 'warung_makan', 'kafe', 'restoran', 'jajanan', 'kue_roti', 'kelontong', 'grosir',
                                 'fashion', 'elektronik', 'kecantikan', 'toko_online', 'salon', 'laundry', 'bengkel',
                                 'jasa_lain', 'lainnya')),
    answers      jsonb       not null default '{}'
                             check (jsonb_typeof(answers) = 'object' and octet_length(answers::text) <= 16384),
    version      integer     not null default 1 check (version >= 1),
    started_at   timestamptz,
    completed_at timestamptz,
    updated_at   timestamptz not null default now()
);

alter table business_setup enable row level security;
alter table business_setup force row level security;
create policy tenant_isolation on business_setup
    using (business_id = app_business_id()) with check (business_id = app_business_id());
