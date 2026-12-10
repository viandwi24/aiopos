-- 0043: uploaded files (product photos and the business logo) and the storage quota (PAR-01).
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 onwards.
--
--   files                           one row per stored image: where the bytes are (storage_key, thumb_key), what they
--                                   are (content_type, size, pixels, sha256) and who sent them. Never deleted; a file
--                                   that is replaced or removed is archived (archived_at), its bytes stay until a
--                                   later clean-up release decides otherwise.
--   products.image_file_id          optional photo of a product (kind product_image).
--   business_settings.logo_file_id  optional logo of the business (kind logo).
--   business_settings.storage_quota_bytes  how many bytes of files the business may keep (assumption Q20: 500 MB).

create table files (
    id           uuid primary key,
    business_id  uuid        not null references businesses (id),
    kind         text        not null check (kind in ('product_image', 'logo')),
    storage_key  text        not null check (length(storage_key) between 1 and 300),
    thumb_key    text        not null check (length(thumb_key) between 1 and 300),
    content_type text        not null check (content_type in ('image/jpeg', 'image/png')),
    bytes        bigint      not null check (bytes > 0),
    thumb_bytes  bigint      not null check (thumb_bytes > 0),
    width        integer     not null check (width > 0),
    height       integer     not null check (height > 0),
    sha256       text        not null check (length(sha256) = 64),
    created_by   uuid,
    created_at   timestamptz not null default now(),
    archived_at  timestamptz,
    unique (business_id, id),
    unique (business_id, storage_key),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index files_business_created on files (business_id, created_at desc);
create index files_business_kind on files (business_id, kind) where archived_at is null;

-- A file is never deleted and its facts never change: only archived_at moves, from null to a time, once.
create function files_guard() returns trigger
    language plpgsql
    as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'files tidak boleh dihapus';
    end if;
    if new.id is distinct from old.id or new.business_id is distinct from old.business_id
        or new.kind is distinct from old.kind or new.storage_key is distinct from old.storage_key
        or new.thumb_key is distinct from old.thumb_key or new.content_type is distinct from old.content_type
        or new.bytes is distinct from old.bytes or new.thumb_bytes is distinct from old.thumb_bytes
        or new.width is distinct from old.width or new.height is distinct from old.height
        or new.sha256 is distinct from old.sha256 or new.created_by is distinct from old.created_by
        or new.created_at is distinct from old.created_at then
        raise exception 'files: hanya archived_at yang boleh berubah';
    end if;
    if old.archived_at is not null and new.archived_at is distinct from old.archived_at then
        raise exception 'files: berkas yang sudah diarsipkan tidak bisa diubah lagi';
    end if;
    return new;
end
$$;
create trigger files_guard before update or delete on files
    for each row execute function files_guard();

alter table files enable row level security;
alter table files force row level security;
create policy tenant_isolation on files
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table products add column image_file_id uuid;
alter table products add foreign key (business_id, image_file_id) references files (business_id, id);
create index products_image_file on products (business_id, image_file_id) where image_file_id is not null;

alter table business_settings add column logo_file_id uuid;
alter table business_settings add foreign key (business_id, logo_file_id) references files (business_id, id);
alter table business_settings add column storage_quota_bytes bigint not null default 524288000
    check (storage_quota_bytes > 0);

-- The composite foreign keys keep a file inside its business; these triggers keep its kind right: a product
-- shows a product_image, the settings show a logo, and neither may point at a file that was archived.
create function products_image_kind() returns trigger
    language plpgsql
    as $$
begin
    if new.image_file_id is not null
        and (tg_op = 'INSERT' or new.image_file_id is distinct from old.image_file_id) then
        if not exists (select 1 from files f where f.business_id = new.business_id and f.id = new.image_file_id
                       and f.kind = 'product_image' and f.archived_at is null) then
            raise exception 'products.image_file_id harus berkas foto produk yang aktif';
        end if;
    end if;
    return new;
end
$$;
create trigger products_image_kind before insert or update of image_file_id on products
    for each row execute function products_image_kind();

create function business_settings_logo_kind() returns trigger
    language plpgsql
    as $$
begin
    if new.logo_file_id is not null
        and (tg_op = 'INSERT' or new.logo_file_id is distinct from old.logo_file_id) then
        if not exists (select 1 from files f where f.business_id = new.business_id and f.id = new.logo_file_id
                       and f.kind = 'logo' and f.archived_at is null) then
            raise exception 'business_settings.logo_file_id harus berkas logo yang aktif';
        end if;
    end if;
    return new;
end
$$;
create trigger business_settings_logo_kind before insert or update of logo_file_id on business_settings
    for each row execute function business_settings_logo_kind();

-- A photo or logo that nothing shows any more is archived, so the storage page counts only what is in use.
-- Its bytes stay on disk until a later clean-up release; the row is kept for the audit trail.
create function products_image_release() returns trigger
    language plpgsql
    as $$
begin
    if old.image_file_id is not null and new.image_file_id is distinct from old.image_file_id then
        update files set archived_at = now()
        where business_id = old.business_id and id = old.image_file_id and archived_at is null
          and not exists (select 1 from products p where p.business_id = old.business_id
                          and p.image_file_id = old.image_file_id and p.id <> new.id);
    end if;
    return new;
end
$$;
create trigger products_image_release after update of image_file_id on products
    for each row execute function products_image_release();

create function business_settings_logo_release() returns trigger
    language plpgsql
    as $$
begin
    if old.logo_file_id is not null and new.logo_file_id is distinct from old.logo_file_id then
        update files set archived_at = now()
        where business_id = old.business_id and id = old.logo_file_id and archived_at is null;
    end if;
    return new;
end
$$;
create trigger business_settings_logo_release after update of logo_file_id on business_settings
    for each row execute function business_settings_logo_release();
