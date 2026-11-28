---
hide:
  - navigation
  - toc
---

# Brain

<div class="brain-hero" markdown="1">

<span class="brain-kicker">Go control plane / TypeScript plugins / Project isolation</span>

## Build on a backend with clear boundaries.

Brain is a multi-tenant backend foundation for applications, websites and games. Keep product capabilities in versioned plugins, while the host manages identity, permissions, storage and execution.

[Get started](developers.md){ .md-button .md-button--primary } [Operator guide](admins.md){ .md-button } [View source](https://github.com/arashrasoulzadeh/brain){ .md-button }

</div>

## Start locally

Install the tools listed in the [developer guide](developers.md#quickstart), then run:

```bash
make setup
make dev
```

Open the [local control plane](http://127.0.0.1:3000/_system/ui). Managed development starts the Go host, Next.js admin and four independent Neurons by default. Local development uses SQLite and does not require Docker.

## Choose your path

<div class="grid cards" markdown="1">

- **Build an application**

    Learn [client integration](browser-quickstart.md), [functions](functions-runtime.md) and [the TypeScript SDK](sdk-reference.md).

- **Extend the platform**

    Explore [plugin guides](plugin-guides/index.md), [manifest declarations](plugin-manifest.md) and [declarative execution](declarative-runtime.md).

- **Operate an installation**

    Find [runtime configuration](runtime-operations.md), [admin page contracts](admin-pages/README.md) and [recovery](restore-runbook.md).

- **Understand the contract**

    Read [HTTP routes](http-api.md), [authorization context](plugin-auth-context.md) and [plugin communication](plugin-communication.md).

</div>

## Architecture at a glance

<div class="brain-flow">
  <div class="brain-node"><span>01 / Entry</span><strong>Client or operator</strong><small>Project-prefixed HTTP or system control plane</small></div>
  <div class="brain-node"><span>02 / Trust</span><strong>Brain host</strong><small>Authenticate identity and authorize declared operations</small></div>
  <div class="brain-node"><span>03 / Compute</span><strong>Cortex + Neurons</strong><small>Schedule eligible work on sandboxed execution resources</small></div>
  <div class="brain-node"><span>04 / State</span><strong>Scoped commit</strong><small>Recheck permissions, version and lifecycle before effects</small></div>
</div>

Project identity is authenticated by the host, never selected by a plugin. Cortex schedules invocations, Neurons provide execution capacity and Synapse connects them. See the [execution architecture and migration plan](unified-execution-architecture.md) for the distinction between implemented and planned behavior.

## What is available today?

Managed development uses Cortex for manifest-selected plugin computation and isolated user-function execution. Production routing, PostgreSQL application storage and distributed observation delivery have separate release gates. The running application uses SQLite; do not treat a roadmap entry or an inventory count as production readiness.

<div class="brain-note" markdown="1">
**Verify before deploying.** Consult the [roadmap](../roadmap.md), [quality gates](quality.md) and [deployment runbook](deployment-runbook.md) for current limitations and operational evidence.
</div>
