-- Edge weights for the routing service.
--
-- The ingestion service (apps/authoritative/cmd/ingest) normalizes reports of
-- how long campus path edges take to traverse and writes them here through
-- ingest_edge_weights(). The routing service polls edge_weights for rows with a
-- revision above the last one it applied (internal/edgeweights.Syncer).
--
--   edge_weight_observations  every normalized report, kept as history
--   edge_weights              the current value per edge: what the router uses
--   edge_weights_active       readable view of the overrides in effect now
--
-- To remove an override, set its status to 'cleared' (that reaches the routers);
-- deleting an active row is refused, because routers never see deletes.
--
-- Edges are identified by graph_version + edge_id: edge_id is the index into
-- the edges array of apps/authoritative/internal/routing/data/campus_graph.npz,
-- and graph_version is a hash of that graph's topology, so weights recorded for
-- one version of the graph are never applied to another.
--
-- Apply by pasting this file into the Supabase SQL editor. (`supabase db push`
-- would also work once the repo has a Supabase CLI setup; it doesn't yet.)

create table public.edge_weight_observations (
  id             bigint generated always as identity primary key,
  graph_version  text        not null check (graph_version <> ''),
  source         text        not null check (source <> ''),
  submitted_by   text,
  status         text        not null check (status in ('set', 'blocked', 'cleared')),
  total_seconds  double precision check (total_seconds > 0 and total_seconds < 'Infinity'),
  from_node      integer     not null,
  to_node        integer     not null,
  edge_ids       integer[]   not null check (cardinality(edge_ids) > 0),
  summary        text        not null,
  note           text,
  observed_at    timestamptz not null,
  expires_at     timestamptz,
  received_at    timestamptz not null default now(),
  raw            jsonb       not null,
  check ((status = 'set') = (total_seconds is not null)),
  check (status <> 'cleared' or expires_at is null),
  check (expires_at is null or expires_at > observed_at)
);

comment on table public.edge_weight_observations is
  'Every normalized edge weight report (history). Written by ingest_edge_weights(); see edge_weights for current values.';
comment on column public.edge_weight_observations.source is 'Input method, e.g. manual.';
comment on column public.edge_weight_observations.total_seconds is 'Reported travel time for the whole span, when status = set.';
comment on column public.edge_weight_observations.edge_ids is 'Edges the report resolved to, in travel order.';
comment on column public.edge_weight_observations.raw is
  'The report as submitted (a CSV row as a JSON object of its non-empty cells).';

create index edge_weight_observations_received_at_idx
  on public.edge_weight_observations (received_at desc);

create sequence public.edge_weights_revision_seq;

create table public.edge_weights (
  graph_version   text        not null check (graph_version <> ''),
  edge_id         integer     not null check (edge_id >= 0),
  node_a          integer     not null,
  node_b          integer     not null,
  status          text        not null check (status in ('set', 'blocked', 'cleared')),
  weight_seconds  double precision check (weight_seconds > 0 and weight_seconds < 'Infinity'),
  source          text        not null check (source <> ''),
  observation_id  bigint      references public.edge_weight_observations (id) on delete set null,
  observed_at     timestamptz not null,
  expires_at      timestamptz,
  updated_at      timestamptz not null default now(),
  revision        bigint      not null,
  primary key (graph_version, edge_id),
  check (node_a < node_b),
  check ((status = 'set') = (weight_seconds is not null)),
  check (status <> 'cleared' or expires_at is null),
  check (expires_at is null or expires_at > observed_at)
);

comment on table public.edge_weights is
  'Current travel time per campus graph edge. The routing service polls it by revision.';
comment on column public.edge_weights.edge_id is 'Index into the edges array of the campus graph with this graph_version.';
comment on column public.edge_weights.node_a is 'Lower node id of the edge.';
comment on column public.edge_weights.node_b is 'Higher node id of the edge.';
comment on column public.edge_weights.status is 'set: weight_seconds applies; blocked: do not use the edge; cleared: use the graph file weight.';
comment on column public.edge_weights.weight_seconds is 'Seconds to traverse the edge, when status = set.';
comment on column public.edge_weights.expires_at is 'When the override stops applying; null = until replaced.';
comment on column public.edge_weights.revision is 'Increases on every write, in commit order. Pollers read rows above the last revision they applied.';

create index edge_weights_poll_idx on public.edge_weights (graph_version, revision);

-- Every insert or update of edge_weights, including a hand edit in the
-- dashboard, gets a fresh revision. The advisory lock is held until commit, so
-- writers take revisions one transaction at a time and they become visible in
-- revision order: a poller that reads "revision > last applied" never skips a
-- row that commits later with a lower revision.
create function public.edge_weights_stamp_revision()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  perform pg_advisory_xact_lock(7316044221109652003); -- reserved for edge_weights revisions
  new.revision := nextval('public.edge_weights_revision_seq');
  new.updated_at := now();
  return new;
end;
$$;

create trigger edge_weights_stamp_revision
  before insert or update on public.edge_weights
  for each row execute function public.edge_weights_stamp_revision();

-- Pollers only see rows, so a deleted override would stay applied in every
-- running router while new ones start without it. Active overrides must be
-- cleared instead; a cleared row can be deleted.
create function public.edge_weights_refuse_active_delete()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  if old.status <> 'cleared' then
    raise exception 'edge_weights: set status = ''cleared'' (and weight_seconds = null) instead of deleting edge % of graph %: routers never see deletes',
      old.edge_id, old.graph_version
      using hint = 'Clearing gets a new revision, which routers apply. A cleared row can then be deleted.';
  end if;
  return old;
end;
$$;

create trigger edge_weights_refuse_active_delete
  before delete on public.edge_weights
  for each row execute function public.edge_weights_refuse_active_delete();

-- Records a batch of normalized observations and updates edge_weights, in one
-- transaction. The most recently *observed* value wins, whatever order reports
-- arrive in, except that an override which has expired can be replaced by
-- anything. Returns, per observation, its id and how many edges it updated and
-- left alone because they hold a later observation.
--
-- payload: {"graph_version", "source", "submitted_by", "observations": [{
--   "status", "observed_at", "expires_at", "total_seconds", "from_node",
--   "to_node", "summary", "note", "raw",
--   "edges": [{"edge_id", "node_a", "node_b", "weight_seconds"}]}]}
create function public.ingest_edge_weights(payload jsonb)
returns jsonb
language plpgsql
set search_path = ''
as $$
declare
  v_graph_version text := payload ->> 'graph_version';
  v_source        text := payload ->> 'source';
  v_submitted_by  text := payload ->> 'submitted_by';
  obs             jsonb;
  v_obs_id        bigint;
  v_written       integer;
  results         jsonb := '[]'::jsonb;
begin
  if coalesce(v_graph_version, '') = '' or coalesce(v_source, '') = ''
     or jsonb_typeof(payload -> 'observations') is distinct from 'array' then
    raise exception 'ingest_edge_weights: payload needs graph_version, source and an observations array'
      using errcode = '22023';
  end if;

  for obs in select value from jsonb_array_elements(payload -> 'observations') loop
    insert into public.edge_weight_observations
      (graph_version, source, submitted_by, status, total_seconds, from_node, to_node,
       edge_ids, summary, note, observed_at, expires_at, raw)
    values (
      v_graph_version, v_source, v_submitted_by,
      obs ->> 'status',
      (obs ->> 'total_seconds')::double precision,
      (obs ->> 'from_node')::integer,
      (obs ->> 'to_node')::integer,
      array(select (e ->> 'edge_id')::integer from jsonb_array_elements(obs -> 'edges') as e),
      obs ->> 'summary',
      obs ->> 'note',
      (obs ->> 'observed_at')::timestamptz,
      (obs ->> 'expires_at')::timestamptz,
      coalesce(obs -> 'raw', 'null'::jsonb)
    )
    returning id into v_obs_id;

    insert into public.edge_weights as cur
      (graph_version, edge_id, node_a, node_b, status, weight_seconds, source,
       observation_id, observed_at, expires_at)
    select v_graph_version, e.edge_id, e.node_a, e.node_b, obs ->> 'status', e.weight_seconds, v_source,
           v_obs_id, (obs ->> 'observed_at')::timestamptz, (obs ->> 'expires_at')::timestamptz
    from jsonb_to_recordset(obs -> 'edges')
      as e(edge_id integer, node_a integer, node_b integer, weight_seconds double precision)
    on conflict (graph_version, edge_id) do update set
      node_a         = excluded.node_a,
      node_b         = excluded.node_b,
      status         = excluded.status,
      weight_seconds = excluded.weight_seconds,
      source         = excluded.source,
      observation_id = excluded.observation_id,
      observed_at    = excluded.observed_at,
      expires_at     = excluded.expires_at
    where cur.observed_at <= excluded.observed_at
       or (cur.expires_at is not null and cur.expires_at <= now());
    get diagnostics v_written = row_count;

    results := results || jsonb_build_object(
      'observation_id', v_obs_id,
      'edges_written', v_written,
      'edges_stale', jsonb_array_length(obs -> 'edges') - v_written);
  end loop;

  return jsonb_build_object('observations', results);
end;
$$;

create view public.edge_weights_active
with (security_invoker = true) as
select w.graph_version, w.edge_id, w.node_a, w.node_b, w.status, w.weight_seconds,
       w.source, o.submitted_by, o.summary, o.note, w.observed_at, w.expires_at, w.updated_at
from public.edge_weights w
left join public.edge_weight_observations o on o.id = w.observation_id
where w.status <> 'cleared' and (w.expires_at is null or w.expires_at > now());

comment on view public.edge_weights_active is
  'Edge weight overrides in effect right now, per graph_version, with who reported them and why.';

-- Only the service role (the secret key the Go services use) may read or write.
alter table public.edge_weight_observations enable row level security;
alter table public.edge_weights enable row level security;

revoke all on table public.edge_weight_observations, public.edge_weights, public.edge_weights_active
  from public, anon, authenticated;
revoke all on sequence public.edge_weights_revision_seq, public.edge_weight_observations_id_seq
  from public, anon, authenticated;
revoke all on function public.ingest_edge_weights(jsonb), public.edge_weights_stamp_revision(),
  public.edge_weights_refuse_active_delete()
  from public, anon, authenticated;

grant select, insert, update, delete on table public.edge_weight_observations, public.edge_weights to service_role;
grant select on table public.edge_weights_active to service_role;
grant usage, select on sequence public.edge_weights_revision_seq, public.edge_weight_observations_id_seq to service_role;
grant execute on function public.ingest_edge_weights(jsonb), public.edge_weights_stamp_revision(),
  public.edge_weights_refuse_active_delete() to service_role;

notify pgrst, 'reload schema';
