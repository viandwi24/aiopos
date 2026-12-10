-- 0025: let background jobs that check every business (the daily stock balance check of ADR-0008)
-- learn which businesses exist before any business is known. Expand only; no role is created or
-- granted, so a non-superuser owner can run it (production migrates that way).
--
-- pos_app gets no way to read business rows of others:
--   * Policy business_scan applies only TO the migrating owner (the role that owns the tables and
--     the function below), FOR SELECT, and only while app.scan_businesses is 'on'. pos_app is a
--     different role, so it never applies to pos_app, whatever settings a connection sets.
--   * scan_business_ids() is SECURITY DEFINER, owned by that same owner, and switches the setting
--     on only for its own duration (set_config, put back before it returns; a function SET clause
--     on a custom setting needs a privilege a non-superuser owner lacks). It returns ids of businesses not deleted, nothing
--     else. PUBLIC may not execute it; pos_app may.
-- The work for each business then runs in tenant.Tx with app.business_id set, and RLS guards every
-- row it reads (docs/architecture/multitenancy.md section 3).

do $$
begin
    execute format(
        'create policy business_scan on businesses for select to %I using (current_setting(''app.scan_businesses'', true) = ''on'')',
        current_user);
end
$$;

create function scan_business_ids() returns setof uuid
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.scan_businesses', true);
begin
    perform set_config('app.scan_businesses', 'on', true);
    return query select b.id from public.businesses b where b.deleted_at is null order by b.id;
    perform set_config('app.scan_businesses', coalesce(prior, ''), true);
end
$$;

revoke all on function scan_business_ids() from public;
grant execute on function scan_business_ids() to pos_app;
