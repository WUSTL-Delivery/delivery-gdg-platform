-- The roles and default privileges of a Supabase project, so migrations can
-- be tested against plain Postgres + PostgREST (scripts/test-edge-weights.sh).
-- Supabase grants every API role access to new public objects and relies on
-- row level security; this does the same, so a migration's revokes are tested.
create role anon nologin noinherit;
create role authenticated nologin noinherit;
create role service_role nologin noinherit bypassrls;
create role authenticator login noinherit password 'authenticator';
grant anon, authenticated, service_role to authenticator;

grant usage on schema public to anon, authenticated, service_role;
alter default privileges in schema public grant all on tables to anon, authenticated, service_role;
alter default privileges in schema public grant all on sequences to anon, authenticated, service_role;
alter default privileges in schema public grant all on functions to anon, authenticated, service_role;
