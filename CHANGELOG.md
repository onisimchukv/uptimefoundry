# Changelog

<!-- SPDX-License-Identifier: Apache-2.0 -->

All notable changes to UptimeFoundry are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions follow [Semantic Versioning](https://semver.org/).

---

## [Unreleased]

### Security
- **Kubernetes discovery verifies TLS by default:** the collector no longer
  skips certificate verification; in-cluster mode loads the
  service-account CA bundle (`/var/run/secrets/kubernetes.io/serviceaccount/ca.crt`)
  when present. Clusters with self-signed certificates can opt out explicitly
  via `adapters.kubernetes.insecure_skip_verify: true`.
- **Tightened local socket permissions:** agent actuator and supervisor IPC
  Unix sockets are created `0600` (was `0660`), and the enrollment CA
  certificate file is written `0600` (was `0644`).
- **Slowloris protection:** `ReadHeaderTimeout` set on the actuator,
  supervisor, metrics, and MCP local HTTP servers.
- **HTTP response bodies closed on every CLI path**, including `os.Exit`
  branches.
- **Agent channel hardening:** message ingestion now rejects unenrolled agents
  (fail-closed with 403), CA certificate renewal requires a matching non-empty
  host fingerprint, and duplicate enrollment of an agent identity is detected.
  The control plane logs a startup warning that the agent HTTP transport has no
  mTLS; deployments should terminate TLS/mTLS at a proxy.
- **MCP gateway fails closed:** the SSE/HTTP MCP transport returns 503 when no
  auth token is configured instead of serving unauthenticated.
- **Login rate limiting:** per-client-IP token bucket on the user auth endpoint
  (burst 5, ~1 request/5s sustained; HTTP 429 with `Retry-After`).
  `X-Forwarded-For` is deliberately not trusted.
- **Lint-clean codebase:** resolved all 101 golangci-lint findings
  (gosec/govet/errcheck/staticcheck/unused/gocritic); remaining accepted-risk
  gosec findings carry `//nolint` annotations with justifications.

### Added
- `GET /api/v1/investigations` (without `id`) lists investigations with
  `status`/`limit`/`offset` filtering and `{investigations,total,hasNextPage}`
  pagination, backed by a new `ListInvestigations` repository method.
- Regression tests: WebSocket upgrade through `MetricsMiddleware`, unenrolled
  agent rejection, fail-closed CA renewal, MCP fail-closed, rate limiter.
- `frontend/src/lib/api.ts`: adapter layer mapping backend snake_case
  investigation records to UI types (including a `failed` status).

### Fixed
- **Topology traverser:** `GetUpstreamAgents` shadowed its `agentID` parameter
  in the loop filter (`agentID != agentID` was always false), so it always
  returned an empty list; upstream traversal now works correctly.
- **WebSocket hijacking:** `statusRecorder` now implements `http.Hijacker` and
  `io.ReaderFrom`, so gorilla WebSocket upgrades work through
  `MetricsMiddleware` (previously upgrades silently failed).
- `getTopology()` now targets the correct `/topology` endpoint with
  `format`/`depth`/`cluster-id` parameters.
- Dockerfile and release workflow `-ldflags -X` paths corrected to the real
  package paths (`cmd/uptimefoundry.version`, etc.); removed the nonexistent
  `vcsRef` injection.
- Removed a duplicate `defer cancel()` in the MCP SSE transport.

### Changed
- **Version reconciliation:** all binaries, the Dockerfile, and the frontend
  now default to `v0.2.0-dev` (previously an inconsistent mix of `v1.2.0-dev`
  / `v1.3.0-dev` that never matched the actual `v0.1.0` tag). The actuator
  reports its version via a single ldflags-overridable `version` var (was
  hardcoded `1.3.0` in three places).
- Default graph name renamed `opsfoundry_graph` → `uptimefoundry_graph`
  (config default, AGE engine fallback, example config, dev compose).
  Deployments relying on the default should migrate the graph or set
  `graph.name` explicitly.
- `/logs` endpoint accepts an optional `query` parameter to override the
  default LogQL selector (previously hardcoded `{job="loki"}`).
- Dead code removed: unused `AuthMiddleware`, dead frontend API functions
  (`initiateAction`, `updateRemediationProgress`, `addRemediationLog`,
  `followLogs`), shadowed package variables in `cmd/uptimefoundry/main.go`.
- Removed 16 unread config fields and their example-YAML keys.
- Documentation: `AGENTS.md` rewritten to match the actual repository;
  `CLAUDE.md` reduced to a pointer; stale v0.1.0-era status reports archived
  under `docs/archive/`.

---

## [v0.1.0] - 2026-11-01

> **Status:** Early implementation — core agent loop functional; eBPF, GraphRAG,
> and MCP are design-complete with initial implementations requiring external
> runtime services (PostgreSQL, VictoriaMetrics, Loki).

### Added

#### Core Platform (Agent Steps A1–A5)
- Agent supervisor with health-check loop, policy ceiling enforcement, and graceful shutdown
- Write-Ahead Log (WAL) for durable agent action journaling
- Identity & RBAC subsystem (JWT-based, scoped tokens)
- Observability Instrumentation (OBI) — OpenTelemetry traces, metrics, structured logs
- Policy engine with hard limits (CPU budget, memory ceiling, action rate)
- Redaction engine — regex + NLP-based PII/secret scrubbing from agent outputs
- Agent control-plane: enrollment, de-enrollment, heartbeat

#### Platform Milestones M6–M8
- Host discovery adapter (network scanner → resource repository)
- RAG indexer with pgvector semantic search
- GraphRAG engine (Apache AGE graph store + fallback in-memory store)
- MCP server: stdio transport + SSE transport (HTTP/2)
- AI investigator: LLM-driven incident analysis with evidence gathering
- Correlator: cross-signal incident correlation (metrics + logs + traces)
- Diagnostics bundle generator (`diagnostics-*.tar.gz`) — redacted
- Watchdog supervisor for agent process lifecycle
- Agent actuator binary for privileged remediation actions

#### Infrastructure
- 5 binaries: `uptimefoundry`, `uptimefoundry-cli`, `uptimefoundry-agent`, `uptimefoundry-agentctl`, `uptimefoundry-agent-actuator`
- PostgreSQL storage layer: discovery repo, incident repo, knowledge repo, resource repo, migrator
- VictoriaMetrics telemetry provider
- Loki log provider

#### Security & Repository Hardening
- Product and repository renamed from **ForgeOps** through **OpsFoundry** to **UptimeFoundry**
- Canonical module and repository URL: `github.com/onisimchukv/uptimefoundry`
- Apache 2.0 License (`LICENSE`)
- `SECURITY.md` with private vulnerability reporting guidance
- `CONTRIBUTING.md` with DCO sign-off requirement
- `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1)
- Hardened `.gitignore` (`*.pem`, `*.key`, `*.crt`, `*.csr`, `*.pfx`, `*.sock`, state dirs)
- Docker Compose: ports bound to `127.0.0.1`; credentials via env vars
- Dependabot (Go modules + GitHub Actions)
- CI workflow: `go vet`, `golangci-lint` (gosec), `govulncheck`, `go test -race`, CodeQL, gitleaks — all Actions pinned to commit SHAs, read-only `GITHUB_TOKEN`
- Nightly `govulncheck` workflow
- Release workflow with cosign keyless signing and SBOM publication
- `.gitleaks.toml` keeps default secret-detection rules without broad path allowlists
- CODEOWNERS, PR template, issue templates
- Specs moved to `docs/specs/` with ASCII filenames

### Changed
- Command source directories and deployment identifiers now use the UptimeFoundry name
- `go.mod`: raised the minimum supported Go version to 1.27.3
- `Makefile`: binary output names updated to `uptimefoundry*`; added `vulncheck` and `sbom` targets
- Example configs: TLS warnings, `127.0.0.1` bindings, MCP SSE moved to port 8082

### Fixed
- GraphRAG: corrected field names (`SourceResourceID`, `TargetResourceID`, `RelationshipType`)
- MCP server: fixed `QueryLogs` call signature to use `telemetry.LogQuery{}`
- MCP server test: corrected `telemetry.MetricResult` and `MetricSeries.Points[0].Value` usage
- Executor: removed unused `"time"` import

---

[Unreleased]: https://github.com/onisimchukv/uptimefoundry/compare/v0.1.0...HEAD
[v0.1.0]: https://github.com/onisimchukv/uptimefoundry/releases/tag/v0.1.0
