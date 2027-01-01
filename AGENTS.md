<!-- SPDX-License-Identifier: Apache-2.0 -->

# AGENTS.md

Guidance for AI coding agents (and humans) working in this repository.
`CLAUDE.md` is a pointer to this file — keep changes here, not in a duplicate.

## Project Overview

UptimeFoundry is a self-hosted AIOps / SRE platform written in Go with a
Next.js operator console. It provides:

- **Control plane** (`cmd/uptimefoundry`): REST API, WebSocket hub, agent
  enrollment CA, MCP gateway, user/JWT auth.
- **Agent daemon** (`cmd/uptimefoundry-agent`): supervisor with WAL, policy
  ceiling, capability probing, certificate lifecycle, actuator integration.
- **Tooling**: `uptimefoundry-cli` (operator CLI), `uptimefoundry-agentctl`
  (supervisor control over a Unix socket), `uptimefoundry-agent-actuator`
  (privileged remediation runner).
- **Investigation & RAG**: AI-driven incident investigation, evidence
  correlation, pgvector/AGE-backed knowledge search (optional external
  services: PostgreSQL+AGE+pgvector, VictoriaMetrics, Loki, TEI embeddings).

## Repository Layout

```text
cmd/                     Binary entry points (5 binaries, see above)
configs/                 Example configuration (uptimefoundry.example.yaml)
deploy/                  docker-compose (dev stack), systemd, k8s manifests
docs/specs/              Design specifications (versioned)
docs/archive/            Historical status reports (stale; kept for reference)
frontend/                Next.js operator console (pages router, TypeScript)
internal/
  adapters/              Discovery adapters (host, kubernetes, docker)
  agent/                 Agent-side: supervisor, wal, policy, identity,
                         capability, actuator, flows, redaction, protocol
  controlplane/          Server-side: agent (CA/ingestion), http (handlers,
                         middleware, rate limiting), ws (server, tickets)
  core/                  models, ports (repository interfaces), topology
  graph/                 Graph engines (Apache AGE + in-memory fallback)
  investigation/         AI investigator + evidence correlator
  mcp/                   Model Context Protocol server/client/protocol
  rag/                   Indexer, embeddings, graphrag
  storage/postgres/      Repositories + embedded SQL migrator
  telemetry/             Metrics (VictoriaMetrics) and logs (Loki) providers
  auth/                  RS256 JWT manager
migrations/              Embedded SQL migrations (auto-applied at startup)
scripts/                 generate-sbom.go
```

## Build & Test

```bash
make build        # all five binaries into bin/
make test         # go test -v -race ./...
make lint         # go vet ./...
make vulncheck    # govulncheck ./...

# Or directly:
go build ./... && go vet ./... && go test ./...

# Frontend (Node 20+):
cd frontend && npm ci && npm run lint && npm run type-check && npm run build
```

Local dev stack: `export UPTIMEFOUNDRY_DEV_DB_PASSWORD=... && make docker-up`
(PostgreSQL 16 with AGE + pgvector; see `deploy/docker-compose/docker-compose.dev.yml`).

**Formatting caveat:** many legacy files have unsorted imports (`gofmt -l`
flags ~50 files at HEAD). Do not mass-reformat unrelated files; keep code you
touch gofmt-clean.

**Version injection:** release tooling (`Dockerfile`, `.github/workflows/release.yml`)
overrides `version`/`buildTime`/`agentVersion`/`ctlVersion`/`cliVersion` via
`-ldflags -X`. Keep the default dev version (`v0.2.0-dev`) in sync across
`cmd/*/main.go`, the Dockerfile `ARG VERSION`, and `frontend/package.json`.

## CI Gates (all must pass)

`.github/workflows/ci.yml` runs: `go vet`, golangci-lint
(`gosec,govet,errcheck,staticcheck,unused,gocritic`), `govulncheck`,
`go test -race`, gitleaks, CodeQL (Go), and frontend lint/type-check/build.

## Code Conventions

- **License header:** every Go file starts with
  `// SPDX-License-Identifier: Apache-2.0` (same for Markdown/YAML where present).
- **Tests:** standard `testing` package, colocated `*_test.go` files. No
  external assertion libraries on the Go side. Security-relevant behavior
  (auth, rate limiting, WS upgrades) gets explicit regression tests.
- **Config:** fields live in `internal/config/config.go`; env overrides are
  applied in `Load()`. Only add fields that code actually reads — dead config
  fields were removed in the v0.2.0-dev cleanup.
- **API changes** must touch all layers: handler (`cmd/uptimefoundry/main.go`
  or `internal/controlplane/http/`) → ports (`internal/core/ports/`) →
  Postgres repo (`internal/storage/postgres/`) → frontend client
  (`frontend/src/lib/api.ts`). Backend records are snake_case; the frontend
  adapts them to camelCase UI types inside `api.ts` (see the investigation
  adapter there).
- **Migrations:** forward-only SQL in `migrations/`, applied automatically at
  startup via the embedded FS (`internal/storage/postgres/migrator.go`).
  There is no migrations CLI and no down/rollback path — design accordingly.

## Security Model (current, verified)

- **Operator API:** RS256 JWTs (short-lived access + rotating refresh tokens),
  optional static token (`security.auth_token` / `UPTIMEFOUNDRY_AUTH_TOKEN`),
  RBAC (admin/operator/viewer). The login endpoint is rate limited per client
  IP (burst 5, sustained ~1 request/5s → HTTP 429).
- **Agent channel:** agents enroll with a bootstrap token and receive a
  certificate from the control-plane CA. Message ingestion only accepts
  enrolled agent IDs and CA renewal fails closed without a matching
  non-empty host fingerprint. **The agent HTTP transport currently has no
  mTLS** — the server logs a startup warning; deploy behind a TLS/mTLS proxy.
- **MCP gateway:** requires a bearer token (`UPTIMEFOUNDRY_MCP_AUTH_TOKEN` or
  `security.auth_token`); fails closed with HTTP 503 when unconfigured. Stdio
  MCP (`-mcp` flag) is local and unaffected.
- **Redaction:** agent-side redaction engine scrubs PII/secrets from outputs.
- Vulnerabilities: report privately per [SECURITY.md](SECURITY.md).

## Environment Variables

Read by `internal/config/config.go` `Load()` and `cmd/uptimefoundry/main.go`:

| Variable | Purpose |
| --- | --- |
| `UPTIMEFOUNDRY_SERVER_LISTEN_ADDRESS` | Control plane bind address |
| `UPTIMEFOUNDRY_DATABASE_DSN` | PostgreSQL DSN |
| `UPTIMEFOUNDRY_METRICS_VICTORIAMETRICS_ENDPOINT` | Metrics query endpoint |
| `UPTIMEFOUNDRY_LOGS_LOKI_ENDPOINT` | Loki query endpoint |
| `UPTIMEFOUNDRY_AUTH_TOKEN` | Static operator API token |
| `UPTIMEFOUNDRY_JWT_PRIVATE_KEY_PATH` | RS256 signing key |
| `UPTIMEFOUNDRY_WS_ALLOWED_ORIGINS` | Comma-separated WebSocket origins |
| `UPTIMEFOUNDRY_REMEDIATION_SECRET_KEY` | Remediation approval HMAC key |
| `UPTIMEFOUNDRY_MCP_AUTH_TOKEN` | MCP gateway bearer token |
| `UPTIMEFOUNDRY_DOCKER_HOST` (or `DOCKER_HOST`) | Docker endpoint for discovery |
| `UPTIMEFOUNDRY_DEV_DB_PASSWORD` | Dev compose stack only |

## Versioning & Changelog

- Semantic Versioning; releases are git tags (`vX.Y.Z`) and the release
  workflow builds signed binaries + SBOM.
- `CHANGELOG.md` follows Keep a Changelog: record notable changes under
  `[Unreleased]`; the release process cuts it into a version section.
- Historical spec docs in `docs/specs/` reference planned versions
  (v1.1/v1.2/v1.3); those are design intent, not released versions.

## Things That Do NOT Exist (do not invent)

Older documentation described features this repository never had. If a task
or prompt references any of the following, treat it as stale and say so:

- Memory banks / `retain` / `recall` / `reflect` APIs, dispositions, pages.
- Coding-agent "harness" registry, `scripts/release-integration.sh`,
  `.github/workflows/test.yml`.
- `uptimefoundry-cli fs mount`.
- A migrations CLI (`go run ./migrations run|create|status|undo`).
- General API rate limiting beyond the login limiter, or security-header
  middleware.
- `UPTIMEFOUNDRY_LLM_*` / `UPTIMEFOUNDRY_EMBEDDINGS_*` environment variables.