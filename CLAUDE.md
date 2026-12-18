# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

UptimeFoundry is a self-hosted SRE and operations tooling platform written in Go. It provides:
- **Agent infrastructure** for autonomous incident response and remediation
- **Control plane** for managing agents, incidents, and investigations
- **Topology service** for mapping infrastructure dependencies
- **AI-powered investigation** with LLM-based root cause analysis
- **MCP server** for integrating with external AI tools and frameworks
- **Real-time communication** via WebSocket for live updates
- **eBPF-based monitoring** for deep infrastructure insights

The platform follows a monorepo structure with clear separation between agent, control plane, and infrastructure components.

## Development Commands

### Local Development

```bash
# Build all binaries
go build -o bin/uptimefoundry ./cmd/uptimefoundry
go build -o bin/uptimefoundry-agent ./cmd/uptimefoundry-agent
go build -o bin/uptimefoundry-agentctl ./cmd/uptimefoundry-agentctl
go build -o bin/uptimefoundry-cli ./cmd/uptimefoundry-cli
go build -o bin/uptimefoundry-agent-actuator ./cmd/uptimefoundry-agent-actuator

# Start local development stack
cd deploy/docker-compose && docker compose up -d

# Run all tests
go test -v ./...

# Run tests with coverage
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# Run specific package tests
go test -v ./internal/controlplane/...

# Run linter
golangci-lint run

# Format code
go fmt ./...
gofumpt -l -w .

# Generate code (if using codegen)
go generate ./...
```

### API Server (Control Plane)

```bash
# Start control plane only
go run ./cmd/uptimefoundry -config configs/uptimefoundry.local.yaml

# Run API integration tests
go test -v ./internal/controlplane/http/ -run TestAuth

# Run unit tests for specific component
go test -v ./internal/auth/ -run TestJWT

# Benchmark tests
go test -bench=. ./internal/auth/

# Run specific test function
go test -v ./internal/auth/ -run TestGenerateToken
```

### Agent

```bash
# Build agent binary
go build -o bin/uptimefoundry-agent ./cmd/uptimefoundry-agent

# Run agent tests
go test -v ./internal/agent/...

# Run specific agent test
go test -v ./internal/agent/actuator/ -run TestExecuteRemediation

# Test agent capabilities
go test -v ./internal/agent/capability/ -run TestProbePort
```

### CLI Tool

```bash
# Build CLI
go build -o bin/uptimefoundry-cli ./cmd/uptimefoundry-cli

# Run CLI tests
go test -v ./cmd/uptimefoundry-cli/

# Test CLI commands
./bin/uptimefoundry-cli --help
./bin/uptimefoundry-cli status
```

### eBPF Worker

```bash
# Build eBPF worker
go build -o bin/uptimefoundry-agent-actuator ./cmd/uptimefoundry-agent-actuator

# Run eBPF tests
go test -v ./internal/ebpf/...

# Test capabilities
go test -v ./internal/agent/capability/ -run TestCgroupMapper
```

### Database Migrations

```bash
# Run migrations
go run ./migrations run

# Create new migration
go run ./migrations create add_new_field

# Check migration status
go run ./migrations status

# Rollback last migration
go run ./migrations undo
```

### Documentation

```bash
# Generate API documentation
go doc ./internal/...

# Build documentation site (if applicable)
cd docs && npm install && npm run build
```

## Architecture

### Monorepo Structure
- **cmd/**: Binary entry points
  - `uptimefoundry`: Control plane server
  - `uptimefoundry-agent`: Agent daemon
  - `uptimefoundry-agentctl`: Agent control tool
  - `uptimefoundry-cli`: Command line interface
  - `uptimefoundry-agent-actuator`: eBPF actuator

- **internal/**: Core packages
  - `agent/`: Agent infrastructure (supervisor, WAL, policy, redaction)
  - `controlplane/`: Control plane services (agent, http, ws)
  - `core/`: Core models and services (topology, ports)
  - `storage/`: Data access layer (PostgreSQL repositories)
  - `graph/`: Graph database engines (AGE, fallback)
  - `mcp/`: Model Context Protocol server/client
  - `investigation/`: AI-powered investigation (correlator, AI)
  - `rag/`: RAG infrastructure (embeddings, graphRAG)
  - `telemetry/`: Metrics and logs providers (VictoriaMetrics, Loki)
  - `ebpf/`: eBPF-based monitoring and probing
  - `adapters/`: External system adapters (Docker, K8s, host)

- **configs/**: Configuration examples
- **deploy/**: Deployment manifests (docker-compose, systemd, K8s)
- **migrations/**: PostgreSQL schema migrations
- **frontend/**: React-based operator console

### Core Engine

**Topology Service** (`internal/core/topology/`):
- `topology_service.go`: Main orchestrator for topology operations
- `topology_traverser.go`: Graph traversal algorithms (BFS, DFS)
- Operations: Add/remove agents, query topology, calculate blast radius, find shortest paths

**Agent Infrastructure** (`internal/agent/`):
- `supervisor/`: Agent lifecycle management
- `wal/`: Write-ahead logging for state persistence
- `policy/`: Policy enforcement and intersection
- `redaction/`: Data privacy and compliance
- `identity/`: Agent identity and enrollment
- `capability/`: Runtime capability probing (ports, DNS, cgroups)
- `actuator/`: Remediation execution and verification

**Control Plane** (`internal/controlplane/`):
- `http/`: HTTP API handlers and middleware
- `ws/`: WebSocket server for real-time updates
- `agent/`: Agent enrollment and management
- Services: Topology, discovery, metrics, logs, incidents

**Database** (PostgreSQL):
- Schema managed via migrations in `migrations/`
- JSONB columns for flexible relationship storage
- Indexes for common query patterns
- Supports multi-tenancy via schema separation

### Adding Database Migrations

1. **Create a new migration file** in `migrations/`:
   - File name format: `<timestamp>_<description>.sql` (e.g., `20261218120000_add_new_field.sql`)
   
2. **Migration template**:
   ```sql
   -- +migrate Up
   ALTER TABLE agents ADD COLUMN new_field TEXT;
   CREATE INDEX idx_agents_new_field ON agents(new_field);
   
   -- +migrate Down
   DROP INDEX idx_agents_new_field;
   ALTER TABLE agents DROP COLUMN new_field;
   ```

3. **Run migrations**:
   ```bash
   go run ./migrations run
   ```

## Key Conventions

### Code Quality

**Before writing code, read the project documentation** for coding standards (Go style, type safety, general principles).

**Always run the linter after making changes:**
```bash
golangci-lint run
```

**Format code:**
```bash
go fmt ./...
gofumpt -l -w .
```

**Run tests before committing:**
```bash
go test -v ./...
```

**Dead code detection:**
```bash
# Check for unused code
go vet ./...
staticcheck ./...
```

### Testing

Tests are organized by component:
- **Unit tests**: `*_test.go` files in same directory as source
- **Integration tests**: `*_integration_test.go` files
- **Benchmark tests**: Functions named `Benchmark*`

**Test patterns:**
```go
// Unit test
func TestComponent(t *testing.T) {
    // Arrange
    // Act
    // Assert
}

// Integration test with mock
func TestIntegration(t *testing.T) {
    mockRepo := &mocks.Repository{}
    // Test with mock
}

// Blackbox test (end-to-end)
func TestBlackbox(t *testing.T) {
    // Test against real service
}
```

**Rules of thumb:**
- **Deterministic tests**: Use mocks for external dependencies
- **LLM behavior tests**: Use LLM-as-judge pattern for non-deterministic outputs
- **User-facing capabilities**: Need blackbox integration tests
- **Coverage target**: 80%+ for core components

### API Design

When adding or modifying parameters in the API, you must update:

1. **API Handlers** (`internal/controlplane/http/`):
   - Add parameter extraction in route handler
   - Pass parameter to service layer
   - Update response structs

2. **Service Layer** (`internal/core/topology/`):
   - Add parameter to method signature
   - Implement business logic
   - Return updated response

3. **Data Access** (`internal/storage/postgres/`):
   - Update repository methods if needed
   - Add database columns if necessary

4. **Frontend** (`frontend/src/`):
   - Update API client types
   - Update hooks/components using the API
   - Test frontend-backend integration

### WebSocket Messages

WebSocket communication follows this pattern:

**Client → Server:**
```json
{
  "type": "subscribe",
  "event": "topology:update"
}
```

**Server → Client:**
```json
{
  "event_type": "topology:update",
  "cluster_id": "default",
  "nodes": [...],
  "edges": [...],
  "timestamp": "2026-12-18T10:00:00Z",
  "version": "1.0.0"
}
```

### Harness Attribution

When integrating AI coding agents, stamp documents with the agent ID:
- `metadata.harness = "<id>"` — authoritative field
- Tag `harness:<id>` — for filtering

Valid harness IDs are defined in the integration registry.

## Environment Setup

### Recommended: One-Shot Bootstrap
```bash
# Set development database password
export UPTIMEFOUNDRY_DEV_DB_PASSWORD='dev-password'

# Start development stack
docker compose -f deploy/docker-compose/docker-compose.dev.yml up -d

# Build and run control plane
go build -o bin/uptimefoundry ./cmd/uptimefoundry
./bin/uptimefoundry -config configs/uptimefoundry.local.yaml
```

### Manual Setup
```bash
# Copy example config
cp configs/uptimefoundry.example.yaml configs/uptimefoundry.local.yaml

# Edit config with your settings
# Set database.dsn, server address, etc.

# Build and run
go build -o bin/uptimefoundry ./cmd/uptimefoundry
./bin/uptimefoundry -config configs/uptimefoundry.local.yaml
```

### Database Configuration
- **Development**: `postgres://opsfoundry:<password>@127.0.0.1:5432/opsfoundry?sslmode=disable`
- **Production**: Use TLS with certificate verification
- **Migrations**: Run automatically on startup or via `go run ./migrations run`

Common server settings:
- `database.dsn`: PostgreSQL connection string
- `server.listen_address`: Server bind address (default: 127.0.0.1:8080)
- `security.auth_token`: JWT secret for production
- `discovery.adapters.*.enabled`: Enable/disable discovery adapters

## Configuration Hierarchy

Configuration follows this hierarchy:
1. **Environment variables** (highest priority)
2. **Config file** (`configs/uptimefoundry.local.yaml`)
3. **Defaults** (lowest priority)

Fields are categorized as:
- **Hierarchical**: Can be overridden per-tenant/bank
- **Static**: Server-level only

### Adding New Configuration Fields

1. **config.go**: Add `ENV_*` and `DEFAULT_*` constants, add to `Config` struct
2. **main.go**: Initialize from environment if needed
3. **Documentation**: Update docs with Variable, Description, Default
4. **Env template**: Add to `.env.example` if applicable

### Hierarchical vs Static Guidelines

**Hierarchical** (per-bank overridable):
- LLM settings (provider, model, API key)
- Operation-specific settings (chunk size, etc.)
- Feature flags that vary by customer

**Static** (server-level only):
- Infrastructure settings (database URL, port)
- Global limits (max concurrent operations)
- System-wide feature flags

## Security

- **JWT authentication** with RSA-256 signing
- **Rate limiting** (100 req/min per IP)
- **TLS required** for production deployments
- **mTLS** for agent-to-control-plane communication
- **Data redaction** for PII/compliance
- **Security headers** (X-Content-Type-Options, X-Frame-Options, etc.)

Please report vulnerabilities privately. See [SECURITY.md](SECURITY.md).

## License

Apache 2.0. See [LICENSE](LICENSE) for full terms.
