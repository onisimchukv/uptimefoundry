# UptimeFoundry Monitoring

Monitoring dashboards and configurations for UptimeFoundry.

## Grafana Dashboards

### Control Plane Dashboard

**Dashboard ID**: uptimefoundry-control-plane  
**Version**: 1.0.0  
**Description**: Monitors control plane health, API requests, WebSocket connections

**Variables**:
- `instance`: Prometheus instance (default: all)
- `job`: Job type (default: all)

**Panels**:
- HTTP Requests per second
- API Response times (p50, p95, p99)
- WebSocket connections
- Error rates
- Database connections
- Memory and CPU usage

### Agent Dashboard

**Dashboard ID**: uptimefoundry-agent  
**Version**: 1.0.0  
**Description**: Monitors agent health, capability probes, remediation execution

**Panels**:
- Agent count and status
- Capability probe success rate
- Remediation execution time
- eBPF probe coverage
- Incident response time

### Topology Dashboard

**Dashboard ID**: uptimefoundry-topology  
**Version**: 1.0.0  
**Description**: Monitors topology service performance and queries

**Panels**:
- Topology query latency
- Graph traversal operations
- Blast radius calculations
- Agent relationship counts

### Investigation Dashboard

**Dashboard ID**: uptimefoundry-investigation  
**Version**: 1.0.0  
**Description**: Monitors AI-powered investigation performance

**Panels**:
- Investigation queue depth
- LLM token usage
- Correlation success rate
- Root cause analysis time

## Prometheus Metrics

### Control Plane Metrics

```promql
# HTTP requests
uptimefoundry_http_requests_total{method,endpoint,status}

# API latency
uptimefoundry_api_latency_seconds_bucket{endpoint,le}

# WebSocket connections
uptimefoundry_websocket_connections_total{state}

# Database queries
uptimefoundry_db_queries_total{table}

# Cache hits/misses
uptimefoundry_cache_hits_total{cache_name}
```

### Agent Metrics

```promql
# Agent health
uptimefoundry_agent_count{status}

# Capability probes
uptimefoundry_capability_probes_total{capability,status}

# Remediation execution
uptimefoundry_remediation_execution_seconds_bucket{remediation_id,le}
```

## Installation

### Add Prometheus Remote Write

Add the following to your Prometheus configuration:

```yaml
remote_write:
  - url: http://prometheus:9090/api/v1/write
    name: UptimeFoundry
```

### Add Grafana Dashboard

```bash
# Import dashboard
curl -X POST http://grafana:3000/api/dashboards/import \
  -u admin:admin \
  -H "Content-Type: application/json" \
  -d @dashboards/uptimefoundry-control-plane.json
```

## Alerts

### Critical Alerts

```yaml
groups:
  - name: uptimefoundry
    rules:
      - alert: ControlPlaneDown
        expr: uptimefoundry_up == 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "UptimeFoundry control plane is down"

      - alert: HighErrorRate
        expr: rate(uptimefoundry_http_requests_total{status=~"5.."}[5m]) / rate(uptimefoundry_http_requests_total[5m]) > 0.05
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "High error rate detected"

      - alert: WebSocketConnectionsHigh
        expr: uptimefoundry_websocket_connections_total > 1000
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High number of WebSocket connections"
```

## Best Practices

1. **Sample Rate**: Use appropriate sampling for high-cardinality metrics
2. **Retention**: Keep metrics for at least 15 days
3. **Alerting**: Start with critical alerts, add warning alerts gradually
4. **Dashboards**: Update dashboards when adding new metrics
5. **Documentation**: Document all custom metrics

## License

Apache 2.0. See [LICENSE](../../../LICENSE) for full terms.
