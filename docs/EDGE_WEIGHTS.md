# Edge weights: ingestion → Supabase → routing

How travel times for campus paths get from whoever measures them into the
router's A*. Code: `apps/authoritative/cmd/ingest`, `internal/ingest`,
`internal/edgeweights`. Schema: `supabase/migrations/20261106000000_edge_weights.sql`.

```mermaid
flowchart LR
    P[person / script] -- "POST /v1/observations<br/>JSON or CSV" --> I
    F["future input methods<br/>(robot telemetry, schedules…)"] -. "[]ingest.Input" .-> N
    subgraph I[ingest service :8095]
        H[HTTP API = manual input] --> N[Normalizer<br/>edges, names, units, times]
        N --> PL[Pipeline<br/>all-or-nothing]
    end
    PL -- "rpc ingest_edge_weights()" --> DB[(Supabase<br/>edge_weights<br/>edge_weight_observations)]
    DB -- "poll: revision > last applied" --> S[Syncer]
    S --> L[LiveGraph] --> A[A* routes]
```

## The model

- **Unit: seconds.** An edge's weight is how long it takes to traverse. Every
  input (`seconds`, `minutes`, `duration`, `weight`) is converted to seconds.
- **Edge identity: `graph_version` + `edge_id`.** `edge_id` is the index into
  the `edges` array of `internal/routing/data/campus_graph.npz`; `graph_version`
  is a hash of that graph's topology (`edgeweights.GraphVersion`). Regenerating
  the graph changes the version, and the router ignores weights recorded for
  another version instead of applying them to the wrong edges.
- **Spans.** `from`/`to` that aren't neighbours mean "the physically shortest
  path between them". The reported time is split across its edges in proportion
  to their length. The campus graph has ~1,450 edges of 5–14 px each, so spans
  between named locations ("DUC Dining" → "Tisch Park") are the practical way
  to enter data by hand.
- **Statuses.** `set` (a time), `blocked` (never route over it), `cleared`
  (remove the override; the router goes back to the graph's own weight).
  `set` and `blocked` can expire (`ttl` or `expires_at`).
- **Blocks never strand a location by accident.** Most buildings hang off the
  network by a short access path, so a span's shortest path starts and ends on
  one. A blocked span keeps those access edges open and blocks the stretch
  between them; the summary says how many it kept open. A block that would
  still leave a location unreachable (say, a long stretch that other buildings
  can only be reached through) is refused and names them. Add
  `"allow_cutoff": true` to block exactly the edges asked for anyway. The check
  looks at each block on its own, not combined with blocks already in effect.
- **Latest observation wins.** Each edge keeps the value with the latest
  `observed_at`, whatever order reports arrive in. A report older than the
  current value is recorded in history but doesn't change the edge
  (`edges_stale` in the response), unless the current value has expired.

## Running it

1. Apply the migration once: paste `supabase/migrations/20261106000000_edge_weights.sql`
   into the Supabase SQL editor. (`supabase db push` needs a Supabase CLI setup
   the repo doesn't have yet.)
2. Set `INGEST_API_TOKEN` in `deployments/.env` (`openssl rand -hex 24`).
3. Start it:

```bash
cd deployments && docker compose --profile ingest up --build ingest
# or natively, from apps/authoritative (reads .env there):
go run ./cmd/ingest
```

| Variable | Default | |
|---|---|---|
| `SUPABASE_URL`, `SUPABASE_SECRET_KEY` | required | Same project and secret key as authoritative. |
| `INGEST_API_TOKEN` | required | Bearer token for `/v1/*`, at least 16 characters. |
| `INGEST_ADDR` | `:8095` | |
| `CAMPUS_GRAPH_PATH` | `internal/routing/data/campus_graph.npz` | Must be the graph the router loads. |
| `SUPABASE_REST_URL` | `SUPABASE_URL` + `/rest/v1` | Override for a bare PostgREST in tests. |

The service is behind the compose profile `ingest`, so the production deploy
doesn't start it. To run it in production: add an `INGEST_API_TOKEN` secret to
the `prod` environment and to the `.env` step of `.github/workflows/deploy.yml`,
add `--profile ingest` to the deploy command, and give it a Caddy route (the
prod overlay keeps its port off the VM's public interface).

## API (manual input)

Every `/v1` request needs `Authorization: Bearer $INGEST_API_TOKEN`.

| | |
|---|---|
| `GET /healthz` | `{"status":"ok","graph_version":"…"}`, no token |
| `GET /v1/locations` | Location names usable as `from` / `to`, with their node ids |
| `POST /v1/observations` | JSON or CSV observations. `?dry_run` validates and shows the resolved edges without saving |

Query parameters: `dry_run` (bare or `true`/`false`), `source` and `submitted_by`
(for JSON these can also go in the body). Any other parameter is a 400, so a
typo like `?dryrun` can't turn a check into a real write.

An observation picks edges with **`edge_id`**, or **`from` and `to`** (node ids
or location names: case-insensitive, and a unique part such as `"kaldi"` works),
plus exactly one measure:

| Field | Meaning |
|---|---|
| `seconds`, `minutes` | Travel time |
| `duration` | `"90s"`, `"1m30s"`, `"1:30"`, `"1:02:03"` |
| `weight` | Router cost, which is seconds |
| `blocked: true` | Don't route over these edges (see "Blocks never strand a location" above) |
| `clear: true` | Remove the override |

Optional: `observed_at` (RFC 3339, defaults to now, at most 5 min in the future),
`ttl` (at least `1s`, counted from `observed_at`) or `expires_at` (RFC 3339),
`note`, and `allow_cutoff` for blocks.

```bash
curl -X POST http://localhost:8095/v1/observations \
  -H "Authorization: Bearer $INGEST_API_TOKEN" -H 'Content-Type: application/json' \
  -d '{"submitted_by": "george", "observations": [
        {"from": "DUC Dining", "to": "Tisch Park", "minutes": 4, "note": "timed on foot"},
        {"from": "Olin Library North", "to": "Graham Chapel", "blocked": true, "ttl": "3h"},
        {"edge_id": 812, "clear": true}]}'
```

CSV takes the same field names as a header row (any order, any subset; blank
rows are skipped), with `source` and `submitted_by` as query parameters:

```bash
curl -X POST 'http://localhost:8095/v1/observations?submitted_by=george' \
  -H "Authorization: Bearer $INGEST_API_TOKEN" -H 'Content-Type: text/csv' \
  --data-binary @weights.csv
# weights.csv
# from,to,minutes,blocked,note
# DUC Dining,Tisch Park,4,,timed on foot
# Olin Library North,Graham Chapel,,yes,construction
```

Responses:

- `200` with one entry per observation: its `observation_id`, `summary`, the
  resolved `edges` (with `weight_seconds`), `edges_written` and `edges_stale`.
- `422` when any observation is invalid. **Nothing is saved**; `problems` lists
  every bad one by `index` (and `line` for CSV), so fix them and resend.
- `400` malformed body, batch or query (bad JSON/CSV, no observations, more
  than 1,000, unknown parameter), `401` token, `413` body over 1 MiB, `415` not
  JSON or CSV.
- `502` Supabase rejected the write (the message says why, e.g. the migration
  isn't applied; resending won't help) or didn't confirm it (resend; if the
  first attempt did commit, history gets a duplicate row).

## In Supabase

| Object | What it holds |
|---|---|
| `edge_weights` | Current value per edge: `edge_id`, `node_a`/`node_b`, `status`, `weight_seconds`, `source`, `observed_at`, `expires_at`, `revision` |
| `edge_weight_observations` | Every normalized report: `summary` (e.g. `DUC Dining (node 90) → Tisch Park (node 10): 240s over 95 edges`), `edge_ids`, `submitted_by`, `note`, and the `raw` input (a CSV row as a JSON object of its cells) |
| `edge_weights_active` (view) | Overrides in effect now, with who reported them and why. Filter by `graph_version`: rows for older graph versions show up too |
| `ingest_edge_weights(payload)` | The only write path the service uses: one transaction per batch |

Only the service role can read or write these (RLS on, no policies, grants
revoked from `anon` and `authenticated`). A hand edit to `edge_weights` in the
dashboard still reaches the router: a trigger gives every insert and update a
new `revision`, under an advisory lock so revisions become visible in commit
order and a poller never skips one. Routers never see a delete, so deleting an
active override is refused: set its `status` to `cleared` (and `weight_seconds`
to null) instead. A cleared row can then be deleted.

## Routing side

```go
g, _ := routing.Load("internal/routing/data/campus_graph.npz")
live, _ := edgeweights.NewLiveGraph(g, edgeweights.LiveOptions{BaseSecondsPerPixel: secPerPx})
client, _ := edgeweights.NewClient(edgeweights.SupabaseRESTURL(os.Getenv("SUPABASE_URL")),
    os.Getenv("SUPABASE_SECRET_KEY"), nil)
syncer := edgeweights.NewSyncer(client, live, edgeweights.SyncOptions{Interval: 15 * time.Second})
if _, err := syncer.SyncOnce(ctx); err != nil { /* start with the file's weights, log it */ }
go syncer.Run(ctx)

res, err := live.AStar(src, dst) // safe while the syncer applies updates
```

- `LiveGraph` copies the graph's weights, applies rows under a lock, gives
  blocked edges an infinite weight, and returns edges to their base weight when
  an override is cleared or expires (expiry happens even if Supabase is down).
- **Base weights:** `campus_graph.npz` ships every weight as `1`, which isn't
  seconds. Set `BaseSecondsPerPixel` (seconds per pixel of edge length at the
  robot's normal speed) so un-reported edges get a time estimate in the same
  unit. Without it, routes compare reported seconds against placeholders.
- Nothing starts a `Syncer` yet; whichever service ends up owning routing should.

## Adding an input method

Convert the data to `[]ingest.Input` and call
`pipeline.Ingest(ctx, ingest.Batch{Source: "robot-telemetry", Inputs: inputs}, false)`.
Normalization, validation, history and the router update come for free. A
Kafka consumer of `robot-telemetry`, for example, would emit one Input per
traversed edge with `seconds` and `observed_at` from the robot's timestamps.
`source` shows up on every row, so methods can be told apart later.

## Tests

```bash
cd apps/authoritative && go test ./internal/... ./cmd/...   # unit tests
./scripts/test-edge-weights.sh                              # Postgres + PostgREST in Docker, real migration
```

The integration script applies the migration to a throwaway Postgres with
Supabase's roles and default grants, then runs the `integration`-tagged tests:
the SQL function's rules, permissions, and the full path from a JSON/CSV POST to
a changed A* route on the campus graph.
