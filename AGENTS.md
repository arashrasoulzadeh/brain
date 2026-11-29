# Agent instructions

## Project

This repository is building a Go multi-tenant mobile backend. The complete product context is in [plan.md](plan.md); [todo.md](todo.md) is the single active executable checklist for backend, admin, clients and release.

## Plugin-first architecture law

## Cross-cutting change law

- A requested theme, visual kind, message format, error response, warning, info message, toast, status, or UI behavior is a project-wide contract change—not a local-file change.
- Before declaring such a change complete, audit and update every affected API handler, shared host contract, SDK helper, plugin manifest, plugin function, plugin class, admin page, client surface, and test fixture.
- Shared behavior must be implemented once at the lowest appropriate boundary, then consumed by every plugin, function, class, API, and UI surface. Do not leave parallel legacy formats or local exceptions.
- Add a cross-surface regression test or contract test proving that all layers use the same format and behavior. A focused test for one plugin or page is insufficient.
- Completion reports must list the audited surfaces and explicitly identify any intentionally excluded surface.

- Core host infrastructure is limited to transport, project isolation, configuration, lifecycle, permission brokering, storage primitives, worker supervision, and shared contracts.
- Every user-facing or product capability must be implemented as a separate TypeScript plugin under `plugins/<plugin-id>/`.
- Go is reserved for the host infrastructure; no plugin implementation may be written in Go.
- Do not add auth, files, tables, subscriptions, rooms, matchmaking, analytics, workflows, dashboard features, or client-facing product behavior directly to the core host.
- Every plugin must have a manifest, implementation, focused tests, permissions, configuration schema, developer notes, and administrator notes.
- Each plugin may contain multiple TypeScript files, but every file must be listed in `plugin.yaml` `source_files`; do not add plugin-local `package.json` or README files. `index.ts` is the public export/bootstrap boundary; tiny cohesive plugins may keep their implementation there.
- Keep one cohesive responsibility per module; related functions and methods may share a file. Classes with unrelated responsibilities are prohibited. Shared logic must be imported from the SDK or an explicitly declared plugin-local shared file.
- Plugin implementations must stay clean and readable: audit all plugins for repeated request builders, validation helpers, handlers, and contracts; move genuinely shared behavior into `plugins/sdk-typescript/src/` and keep plugin `index.ts` focused on product behavior.
- TypeScript lint is mandatory: run `npm run lint:ts` with typecheck and tests; lint failures block a checkbox or phase gate.
- Apply SOLID and DRY across plugins: one responsibility per service/helper, explicit boundary interfaces, and no duplicated generic validation, request, or handler logic.
- In each TypeScript source file, keep imports, types, constants, and other file-level variables first; place classes next; place standalone functions after classes, with class fields before methods. Use descriptive domain names instead of ambiguous names.
- `plugin.yaml` is authoritative for plugin title, description, version, routes, function names, capabilities, extension points, and configuration; TypeScript must not duplicate manifest metadata or route allowlists.
- `plugin.yaml` is also the import boundary: declare every plugin source file in `source_files`, every runtime/module import in `imports`, and every plugin-to-plugin dependency in both `dependencies` and `plugin_imports`; the host must reject undeclared files, imports, or plugin dependencies before execution.
- Manifest lists must use block YAML sequences (`source_files:`/`imports:`/`plugin_imports:` followed by `-` entries), never inline flow lists; this keeps diffs readable and makes generated/automated edits safe.
- The host discovers YAML routes and denies undeclared operations or capability mismatches before invoking a plugin function. Documentation is generated from the YAML contract. Routes may opt into the allowlisted `helper: sdk.dispatch` (payload) or `helper: sdk.request` (host-validated RPC) to invoke a named operation through the plugin's SDK dispatcher; unknown helpers and undeclared routes are rejected. Use `helper: sdk.response` for bounded input validation and response mapping without a custom worker handler; never use declarative mapping to authorize requests or perform side effects.
- TypeScript plugins communicate with the Go host through the versioned RPC contract and may not bypass the permission broker or project boundary.
- Plugins remain dynamically replaceable: version, enable, disable, promote, rollback, drain, and remove them through host lifecycle contracts.
- All tests for every layer—unit, contract, API, admin, plugin, integration, and end-to-end—must live under the top-level `tests/` directory. Never add test files beside implementation packages.
- Preserve test package boundaries under `tests/<area>/`, and run the full suite with `go test ./...` after moves.

## How to work

1. Read this file and the relevant `.agents/phase-XX.md` file.
2. Select the first applicable unchecked item in the Backend section of `todo.md`; move to Admin and Clients after backend release gates pass or the user explicitly changes priority. Historical phase guides are reference material, not independent task queues.
3. Inspect existing code before editing. Preserve unrelated user changes.
4. Write one focused failing test first.
5. Implement the smallest change that passes it.
6. Run the focused test, then the affected package tests.
7. Remove the matching TODO from `todo.md` only after verification.
8. Commit the completed checkbox as a small, focused commit directly on `main`.
9. Push directly to the configured remote's `main` branch and confirm the push succeeded. Do not create a pull request unless the owner explicitly requests one.
10. Report the commit, push result, changed files, tests run, and next smallest step.

## Non-negotiable boundaries

- Every request, job, socket, worker, file, function, and database operation carries a project identity.
- Project identity is host-authenticated execution context, never authorization data supplied by a plugin, script, or client. Request builders may serialize fixture input, but production handlers must receive and enforce the host context before invoking business functions.
- Never authorize from a request builder's project ID, payload, route parameter, or object key; rebind identity from the host context and reject mismatches.
- Production broker commits must use a single-use invocation credential bound to the originally authorized `HostCall`; raw host-call commits are test-only.
- Every plugin security change requires a deep audit of project binding, authorization, replay/idempotency, input/path validation, network targets, secret handling, and manifest boundaries, with a regression test for each finding before the plugin is considered complete.
- Every plugin source module has one cohesive responsibility. Prefer the shared SDK and manifest-selected helpers to repetitive per-operation wrappers. Declare all remaining modules in `plugin.yaml`.
- Use SDK resource request factories, bounded validation and rate-limit primitives instead of copying their implementations. Do not create a file per route or class unless it has an independent responsibility.
- Consolidate related operations into cohesive domain modules rather than mechanically creating one file per callable. Keep unrelated responsibilities separate and avoid duplicating SDK behavior.
- Never trust project IDs, plugin grants, room membership, or caller permissions from client input.
- Recheck lifecycle, grants, versions, and idempotency at commit time.
- Keep operator sessions separate from end-user sessions.
- Keep secrets out of logs, images, client bundles, fixtures, and diagnostics.
- Use parameterized SQL and validated identifiers.
- Do not add broad dependencies or infrastructure before a focused test requires them.
- Do not mark a task complete without a reproducible verification command.
- Do not mark a checkbox complete without committing and pushing its verified change.
- Keep one checkbox's implementation in one commit when practical; do not mix unrelated work.
- After the final checkbox in a phase, run the phase exit gate, commit its result, and push again if the gate creates changes.
- After every phase, update `CHANGELOG.md`, `docs/developers.md`, and `docs/admins.md` with the verified work, operator impact, limitations, and next phase.
- Treat the phase documentation update as part of the phase exit gate; do not declare a phase complete without it.
- Changelog entries must be newest first.
- Changelog entries must be separated per commit and include the commit hash and subject.
- Changelog entries must include the commit date and time in ISO 8601 format (UTC).

## Coding defaults

- Prefer small packages with explicit interfaces at boundaries.
- Keep transport adapters thin and business decisions in testable services.
- Use controlled clocks for expiry, retries, leases, drain windows, and schedules.
- Make retries idempotent and bounded.
- Use real PostgreSQL or Compose tests when behavior depends on transactions, roles, row policies, or queues.
- Keep worker, compiler, runner, and gameplay work outside unrelated request paths.

## Local development

- Do not run Docker or Docker Compose during ordinary local development.
- Use an in-process test server and SQLite for fast local unit and integration tests where PostgreSQL-specific behavior is not under test.
- Keep PostgreSQL and Compose checks as explicit CI, release, or opt-in integration checks.
- Do not replace PostgreSQL-specific tests involving roles, row-level security, migrations, locks, or transactions with SQLite; mark those tests as PostgreSQL integration tests.
- Document any command that requires Docker before running it.

## Phase routing

Read only the relevant short guide before coding:

- [Phase 00](.agents/phase-00.md) foundation
- [Phase 01](.agents/phase-01.md) projects and plugins
- [Phase 02](.agents/phase-02.md) arena
- [Phase 03](.agents/phase-03.md) app data and auth
- [Phase 04](.agents/phase-04.md) functions and turns
- [Phase 05](.agents/phase-05.md) plugin lifecycle and UI
- [Phase 06](.agents/phase-06.md) clients and release

## Completion format

End each coding task with:

- Outcome
- Files changed
- Tests and commands run
- Security or migration considerations
- Next unchecked TODO
