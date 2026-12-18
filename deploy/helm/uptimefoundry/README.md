# UptimeFoundry Helm Chart

UptimeFoundry Helm chart for deploying SRE and operations tooling on Kubernetes.

## Prerequisites

- Kubernetes 1.24+
- Helm 3.0+
- PostgreSQL 15+ with pgvector extension
- (Optional) cert-manager for TLS
- (Optional) Prometheus Operator for metrics

## Quick Start

### Minimal Installation

```bash
helm install uptimefoundry ./helm/uptimefoundry --create-namespace
```

### With External PostgreSQL

```bash
helm install uptimefoundry ./helm/uptimefoundry \
  --set postgresql.enabled=false \
  --set postgresql.external.host=postgresql.example.com \
  --set postgresql.external.database=uptimefoundry \
  --set postgresql.external.username=uptimefoundry \
  --set postgresql.external.password=secret-password \
  --set postgresql.external.existingSecret=postgres-credentials
```

### With TLS

```bash
helm install uptimefoundry ./helm/uptimefoundry \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=uptimefoundry.example.com \
  --set ingress.tls[0].secretName=uptimefoundry-tls \
  --set ingress.tls[0].hosts[0]=uptimefoundry.example.com
```

## Configuration

See [values.yaml](values.yaml) for all options.

### Control Plane

| Parameter | Description | Default |
|-----------|-------------|---------|
| `controlPlane.enabled` | Enable control plane | `true` |
| `controlPlane.replicaCount` | Number of replicas | `1` |
| `controlPlane.image.repository` | Container image | `ghcr.io/onisimchukv/uptimefoundry/control-plane` |
| `controlPlane.service.port` | HTTP port | `8080` |
| `controlPlane.resources.limits.memory` | Memory limit | `4Gi` |

### PostgreSQL

| Parameter | Description | Default |
|-----------|-------------|---------|
| `postgresql.enabled` | Deploy PostgreSQL | `true` |
| `postgresql.external.enabled` | Use external PostgreSQL | `false` |
| `postgresql.auth.password` | Database password | `uptimefoundry` |
| `postgresql.persistence.size` | Storage size | `8Gi` |

### WebSocket

| Parameter | Description | Default |
|-----------|-------------|---------|
| `websocket.enabled` | Enable WebSocket server | `true` |
| `websocket.replicaCount` | Number of replicas | `1` |
| `websocket.service.port` | WebSocket port | `8081` |

### Ingress

| Parameter | Description | Default |
|-----------|-------------|---------|
| `ingress.enabled` | Enable Ingress | `false` |
| `ingress.hosts[0].host` | Hostname | `uptimefoundry.example.com` |
| `ingress.tls[0].secretName` | TLS secret | - |

## Architecture

The Helm chart deploys:

- **Control Plane**: Main HTTP API server (ports 8080)
- **WebSocket Server**: Real-time updates (port 8081)
- **PostgreSQL**: Database with pgvector extension
- **Services**: ClusterIP services for internal communication

## Monitoring

### Prometheus Metrics

The control plane exposes Prometheus metrics at `/metrics`. Enable ServiceMonitor:

```yaml
metrics:
  serviceMonitor:
    enabled: true
    labels:
      release: kube-prometheus-stack
```

### Grafana Dashboards

See the [Grafana dashboards](../../grafana/) for pre-configured dashboards.

## Upgrading

```bash
helm upgrade uptimefoundry ./helm/uptimefoundry --values values.local.yaml
```

### Breaking Changes

- **0.1.0**: Initial release
  - Requires PostgreSQL 15+ with pgvector
  - WebSocket server on port 8081

## Troubleshooting

### Check logs

```bash
helm logs uptimefoundry -n <namespace>
kubectl logs -n <namespace> deployment/uptimefoundry-<release-name>
```

### Check status

```bash
helm status uptimefoundry -n <namespace>
kubectl get pods -n <namespace> -l app.kubernetes.io/name=uptimefoundry
```

### Test connectivity

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

## Security

- **TLS**: Required for production deployments
- **Authentication**: JWT-based with RSA-256 signing
- **Network policies**: Recommended to restrict access
- **Secrets**: Use Kubernetes Secrets for sensitive data

## License

Apache 2.0. See [LICENSE](../../../LICENSE) for full terms.
