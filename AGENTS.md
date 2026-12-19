# AGENTS.md

UptimeFoundry uses a memory-based approach for AI agents to provide long-term context and learning capabilities.

## Memory Banks

Each bank is an isolated memory store (like a "brain" for one user/agent). Banks support:
- **World facts**: General knowledge about the infrastructure
- **Experience facts**: Personal experiences from incident responses
- **Mental models**: Consolidated knowledge synthesized from facts

### Bank Configuration

Banks are configured via Bank Config API:
```bash
# Update bank configuration
PATCH /api/v1/banks/{bank_id}/config
```

Configuration includes:
- **Dispositions**: Skepticism, literalism, empathy traits (1-5 scale)
- **Reflect mission**: Background task for reflection operations
- **LLM settings**: Provider, model, API key, base URL
- **Operation settings**: Retain mode, chunk size, etc.

### Bank Isolation

Bank isolation is strict - no cross-bank data leakage. Each bank operates independently with its own:
- Memory stores
- Mental models
- Dispositions
- Configuration

### Legacy Endpoints

The profile and background endpoints are retired (return HTTP 410) in favor of Bank Config.

## Memory Operations

### Retain (Store Memories)

Store memories, extracts facts/entities/relationships, supports document chunking:
```bash
POST /api/v1/banks/{bank_id}/memories/retain
{
  "content": "Incident details...",
  "metadata": {
    "harness": "uptimefoundry-agent",
    "incident_id": "inc-123"
  }
}
```

### Recall (Retrieve Memories)

Retrieve memories via multiple strategies:
- Semantic search
- BM25 keyword search
- Graph-based retrieval
- Temporal filtering

```bash
POST /api/v1/banks/{bank_id}/memories/recall
{
  "query": "production database outage",
  "filters": {
    "time_range": "24h",
    "severity": ["critical", "high"]
  }
}
```

### Reflect (Disposition-aware Reasoning)

Use memories and mental models for reasoning:
```bash
POST /api/v1/banks/{bank_id}/reflect
{
  "context": "Current incident situation...",
  "question": "What should we investigate first?"
}
```

### Pages

Tree of auto-refreshing synthetic documents (mental models) synthesized from bank observations:
- Searchable
- Exportable as markdown
- Mountable read-only to filesystem via `uptimefoundry-cli fs mount`

## Coding Agents

UptimeFoundry supports multiple AI coding agents through the harness system. Each agent stamps documents with its ID for attribution.

### Supported Harnesses

The following coding agents are supported:
- amp
- antigravity-cli
- claude-code
- cline-cli
- codebuddy
- codex
- copilot-cli
- cursor-cli
- dcode
- devin-cli
- dsh
- factory-droid
- grok-build
- kilo
- kimi-code
- omo
- opencode
- opencode2
- pi
- prime-agent
- qwen-code
- traecode
- workbuddy
- zcode

### Adding New Integrations

Every new integration must:
1. Write tests that simulate or exercise the external system
2. Add a test job in `.github/workflows/test.yml`
3. Add the integration name to `VALID_INTEGRATIONS` in `scripts/release-integration.sh`
4. Follow project code standards (Python style, type safety, no raw dicts)

### Attribution

When an agent retains a document:
- `metadata.harness = "<id>"` — authoritative field
- Tag `harness:<id>` — for filtering in document lists

The control plane resolves the value and renders the appropriate harness logo.

## Testing

### Unit Tests
Most tests are deterministic (MockLLM, pure functions) — assert directly.

### LLM Behavior Tests
When testing how the model interprets prompts:
1. Mark test module with `// LLM behavior test` comment
2. Call the real pipeline with test inputs
3. Assert with behavioral criteria, not string matching

```go
// LLM behavior test
func TestLLMInterpretsPrompts(t *testing.T) {
    response, err := llmService.Complete(ctx, prompt)
    assert.NoError(t, err)
    assert.Contains(t, response, "infrastructure")
}
```

### Integration Tests
User-facing capabilities need integration tests:
- Test against a running control plane instance
- Use test database with test data
- Verify end-to-end workflows

### Blackbox Tests
User-facing capabilities need blackbox tests in `tests/`:
- Drive a real `uptimefoundry` process through the published client
- No database access, no engine access
- Catch bugs in the seam between steps

## Environment Variables

Common server settings:
- `UPTIMEFOUNDRY_SERVER_LISTEN_ADDRESS`: Server listen address (default: :8888)
- `UPTIMEFOUNDRY_DATABASE_DSN`: PostgreSQL connection string
- `UPTIMEFOUNDRY_METRICS_VICTORIAMETRICS_ENDPOINT`: VictoriaMetrics endpoint for metrics
- `UPTIMEFOUNDRY_LOGS_LOKI_ENDPOINT`: Loki endpoint for log aggregation
- `UPTIMEFOUNDRY_AUTH_TOKEN`: Authentication token for API access
- `UPTIMEFOUNDRY_REMEDIATION_SECRET_KEY`: Secret key for remediation actions
- `UPTIMEFOUNDRY_DOCKER_HOST`: Docker socket or host for container integration
- `UPTIMEFOUNDRY_LLM_PROVIDER`: LLM provider (openai, anthropic, gemini, etc.)
- `UPTIMEFOUNDRY_LLM_API_KEY`: API key for LLM providers that require one
- `UPTIMEFOUNDRY_LLM_MODEL`: LLM model name (provider-specific defaults apply)
- `UPTIMEFOUNDRY_EMBEDDINGS_PROVIDER`: Embeddings provider (local, tei, onnx, etc.)
- `UPTIMEFOUNDRY_RERANKER_PROVIDER`: Reranker provider (local, tei, cohere, etc.)
- `UPTIMEFOUNDRY_ACTUATOR_STATE_DIR`: State directory for agent actuator
- `UPTIMEFOUNDRY_ACTUATOR_SOCKET`: Socket path for actuator communication

## Changelog Policy

Never add "Unreleased" entries to changelogs. Changelog entries are written by the release script when a version is actually cut. If a bug fix or feature needs documenting before release, describe it in the PR/commit — the release tooling will surface it in the published changelog section.
