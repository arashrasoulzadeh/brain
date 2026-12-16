# Developer guide

Build and test project-scoped applications, plugins and functions. Begin with the local stack; then use the [HTTP contract](http-api.md), [SDK reference](sdk-reference.md), [plugin guides](plugin-guides/index.md) and [function runtime](functions-runtime.md) as implementation references.

For project-scoped score rankings, see the [Leaderboards API](plugin-guides/leaderboards.md).

## Quickstart

With Go 1.26.11, Python 3, Node.js 20.15+, npm and Make installed, install the locked Node dependencies once:

```bash
make setup
```

Start the complete stack in a single terminal:

```bash
make dev
```

This launches Brain, the Next.js admin and four independent local Neurons, each with one execution slot. The Neurons authenticate via loopback mutual-TLS Synapse gRPC and must pass the local OS-sandbox probe before connecting. The launcher waits for Brain's HTTP liveness endpoint (`/_system/livez`) before starting Next.js, avoiding connection-refused errors during a cold Go build or Neuron registration. Application readiness (`/_system/readyz`) is separate and can remain unavailable with zero workers. The supervisor watches Go, plugin/SDK, protocol, runtime scripts and admin source/configuration files (including newly created files). After a short debounce, it stops both service process groups (including managed Neurons), rebuilds Brain, waits for liveness, and relaunches Next.js. Failed builds leave the watcher running until the next edit, rather than endlessly restarting. Dependency directories, generated output, logs, SQLite and `.local` state are excluded; dependencies still require `make setup` if their lockfile changes. Existing immutable plugin version pins remain enforced by default: changed plugin source needs a new manifest version. For trusted local checkout edits only, opt into `BRAIN_DEV_RELOAD_PLUGINS=1 make dev` (or `BRAIN_DEV_RELOAD_PLUGINS=1 make dev server`). This requires managed loopback Cortex development, is rejected for production and legacy execution, and pins shared plugin bytes for each process generation instead of across generations. It preserves the existing SQLite database, project state, and durable release and project-specific artifact pins. Changed checkout code may run with existing local installation grants, so never use this option with untrusted source or production data. Release builds still require distinct immutable versions and normal capability review. Restart `make dev` manually after changing the supervisor itself or Makefile settings. Ctrl+C shuts down the managed stack.

```bash
make dev WORKERS=6 WORKER_SLOTS=2
make dev WORKERS=0
```

Open [the Neurons console](http://127.0.0.1:3000/_system/ui/workers) after signing in. The console reports the real scheduler snapshot, including connections, capacity, runtime profiles, heartbeats and current queue state. Managed development uses Cortex for manifest-selected plugin computation by default, with no legacy fallback when capacity is unavailable. The standalone TypeScript runtime remains a separate capability; published functions and operator draft tests use the isolated user-function runtime in Cortex mode.

For separate server/admin processes, use `make dev server` (Brain plus the same managed pool) and `make dev admin`. Use `WORKERS=0` to exercise control-plane recovery without execution capacity. For temporary comparison with the old worker adapter, explicitly select `BRAIN_DEV_PLUGIN_EXECUTION=legacy make dev`; production cutover is separate.

The Go server listens on `http://127.0.0.1:18082` and uses local SQLite storage at `.local/brain.sqlite`. The Next.js admin listens on `http://127.0.0.1:3000` and proxies to the server. Stop the stack or individually launched services with Ctrl+C. The local startup script supports `HTTP_ADDRESS`, `PROJECTS_FILE`, `OPERATOR_USERNAME` and `OPERATOR_SECRET` overrides. The admin supports `ADMIN_HOST`, `ADMIN_PORT` and `BRAIN_API_ORIGIN`, for example:

```bash
make dev server HTTP_ADDRESS=127.0.0.1:18090
make dev admin ADMIN_PORT=3100 BRAIN_API_ORIGIN=http://127.0.0.1:18090
```

Development requires no Docker on macOS or Linux. On macOS, `make dev server` selects the built-in Seatbelt (`/usr/bin/sandbox-exec`) worker adapter, with loopback-only HTTP, an allowlist of readable runtime/plugin paths, denied network access, and bounded heap/invocation time. This is a local-development adapter for trusted checkout code, not Linux-equivalent production isolation; Seatbelt's command-line interface is deprecated, and macOS does not enforce the same address-space or process limits. Startup fails closed if the adapter cannot run. On Linux (including WSL2), install bubblewrap and enable user namespaces; the Linux production sandbox is unchanged. Do not use the local script's default credentials in production.

Run the development checks:

```bash
GOCACHE=/tmp/brain-go-cache go test ./...
go vet ./...
go test -race ./tests/operator
npm ci
npm run lint:ts
npm run typecheck
npm run test:ts
(cd admin-nextjs && npm ci && npm run typecheck)
```

These commands do not start Docker. Use Docker/Compose only for an explicit PostgreSQL or release integration check.

## Current reference

Use the [HTTP API](http-api.md), [SDK reference](sdk-reference.md), [runtime configuration](runtime-operations.md), and [function authoring guide](functions-runtime.md). The client SDKs require an application-supplied transport; a generic user RPC HTTP endpoint is not mounted. SQLite is the current storage adapter, not PostgreSQL.

## Plugin contract

Every product capability is a TypeScript plugin:

```text
plugins/<plugin-id>/
  index.ts
  plugin.yaml
```

`plugin.yaml` is authoritative for title, description, version, routes, functions, capabilities, source files, imports, and plugin dependencies. Every source and runtime import must be declared. `index.ts` is the public boundary; cohesive modules own related responsibilities and reuse shared SDK helpers.

The Go host is intended to provide infrastructure only; existing product-specific SQLite compatibility adapters remain transitional. Keep product behavior in `plugins/<plugin-id>/`; keep Go host changes limited to shared infrastructure, lifecycle, permissions, storage primitives, worker supervision, and versioned contracts.

Example:

```yaml
id: notes
version: 1.0.0
host_api: 1
entrypoint: index.ts
source_files:
  - index.ts
imports:
  - ../sdk-typescript/src/index.js
capabilities:
  - notes.read
routes:
  - operation: notes.list
    function: listNotes
    capability: notes.read
```

## Shared boundaries

- Go: `internal/plugin/registry_*.go` separates lifecycle, catalog, permissions,
  invocation, storage, and worker management. Keep behavior in the owning module
  rather than adding another registry-wide helper.
- Persistence: bind a `RegistryStateStore` and an `InvocationStoragePlanner`
  during host setup. A planner must preserve the trusted request identity and
  prepare writes without performing them. The registry commits only after a
  successful worker response and a second authorization check. The existing
  SQLite product adapter is transitional; see [refactoring notes](refactoring.md).
- TypeScript: use the SDK route and host-context validation instead of resolving
  operations separately in each handler.
- Admin: use `app/lib/admin-api.ts` for session/request handling,
  `admin-navigation.ts` for visibility, and focused components for page rendering.
  The root page coordinates state and actions; do not duplicate console flows.
- Clients: enforce the host's project ID grammar before transport; this validation
  does not replace host authorization.

## Request flow

```mermaid
sequenceDiagram
  participant C as Client
  participant H as Go host
  participant B as Permission broker
  participant W as Plugin worker
  C->>H: project-scoped request
  H->>H: bind trusted project context
  H->>B: authorize route and capability
  B->>W: invoke declared operation
  W-->>B: result
  B->>H: recheck grant, lifecycle, version, credential
  H-->>C: scoped response
```

## TDD workflow

1. Read `AGENTS.md` and the active `.agents/phase-XX.md` guide.
2. Decompose affected plugin code before extending it.
3. Add one focused failing test under `tests/`.
4. Implement the smallest passing change.
5. Run focused tests, affected package tests, race tests, lint, and the full suite.
6. Update the relevant roadmap checkbox only after verification.
7. Update developer/admin docs and the newest-first per-commit changelog.
8. Commit one focused checkbox and push it.

## Safety boundaries

- Never authorize from client payloads, route parameters, object keys, or plugin-supplied project IDs.
- Keep all tests under top-level `tests/`.
- Keep secrets out of logs, fixtures, screenshots, and diagnostics.
- Validate project IDs before using them in generated HTML, URLs, storage keys, or other structured output.
- Use parameterized SQL and validated identifiers.
# Cross-cutting UI and API changes

Themes, UI kinds, API errors, warnings, informational messages, and toast behavior are project-wide contracts. Implement them in shared host/SDK/UI boundaries, then audit every plugin, function, class, API handler, admin page, client, manifest, and test fixture before marking the change complete. Keep one canonical response/message shape and add a cross-surface regression test.

## Shared TypeScript plugin SDK

Plugin manifests may select the allowlisted route helper `sdk.dispatch`:

```yaml
routes:
  - operation: files.metadata
    function: metadata
    helper: sdk.dispatch
    capability: files.metadata
```

The host validates the helper name and route capability, carries the helper into the execution descriptor, and checks the request's project, plugin, version, and declared operation before dispatch. The plugin exports `dispatchRoute` from its entrypoint. Use `createRouteDispatcher` for named domain handlers or `createOperationRoutes` for several operations with the same implementation boundary. For a handler that needs the host-validated RPC context (such as Auth), select `helper: sdk.request` and export `dispatchRequest` built with `createRequestDispatcher`. Unknown helpers and handlers are rejected; YAML cannot import arbitrary modules or execute expressions. Existing routes without a helper continue to use their existing dispatch behavior.

Use the SDK at `plugins/sdk-typescript/src/index.ts` for common string validation, project-partitioned in-memory maps, bounded retries, timeouts, and commit-time grant checks. Functions uses the same helpers. A project map is not an authorization mechanism; host-authenticated context and the permission broker remain authoritative. A timeout does not cancel the underlying task; worker supervision enforces execution limits.

Keep cohesive operations in one domain module, remove unused wrapper files, update the manifest's source and import lists, and retain tests under the top-level `tests/` directory.

### Declarative response routes

Use `helper: sdk.response` for routes that only validate input and map a response. Declare `response.input` as an ordered list of fields with `name`, `type: string|value`, optional `trim`, string `default`, and `required` with an `error` message. Declare `response.output` as scalar constants or references such as `$input.name`. Missing value fields become null. The host validates the bounded schema; the worker rejects unknown references and applies the same project/operation checks as custom handlers. This helper cannot execute arbitrary expressions or perform writes. Keep authorization, storage and other side effects in trusted host APIs or custom handlers. Functions invoke/publish use this helper; their direct TypeScript exports remain for compatibility.

### Compact plugin domains

Prefer a small number of cohesive domain modules (accounts/sessions, compiler/invocation, schema/records, directory/gameplay, etc.) rather than a file per method. Import public plugin APIs through `index.ts`; individual source paths are internal. Use `createResourceRequest` for repeated resource-specific RPC request builders, `createFixedWindowLimiter` for in-memory rate policies, and `validateBoundedInteger` / `requireAllowedValues` for shared validation. These helpers do not authorize a request. Preserve the host project, capability, and commit boundaries. The manifest inventory test checks that every TypeScript source is declared, and the existing contract and behavioral tests continue to exercise the exported APIs.

### Project-bound functions and observation hooks

New worker functions use `helper: sdk.context` and the signature
`(context: PluginContext, input: unknown)`. The host resolves the active project
and injects its read-only projection (`context.project.id`, `context.project.active`),
the authenticated plugin/version, execution operation, and observation API.
Use `requireProjectInput(context, input)` for object input validation. The
older dispatch helpers receive the same context at the worker boundary;
request serializers and pure domain utilities are not authorization boundaries.

Declare the publisher's event schema:

```yaml
events:
  - name: connected
    fields:
      roomId: string
      reconnected: boolean
```

Publish only after a real domain action succeeds:

```ts
context.plugins.observe.fire("connected", { roomId, reconnected: false });
```

The host supplies the publisher identity, project and stable event ID. The
subscriber declares its own grant and handler, with no source-code import of
the publisher:

```yaml
capabilities:
  - observe.rooms.connected
observe:
  - plugin: rooms
    event: connected
    function: observeRoomConnected
    capability: observe.rooms.connected
    persist: true
```

The handler receives its own trusted context and an `Observation<T>` containing
the publisher plugin, version, event, project, ID and typed payload. Persisted
receipts are optional; do not recursively fire from observer handlers. Event
fields must be bounded scalar values, exactly match the schema and exclude
credentials, raw file contents and arbitrary records. `source: host` is reserved
for successful trusted host effects such as dashboard lifecycle actions and
function publication. `host.admin` routes are not worker-callable.

The SQLite adapter commits durable plugin writes and observation queue inserts
in one transaction; the host drains committed events asynchronously with
bounded retries and reauthorization. A subscriber must handle possible duplicate
delivery using the event ID. The queue is single-host, not a distributed
exactly-once mechanism. In-memory actions and existing host lifecycle/function
writes still enqueue after their commit, without an atomic outbox guarantee.
For scheduling and workflow libraries use the `bindProjectSchedule`,
`bindProjectTriggers`, `bindProjectJobLeases` and `runProjectWorkflow` helpers.
These bindings do not themselves implement a production job runner.

## Rooms, games and PvP boundaries

- `rooms` owns room lifecycle, membership, connection tickets, generic room results and room observations. It has no game-mode exports.
- `games` owns mode-specific state, rules, commands, outcome detection and adapters. Import Tic-Tac-Toe from `plugins/games/index.ts`; the project-bound `games.modes` route lists available modes.
- `pvp` exposes reusable turn rotation, deadlines, pause/resume, revision-checked commands, replay, deduplication, membership checks and private views. Its `pvp.describe` route reports the supported primitives. The pure implementations are in the trusted SDK (`src/pvp.ts`) so isolated game workers do not import sibling plugin files. These helpers are not a substitute for host-authenticated context, actor grants or durable state.

Existing room HTTP operations and events are unchanged. The two new discovery routes require their own capabilities. Game mechanics are local TypeScript APIs, not a new network-accessible match service. Add new game modes in `games` without modifying `rooms` or copying PvP primitives.
\n## Project-first HTTP and manifest routing\n\nRoutes are not registered by product Go code. Add `mount: /rooms` and `routes[].method`, `routes[].path`, and `routes[].auth` to `plugin.yaml` alongside existing `operation`, `function`, and `capability`; the host mounts `/{project}{mount}{path}`. Valid methods are GET, POST, PUT, PATCH and DELETE, and authentication is explicit (`operator` or `public`). All unprefixed paths, encoded traversal, unknown projects and conflicting client project identities are rejected. The immutable project ID from host context (not a supplied URL slug) owns storage, grants, worker calls and observations. Plugin route availability follows installed, enabled, ready, non-draining project versions and promoted versions. `/_system` is only for host control plane and probes. New project creation can provide `name`, unique `slug` and `values` settings; `project.configure` updates metadata, never the immutable ID.\n
For field-by-field YAML validation and worker-authentication details, see [Plugin HTTP manifest routes](plugin-manifest.md).


The explicitly enrolled Linux Cortex server and Neuron CLI require a matching runtime-source digest and leaf-certificate enrollment. See the administrator guide for environment variables and command flags. Development's ephemeral certificate mode is separate; production startup never implicitly selects that mode or falls back from configured Cortex.

## Relational database release candidate

The opt-in native database plugin is separate from the SQLite Tables compatibility API. See [the rollout guide](database-redesign.md) and [plugin contract](plugin-guides/database.md). Do not use the candidate as a public application data API until exposure and release gates pass.

## Unified Router (HTTP API, MCP, and CLI)

All host control-plane operations and manifest-declared plugin routes execute through one shared transport-neutral router (`internal/router`). Three thin presentation layers share that single router, enforcing identical authentication, project scoping, and explicit confirmation rules:

- **HTTP API (`internal/app`)**: Existing REST endpoints (`/_system/admin/*`, `/{project}/admin/*`, `/{project}/{resource...}`), plus unified router endpoints (`GET/POST /_system/router/{operations,dispatch}`, `GET/POST /{project}/router/{operations,dispatch}`).
- **MCP (`internal/mcp`)**: JSON-RPC 2.0 (`initialize`, `ping`, `tools/list`, `tools/call`) over both Streamable HTTP (`POST /_system/mcp`, `POST /{project}/mcp`) and stdio (`brain mcp [--project <id>] [--server <url>]`).
- **CLI (`internal/cli`, `cmd/brain`)**: `brain ops` (operation discovery table or `--json`), `brain call <operation> [--project <id>] [--input '<json>'] [--confirm] [--server <url>]`, and `brain mcp`. Both CLI and MCP support in-process dispatch and remote forwarding via `--server` / `BRAIN_URL`.
