# Function development and publication

The current Functions authoring interface stores JavaScript-compatible module source and runs it in a restricted Node VM. It is not an arbitrary Node process, a TypeScript transpilation service, or the planned production Go/WASM compilation system.

## Write and validate a function

```js
export const config = { method: "POST" };
export default function handler(input, context) {
  return {
    project: context.project.id,
    name: context.helpers.call("string.trim", input.name),
    authenticated: context.auth.actor.authenticated
  };
}
```

Use a name matching `[A-Za-z][A-Za-z0-9_-]{0,63}`, source at most 256 KiB, and an exported config method of GET, POST, PUT or PATCH. The source preflight rejects host/network keywords and requires a default export. Actual module evaluation checks the default export is callable. Return a JSON object, array or null; scalar and malformed outputs are rejected. A validation pass does not mean execution will succeed.

In the admin, install/enable Functions and grant its declared capabilities, choose an active project, create a draft, validate and run with JSON input, then publish. Publication uses the method declared in source. Use the published route returned by the API; GET receives null input, other methods require JSON. The host derives project and authentication context. `context.helpers` exposes the allowlisted pure SDK helpers, not arbitrary imports or services.

## Permissions and safety

When Access Management is installed, authoring uses `functions.publish`, validation/run use `functions.invoke`, draft inspection uses `functions.inspect`, logs use `functions.logs`, and published calls use `functions.call`. The resource is the function name. Public callers require the public rule; user bearers require the actual verified user's rule. Invalid bearers never fall back to anonymous access.

The Node VM blocks imports and string/WASM code generation, imposes bounded evaluation and invocation deadlines and an outer subprocess deadline. VM isolation is not equivalent to an OS sandbox; do not advertise arbitrary untrusted code execution as production-safe. The Go/WASM runner primitives are separate and not wired as the authoring endpoint.

## Storage and operations

Drafts remain in `.local/function-drafts.json`. Execution logs use indexed `.local/function-logs.sqlite` with WAL; the legacy `.local/function-logs.json` is imported once transactionally and retained unchanged. Include both stores in backup/restore (use a SQLite-consistent backup or stop Brain first; do not copy only a live database file). The adapter is not yet a distributed version store. A published function now selects an immutable source, method, version and SHA-256 digest from its retained publication history (up to 128 distinct versions per function). Editing a draft does not change the live handler or HTTP method; publish a new version to change either. Publishing changed source with a version already pinned automatically allocates the next version above the highest retained publication. Identical source at the same version reuses its pin. The returned version is authoritative; existing pins are never overwritten. The 128-version history limit still applies. Public visibility can be revoked independently. Existing legacy public records are adopted from their first known source because historical bytes were not retained. Public execution fails closed if the durable publication is missing or corrupt. The runtime itself is still the host VM until distributed Functions migration. Logs record request ID, duration, status and workflow steps. Do not log or return secrets.

See the [HTTP command reference](http-api.md), [auth context](plugin-auth-context.md), and [function detail screen](admin-pages/function-detail.md).
\n## Project-first publication URLs\n\nPublished routes have the shape `/{project}/functions/{function_name}`, using the configured project slug when present. Publication and logs remain project-bound to the immutable ID; the previous `/public/{project_id}/{function_name}` URLs are deliberately removed. Deploy clients together with this breaking route change.\n
## Host-mediated plugin reads (operator sandbox tests)

`context.plugins.call(operation, payload)` returns a promise containing the authorized plugin's JSON response. Save the draft first with the explicit capability in its permissions. The host resolves the active exact plugin version in the same project and rechecks the operator's Functions invocation policy, plugin lifecycle, installation grants, resource policy and saved function permission. Only routes explicitly marked `function_read: true` in their manifest and backed by a strict read-only resource contract are admitted. The first supported operation is `files.metadata`; arbitrary operations, writes, nested delegation, caller-supplied project identity and public/user invocations are denied. No credentials or worker objects are exposed to source. The bridge is bounded to 16 calls and 256 KiB per frame within the existing execution deadlines. Node VM isolation is still not an OS security boundary.

Example: save a POST function with permissions `functions.invoke, files.metadata`, then test with `{"key":"images/avatar.png"}` using an operator allowed to read that exact key:

```js
export const config = { method: "POST" };
export default async function handler(input, context) {
  if (!input?.key) return { error: "File key is required" };
  return await context.plugins.call("files.metadata", { key: input.key });
}
```

This works in operator sandbox testing only; the public invocation endpoint deliberately does not inherit operator rights. Public/user delegation requires a separately designed caller policy and is not enabled by these grants.

## Cortex published execution

In managed Cortex development or explicitly configured production Cortex, published public/user functions run on an isolated Neuron with no local fallback. Publication source and HTTP method are pinned independently of drafts. The user-function runtime exposes pure helpers, trusted identity and the narrowly scoped published database bridge described below, but not operator-only plugin reads. Operator draft tests use the restricted scheduled bridge described below. Publication history is stored in the existing Brain-local function metadata file; this is not multi-host storage. Full regression verification is pending.

### Troubleshooting published calls

The development admin origin on port 3000 proxies the same public function path to Brain (default port 18082). Use the published method and JSON input where required. Do not send an operator session as a public user bearer. If Access Management is installed, an anonymous call needs an allow rule for principal `public`, the installed Functions plugin version, operation and capability `functions.call`, and the function name as resource. Explicit denies still win. Missing/private functions and denied callers return the same 404 to conceal protected routes. After successful admission, unavailable execution capacity returns 503, an execution deadline returns 504, and execution/result failures return 500 with a safe message. Inspect the authenticated function Logs and Neurons views for further diagnostics; no raw worker error is exposed to public callers.

## Scheduled operator draft bridge

In Cortex mode, operator draft tests also execute on an isolated Neuron; `await context.plugins.call(operation, payload)` and `await context.execute(operation, payload)` use the same host-authorized read-only bridge. Only saved permissions and manifest-opted-in read operations are eligible. The parent stays in its slot; the child needs another compatible free slot. With a single slot or saturated capacity, the call fails promptly rather than queueing indefinitely. Calls are bounded to 16 per draft execution and 256 KiB per direction, with one active call at a time and the parent deadline. Public functions cannot invoke the operator bridge; only the separate published database bridge is admitted. Legacy explicit runtime mode retains its old adapter. General function-to-function execution and deeper continuation trees are not implemented.


### Experimental single-use warm sandboxes (local macOS only)

Start a fresh local stack with:

```sh
BRAIN_DEV_WARM_FUNCTIONS=1 make dev WORKERS=10
```

Warm pools are enabled by default for managed local macOS development Neurons. Set `BRAIN_DEV_WARM_FUNCTIONS=0` to disable them. Linux and production remain cold. Each Neuron retains
at most one ready or starting sandbox for the last successfully executed
published function. The first call is cold. After a successful call, a fresh
sandbox may be started in the background. Subsequent requests can claim it
only after normal authorization and artifact digest verification, matching
the project, function resource, version, digest and operation. Transient
invocation IDs deliberately do not participate in this identity. The
process is never reused after invocation and does not receive request
inputs or credentials until claimed. Idle entries expire after 30 seconds.
Operator draft tests also use the local pool by default, retaining a draft sandbox for at most 30 seconds. Set `BRAIN_DEV_WARM_DRAFTS=0` to disable draft warming independently.
Drafts and published calls use distinct pool identities. Each draft call
still requires fresh operator authorization and receives a fresh invocation
context and host-call bridge. The pool does not execute the draft before
assignment. A disconnect or shutdown clears the pool. Burst traffic or a different function may still use the cold path.

To evaluate, publish a function and invoke its normal public HTTP route
sequentially, allowing enough time for replenishment. For initial smoke
testing use one Neuron, then compare identical traffic with ten Neurons.
For an opted-in draft test, repeatedly run the same unmodified source from
 the function editor. Look for the `warm sandbox hit` step in the execution details. Node
initialization stages are not counted in the warm request path. Pool
preparation still consumes CPU and memory; warm latency is not a measure
of total execution cost.

The authenticated `/_system/metrics` endpoint exports cumulative
`brain_cortex_function_stage_duration_seconds` histograms, including
`stage="cold neuron execution"` and `stage="warm neuron execution"`.
These describe successful profiled assignments, not all attempts.
For example:

```promql
histogram_quantile(0.95, sum by (le, stage) (
  rate(brain_cortex_function_stage_duration_seconds_bucket{stage=~"cold neuron execution|warm neuron execution"}[5m])
))
```

The macOS launcher marker records the host-observed shell preparation
boundary. The post-launcher readiness remainder includes Seatbelt, dynamic
loading, scheduling and acknowledgement overhead; it is **not** an exact
measure of Seatbelt itself. No isolation policy or CPU limit is relaxed.


## Local function performance benchmark

Use a disposable local project and a side-effect-free function. Enable a
dedicated metrics token in the terminal before starting Brain:

```sh
export BRAIN_METRICS_TOKEN="$(openssl rand -hex 32)"
BRAIN_DEV_WARM_FUNCTIONS=1 make dev WORKERS=10
```

In a second terminal export the same metrics token (do not commit it).
Publish the test function and use its actual declared method; GET is the
default, or pass `--method POST --data '{}'`. Run a paced workload followed
by an unpaced load test:

```sh
python3 scripts/benchmark-functions.py --requests 1000 --concurrency 10 --rate 30 --output warm-paced.json
python3 scripts/benchmark-functions.py --requests 1000 --concurrency 10 --output warm-saturated.json
```

For a cold baseline, restart Brain with `BRAIN_DEV_WARM_FUNCTIONS=0` and
repeat the same workload with separate output filenames. Run no unrelated
function traffic while measuring: Prometheus counters are cluster-wide.
The default 20 warm-up calls and one preflight call are excluded. HTTP
latency includes transport, scheduling, execution and synchronous log
persistence; Neuron duration metrics exclude Brain-side logging. Execution logs now append indexed SQLite records instead of rewriting a complete JSON history. Compare equivalent initial disposable state and do not delete real execution history.

For an operator draft test instead of publication, save the identical module
source to a local file, enable `BRAIN_DEV_WARM_DRAFTS=1` alongside the warm
pool, export a valid local operator session as
`BRAIN_BENCH_OPERATOR_TOKEN`, and pass
`--draft-source ./hello.mjs --data '{}'`. The runner reads the file once
and posts the unchanged source to the authenticated function-run endpoint.
Never use a production operator session. Public user tokens, when required,
use the separate `BRAIN_BENCH_USER_TOKEN` variable.

The report includes exact client p50/p95/p99, successful throughput, HTTP
status counts, and metrics-derived warm/cold counts and means. A rate
target is best effort, not a guaranteed open-loop arrival process when
all client threads are busy. Without the metrics token, the HTTP report
still works but warm hit rate is unavailable.

Managed macOS Neurons limit concurrent speculative warm starts to four per local cluster (override with `BRAIN_DEV_WARM_STARTS=1` through `8`). The limit applies only to background starts, never to foreground cold execution. A request can wait up to 75 ms for an already-in-flight matching refill before falling back to a fresh cold sandbox; no other artifact's refill is awaited. Logs and Prometheus include warm pool lookup/wait, Cortex admission wait and inclusive assignment time. Neuron stages are nested under assignment, rather than double-counted. The local scheduler still rejects unavailable capacity instead of enabling a new queue by default.

The benchmark also reads the local SQLite function log database after taking a sequence watermark following warm-up. It reports per-mode function-log percentiles and scheduler/sandbox stage percentiles even without a metrics token. Run from Brain's working directory, with the exact project ID and function name; avoid unrelated traffic to the same function. The log timings exclude the final log write and response overhead, so compare them with HTTP timings, not as interchangeable measurements.


## Reading both database stores in operator draft tests

Save the function with the permissions `functions.invoke`, `tables.read` and `database.records.read`. Both installed plugins must be ready and have the relevant operation, resource and operator grants. These permissions are independent; identical table names do not identify the same storage.

```typescript
export const config = { method: "GET" };
export default async function handler(input, context) {
  const legacy = await context.plugins.call("tables.read", { table: "test", limit: 25 });
  const relational = await context.plugins.call("database.records.list", { table: "test", limit: 25 });
  return { legacy: legacy.rows.map(entry => entry.row), relational: relational.rows };
}
```

Legacy table reads require an explicit limit of 1–100 and return indexed rows, a revision, total_rows and optionally next_offset. Supply next_offset unchanged as offset to continue. Relational lists use next_cursor as after. Legacy reads use the durable SQLite page adapter, never a caller-provided row snapshot. Both reads recheck the actual operator and saved function permission, and respect bridge call, deadline and response-size limits. This is operator draft access, not an anonymous/public legacy database bridge. Published native reads still use the separate caller-scoped permissions below.

## Published function database access

For scheduled Cortex/Neuron functions, configure the exact saved permission `database.published.read:test` and explicitly publish the function. For example:

```typescript
export const config = { method: "GET" };
export default async function handler(input, context) {
  const result = await context.plugins.call("database.records.list", { table: "test", limit: 100 });
  return result.rows;
}
```

The host maps `database.records.get` and `database.records.list` to the ordinary database published route for the original caller. The function never obtains operator credentials. The database installation must enable `publishedReads`, grant `database.published.read` on the exact table, and have a reviewed native PostgreSQL exposure. Access Management must allow the caller both `functions.call` on this function and the corresponding published database operation on this table. Anonymous callers require public exposure; authenticated callers require authenticated or owner exposure and a live session. No default gate is changed.

Exact grants are pinned with the published source and method; adding a grant absent from the pinned version requires republishing, and removing one from the current settings immediately denies further access. Re-enabling a previously pinned grant restores that existing scope. Old publication records without pinned grants deny database calls until explicitly republished. For operator draft testing, the separate `database.records.read` permission remains necessary.

Authenticated owner writes from POST, PUT or PATCH functions can stage one `database.records.insert`, `database.records.update` or `database.records.delete` with the matching `database.published.insert:test`, `database.published.update:test` or `database.published.delete:test` grant. They require a reviewed owner-write exposure, exact caller and installation grants, and both `publishedWrites` and `functionWrites`. The stage returns `{"staged":true}`; the write commits after valid function output and authorization rechecks, and the host returns a separate `database_transaction` receipt. The payload must use the existing optimistic version and idempotency contracts. Anonymous writes, arbitrary SQL, aggregate/bulk/transaction calls through this published bridge and legacy unscheduled execution are denied.

These are host-mediated operations, not unrestricted server-side SQL. The existing per-call payload and call-count limits apply. Durable publication metadata is still host-local; cross-host coordination and complete real-runtime integration verification remain release gates.


The function editor distinguishes permissions pinned in the active publication from newly saved permissions that require republishing and previously pinned permissions revoked in current settings. A pinned scope is not a guarantee of effective access: the host still checks installation gates, the caller's exact policy, and the reviewed PostgreSQL exposure. Operator execution logs include bounded, fixed database denial categories without returning raw SQL, arguments, credentials or worker error details to public callers.
