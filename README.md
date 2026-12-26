# mint-templates

## Considerations

### Go Tool Dependencies

Go can track development tools in `go.mod` through the `tool` directive and run them with `go tool <name>`.
This pins tool versions for everyone, but a tool's dependencies also join the module's dependency graph,
where they can change the versions your own code is built with.

  - **Use the main `go.mod`** for tools that should stay in step with your runtime dependencies.
    For example, `protoc-gen-go` generates code that relies on the `google.golang.org/protobuf` runtime.
  - **Use a separate module** for large standalone tools, such as linters and `buf`.
    They bring in many dependencies that have nothing to do with your code.
  - **Use a separate module for all tools in a library**, so that they do not add to the module graph of its consumers.

### PostgreSQL Driver

We use [pgx](https://github.com/jackc/pgx) to work with PostgreSQL.
It is actively maintained and built specifically for PostgreSQL.
It gives direct access to PostgreSQL features and types, and includes a connection pool (`pgxpool`).

The other well-known driver, [lib/pq](https://github.com/lib/pq),
is built around the standard `database/sql` package.
If you need `database/sql`, pgx supports it too through its `stdlib` package.

### Service Health

The health signals of a service (liveness and readiness) should not depend on the external services it talks to.
If they do, an outage in one dependency, such as a database or an auth service,
marks every service that relies on it as unhealthy.
Those services are then restarted or taken out of rotation,
the failure cascades to their own callers, and a single problem sets off alerts everywhere.

A good default is for each signal to answer one question about the service itself:

  - **Liveness:** can the process respond? If not, it should be restarted.
  - **Readiness:** has the service finished initializing, and is it not shutting down?
    If not, it should not receive traffic.

When a dependency is unavailable, the service should keep running and degrade gracefully:
continue to serve what it can, and return clear errors for what it cannot.
Surface dependency failures through metrics and alerts rather than health signals.

## CI Checks

CI checks run on `pull_request` and `merge_queue` events, but only when the target branch is `main`.

**Why not on push to main?**

This repo uses merge queue, so all PRs land on `main` through the queue — running checks at that point would be redundant.

**Why not on other branches?**

Branches not targeting `main` skip CI checks entirely to reduce unnecessary runner usage.
