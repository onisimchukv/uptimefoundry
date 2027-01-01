<!-- SPDX-License-Identifier: Apache-2.0 -->
# UptimeFoundry

**Sovereign, Self-Hosted AIOps Platform with Privacy Focus**

UptimeFoundry is a **sovereign, self-hosted Artificial Intelligence for IT Operations (AIOps)** platform: it discovers infrastructure, builds dynamic topology graphs, collects and correlates operational evidence, investigates incidents with AI assistance, and recommends intelligent remediation actions — entirely on infrastructure you control.

Unlike traditional monitoring tools that simply alert on thresholds — or SaaS platforms that ship your operational data to third parties — UptimeFoundry uses AI to understand infrastructure context, correlate events across systems, and provide actionable insights backed by evidence, while keeping all of it inside your own boundary. AI investigations can run against a **local LLM endpoint** (Ollama, vLLM, or any OpenAI-compatible server), so no prompt, metric, or log ever needs to leave your network.

## Sovereignty & Privacy

UptimeFoundry is built on the principle that operational intelligence should remain under your control:

- **Self-hosted by design:** control plane, agents, database, and telemetry stack all run inside your infrastructure. No telemetry, phoning-home, or vendor cloud dependencies.
- **Privacy-first AI:** investigations work with a fully deterministic fallback when no AI is configured; when AI is enabled you point it at a local inference endpoint — inference is an option, never a requirement.
- **Data minimization at the edge:** a redaction engine (regex + NLP-based PII/secret scrubbing) strips sensitive content from agent outputs before they are stored or surfaced.
- **Fail-closed security:** agent channels reject unenrolled agents, the MCP gateway refuses to serve unauthenticated, login is rate-limited, and TLS verification is on by default (including for Kubernetes discovery).
- **Auditable by construction:** every discovery, investigation, and remediation action is logged and attributable, and remediation requires explicit authorization.

"Self-hosted" describes where the software runs; **sovereign** describes the guarantee: your infrastructure data, your AI workflows, your remediation decisions — end to end, without depending on any external provider.

## What Makes UptimeFoundry an AIOps Platform

UptimeFoundry combines traditional infrastructure monitoring with AI-powered operations:

| Traditional Monitoring | UptimeFoundry AIOps |
|------------------------|---------------------|
| Alerts on thresholds | **Context-aware incident investigation** |
| Siloed metrics | **Unified infrastructure topology graph** |
| Reactive alerts | **Proactive root cause analysis** |
| Manual correlation | **AI-powered event correlation** |
| Generic recommendations | **Evidence-backed remediation plans** |
| Static dashboards | **Dynamic topology visualization** |
| Single-system view | **Cross-system dependency mapping** |

### Core AIOps Capabilities

1. **Infrastructure Discovery & Topology Mapping**
   - Automatic discovery of Linux, Kubernetes, Docker, and cloud infrastructure
   - Builds a live dependency graph showing how systems relate
   - Visualizes blast radius for changes and failures

2. **AI-Powered Investigation**
   - Natural language incident queries ("Why is the database slow?")
   - AI generates hypotheses and evidence-backed explanations
   - Correlates events across multiple systems automatically

3. **Intelligent Remediation**
   - AI recommends remediation actions with confidence scores
   - All actions are evidence-backed and auditable
   - Controlled execution with explicit authorization

4. **Dynamic Topology Service**
   - Real-time infrastructure graph updates
   - Neighbor and dependency tracking
   - Impact analysis for operational decisions

5. **Multi-Source Evidence Correlation**
   - Integrates VictoriaMetrics, Prometheus, and OpenTelemetry
   - Loki log correlation
   - Cross-references metrics, logs, and topology data

## Current Status

**Platform Version:** v0.2.0-dev (post-v0.1.0; early implementation)

UptimeFoundry is actively developed and contains working implementations of core AIOps components. The platform is designed for self-hosted deployment and follows an incremental adoption strategy.

### Implemented Components

✅ **Working Now:**
- Control plane with REST API and CLI
- PostgreSQL persistence with pgvector support
- Infrastructure discovery (Linux hosts, Kubernetes, Docker)
- Topology service with graph traversal
- VictoriaMetrics and Loki query clients
- Agent lifecycle management
- Real-time WebSocket updates
- JWT-based authentication and RBAC

🚧 **In Development:**
- Production eBPF collection (OBI framework)
- Full autonomous remediation workflows
- Advanced AI investigation patterns
- Kubernetes-native discovery
- Signed remediation actions

📋 **Design Phase:**
- Multi-cluster topology synchronization
- Advanced ML anomaly detection
- Self-healing automation patterns
- Production-grade audit logging

See [the specifications](docs/specs/) for detailed design status and version history.

## Quick Start

### Prerequisites

- Go 1.27.3 or newer
- Docker and Docker Compose
- Linux (RHEL-compatible preferred)

### Start Local Development

**PowerShell:**
```powershell
$env:UPTIMEFOUNDRY_DEV_DB_PASSWORD = 'dev-password-change-me'
docker compose -f deploy/docker-compose/docker-compose.dev.yml up -d
```

**Bash:**
```bash
export UPTIMEFOUNDRY_DEV_DB_PASSWORD='dev-password-change-me'
docker compose -f deploy/docker-compose/docker-compose.dev.yml up -d
```

This starts PostgreSQL, VictoriaMetrics, Loki, and the control plane on `127.0.0.1:8080`.

### Build and Run Control Plane

```bash
# Configure
cp configs/uptimefoundry.example.yaml configs/uptimefoundry.local.yaml
# Edit configs/uptimefoundry.local.yaml with your settings

# Build
go build -o bin/uptimefoundry ./cmd/uptimefoundry

# Run
./bin/uptimefoundry -config configs/uptimefoundry.local.yaml
```

### Verify Installation

```bash
curl --fail http://127.0.0.1:8080/readyz
curl --fail http://127.0.0.1:8080/api/v1/status
```

### Helm Deployment (Kubernetes)

```bash
helm install uptimefoundry ./deploy/helm/uptimefoundry --create-namespace
```

See [deploy/monitoring/grafana/README.md](deploy/monitoring/grafana/README.md) for monitoring setup.

## Architecture

UptimeFoundry follows a control-plane architecture with specialized agents:

```
┌─────────────────────────────────────────────────────────────┐
│                    UptimeFoundry Control Plane               │
│  ┌─────────────────┐  ┌─────────────────────────────────┐  │
│  │  HTTP API       │  │      WebSocket Server           │  │
│  │  (Port 8080)    │  │      (Port 8081)                │  │
│  └────────┬────────┘  └───────────────┬─────────────────┘  │
│           │                           │                     │
│           ▼                           ▼                     │
│  ┌─────────────────────────────────────────────────────┐  │
│  │              Topology Service                        │  │
│  │              (Live Infrastructure Graph)             │  │
│  └─────────────────────────────────────────────────────┘  │
│                           │                                 │
│                           ▼                                 │
│  ┌─────────────────────────────────────────────────────┐  │
│  │              PostgreSQL with pgvector                │  │
│  │              (Metadata & Topology Data)              │  │
│  └─────────────────────────────────────────────────────┘  │
│           │                     │                           │
│           ▼                     ▼                           │
│  ┌─────────────────┐  ┌─────────────────────────────────┐  │
│  │  VictoriaMetrics│  │        Loki Logs                │  │
│  │   (Metrics)     │  │        (Logs)                   │  │
│  └─────────────────┘  └─────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
                              │
                              ▼
                    ┌─────────────────┐
                    │   Agent Agents  │
                    │ (Discovery,     │
                    │  Investigation) │
                    └─────────────────┘
```

## Key AIOps Features

### 1. Topology-Driven Investigation

Traditional monitoring tells you **what** is broken. UptimeFoundry tells you **why** it's broken by understanding infrastructure relationships:

```bash
# Query all services affected by a resource UUID failure
GET /api/v1/topology/blast-radius?resource_id=<resource-uuid>&hops=2
```

### 2. AI-Powered Root Cause Analysis

Trigger an investigation for an existing incident:

```bash
POST /api/v1/incidents/investigate
{
  "incident_id": "<incident-uuid>"
}
```

> **Note:** `ai.enabled` is `false` by default in `configs/uptimefoundry.example.yaml`. Until a local OpenAI-compatible inference endpoint (such as Ollama or vLLM) is configured and enabled, investigations return a deterministic fallback analysis.

The AI analyzes:
- Infrastructure topology
- Recent events and changes
- Metric anomalies
- Log patterns
- Historical incident data

### 3. Evidence-Backed Recommendations

Every recommendation includes:
- **Confidence score** (0-100%)
- **Evidence links** (metrics, logs, topology)
- **Impact analysis** (what will change)
- **Rollback plan** (if applicable)

### 4. Multi-Source Correlation

UptimeFoundry correlates data from:
- **Metrics:** VictoriaMetrics, Prometheus, OpenTelemetry
- **Logs:** Loki, Elasticsearch
- **Topology:** Kubernetes API, Docker, host discovery
- **Events:** System logs, audit trails

### 5. Autonomous Agent Infrastructure

The platform manages its own agents that:
- Discover infrastructure continuously
- Collect evidence for investigations
- Execute remediation with explicit authorization
- Report back with full audit trails

## Repository Layout

```text
cmd/                 Control plane, agent, actuator, CLI, and agentctl binaries
configs/             Example configuration
deploy/              Docker Compose, systemd, Kubernetes (Helm), RPM, SELinux
docs/specs/          Versioned design specifications
docs/archive/        Historical status reports (v0.1.0 era; reference only)
frontend/            Next.js operator console
internal/            Core AIOps components:
                     - Agent management
                     - Control plane
                     - PostgreSQL storage
                     - Topology/graph services
                     - MCP (Model Context Protocol) server
                     - Telemetry providers
migrations/          PostgreSQL schema migrations
scripts/             Release and deployment utilities
```

## AIOps Use Cases

### Incident Investigation

**Scenario:** Production API is slow

**Traditional approach:** Check metrics, check logs, check recent changes (30+ minutes)

**UptimeFoundry approach:**
```bash
# 1. Create an incident (requires operator or admin role)
curl -X POST http://127.0.0.1:8080/api/v1/incidents \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"environment_id":"00000000-0000-0000-0000-000000000001","title":"API response time slow","description":"Latency spike on checkout","severity":"high","source":"manual","primary_resource_id":"<resource-uuid>"}'

# 2. Trigger investigation for that incident_id
curl -X POST http://127.0.0.1:8080/api/v1/incidents/investigate \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"incident_id":"<incident-uuid>"}'
```

> Without `ai.enabled: true` and a running local LLM endpoint, step 2 uses a deterministic fallback summary.

### Impact Analysis

**Scenario:** Planning to restart database-1

```bash
# See what will be affected around a resource UUID
curl "http://127.0.0.1:8080/api/v1/topology/blast-radius?resource_id=<resource-uuid>&hops=2" \
  -H "Authorization: Bearer $TOKEN"
```

### Anomaly Detection

**Scenario:** Unusual traffic pattern

```bash
# Query for metrics anomalies directly via VictoriaMetrics proxy
curl -X POST http://127.0.0.1:8080/api/v1/telemetry/metrics/query \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"query":"sum(rate(http_requests_total{status=~\"5..\"}[5m]))"}'
```

## Security

UptimeFoundry follows security-first principles:

- **Self-hosted:** No data leaves your infrastructure
- **Sovereign AI:** investigations fall back to deterministic analysis when AI is disabled, and enabled AI points at your own local inference endpoint
- **JWT authentication:** Token-based API access
- **RBAC:** Role-based access control
- **Rate limiting:** per-IP token bucket on the login endpoint (HTTP 429 with `Retry-After`)
- **Fail-closed defaults:** unenrolled agents are rejected; the MCP gateway returns 503 when no auth token is configured
- **TLS verified by default:** Kubernetes discovery verifies TLS (in-cluster mode trusts the service-account CA bundle); opt out only explicitly via `adapters.kubernetes.insecure_skip_verify`
- **Tightened local sockets:** agent IPC and actuator Unix sockets are `0600`, CA certificate files are written `0600`
- **Read-only by default:** Discovery doesn't modify infrastructure
- **Explicit authorization:** Remediation requires approval
- **Audit logging:** All actions are logged and auditable
- **Redaction:** PII/secret scrubbing on agent outputs before storage

See [SECURITY.md](SECURITY.md) for vulnerability reporting.

## License

Apache 2.0. Source files carry the SPDX identifier `Apache-2.0` in their comment syntax. The root [LICENSE](LICENSE) is authoritative.

## Contributing

UptimeFoundry is open source and welcomes contributions. See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

## Community

- **GitHub:** [onisimchukv/uptimefoundry](https://github.com/onisimchukv/uptimefoundry)
- **Issues:** Report bugs and feature requests
- **Documentation:** See [AGENTS.md](AGENTS.md) for contributor/agent guidance and [docs/specs/](docs/specs/) for design specifications
