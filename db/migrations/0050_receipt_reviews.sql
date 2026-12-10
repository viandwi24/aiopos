-- 0050: receipt reviews (PAR-10, docs/specs/receipts.md "Ulasan"). Expand only.
-- Not mirrored in docs/architecture/schema.sql, like 0003 onward.
--
-- A buyer who opens a digital receipt may leave 1 to 5 stars and a short remark. The review is anonymous (no
-- name, no phone number; "nickname" is whatever the buyer types) and is bound to the paid order behind the
-- receipt token: one review per order, whichever of its tokens was used. A review is a fact: it is never
-- deleted or edited. The owner may only hide one from the summary (hidden_at, with a reason; the audit log
-- records who), and the guard below lets exactly that one change through.

alter table business_settings add column if not exists receipt_reviews_enabled boolean not null default false;

create table receipt_reviews (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    rating        smallint    not null check (rating between 1 and 5),
    comment       text        not null default '' check (char_length(comment) <= 500),
    nickname      text        not null default '' check (char_length(nickname) <= 40),
    created_at    timestamptz not null default now(),
    hidden_at     timestamptz,
    hidden_reason text check (hidden_reason is null or char_length(hidden_reason) between 3 and 200),
    hidden_by     uuid,
    unique (business_id, id),
    -- One review per order: the second attempt hits this and the service answers 409.
    unique (business_id, order_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, hidden_by) references memberships (business_id, id),
    -- A hidden review always says when and why.
    check ((hidden_at is null) = (hidden_reason is null))
);
create index receipt_reviews_list on receipt_reviews (business_id, created_at desc, id);
create index receipt_reviews_rating on receipt_reviews (business_id, rating) where hidden_at is null;

alter table receipt_reviews enable row level security;
alter table receipt_reviews force row level security;
create policy tenant_isolation on receipt_reviews
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- Never deleted; the only update allowed is hiding a visible review (hidden_at, hidden_reason, hidden_by).
create or replace function receipt_reviews_guard() returns trigger
    language plpgsql as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'receipt_reviews rows are never deleted' using errcode = 'P0001';
    end if;
    if old.hidden_at is not null then
        raise exception 'a hidden review stays hidden' using errcode = 'P0001';
    end if;
    if (new.id, new.business_id, new.order_id, new.rating, new.comment, new.nickname, new.created_at)
        is distinct from (old.id, old.business_id, old.order_id, old.rating, old.comment, old.nickname, old.created_at) then
        raise exception 'a review can only be hidden, not edited' using errcode = 'P0001';
    end if;
    return new;
end $$;

create trigger receipt_reviews_guard before update or delete on receipt_reviews
    for each row execute function receipt_reviews_guard();
