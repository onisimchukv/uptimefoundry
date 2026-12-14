# API Integration Plan

**Date:** December 14, 2026  
**Author:** OpenCode Agent  
**Status:** In Progress

---

## Overview

This document outlines the API integration plan to connect the UptimeFoundry frontend to the backend services. The goal is to ensure all frontend components can properly fetch and display data from the control plane API.

---

## Current State Analysis

### Backend Endpoints (Implemented)

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/api/v1/topology` | GET | Get agent topology |
| `/api/v1/telemetry/metrics/query` | POST | Query metrics |
| `/api/v1/telemetry/logs/query` | POST | Query logs |
| `/api/v1/incidents` | GET, POST | Incident CRUD |
| `/api/v1/incidents/investigate` | POST | Trigger AI investigation |
| `/api/v1/investigations` | GET | Get investigations |
| `/api/v1/remediations` | GET | Get remediation |
| `/api/v1/remediations/approve` | POST | Approve remediation |
| `/api/v1/knowledge/search` | POST | Search knowledge |
| `/api/v1/agents` | GET, POST | Agent CRUD |
| `/api/v1/users` | GET, POST | User management |
| `/api/v1/users/auth` | POST | Authentication |
| `/metrics` | GET | Prometheus metrics |

### Frontend Expectations

| Component | Expected Endpoint | Actual Backend | Status |
|-----------|-------------------|----------------|--------|
| TopologyGraph | `/api/v1/topology` | ✅ `/api/v1/topology` | ✅ Match |
| MonitoringDashboard | `/metrics` | ❌ `/api/v1/telemetry/metrics/query` | ❌ Mismatch |
| MonitoringDashboard | `/logs` | ❌ `/api/v1/telemetry/logs/query` | ❌ Mismatch |
| IncidentManagement | `/api/v1/incidents` | ✅ `/api/v1/incidents` | ✅ Match |
| AIInvestigationViewer | `/api/v1/incidents/investigate` | ✅ `/api/v1/incidents/investigate` | ✅ Match |
| RemediationControl | `/api/v1/remediations` | ✅ `/api/v1/remediations` | ✅ Match |

---

## Implementation Tasks

### Task 1: Update Metrics API Client

**Priority:** High  
**Effort:** 2 hours

The frontend expects `/metrics` endpoint but backend has `/api/v1/telemetry/metrics/query`.

**Changes Required:**
1. Update `frontend/src/lib/api.ts` to use correct endpoint
2. Update request body format to match backend expectations
3. Update response parsing to match backend response format

**Backend Request Format:**
```json
{
  "query": "system.cpu_usage",
  "time": "2026-12-14T00:00:00Z"
}
```

**Backend Response Format:**
```json
{
  "resultType": "vector",
  "series": [
    {
      "metric": {"__name__": "system.cpu_usage", "job": "prometheus"},
      "values": [[1671000000, 45.5]]
    }
  ]
}
```

### Task 2: Update Logs API Client

**Priority:** High  
**Effort:** 2 hours

The frontend expects `/logs` endpoint but backend has `/api/v1/telemetry/logs/query`.

**Changes Required:**
1. Update `frontend/src/lib/api.ts` to use correct endpoint
2. Update request body format to match backend expectations
3. Update response parsing to match backend response format

**Backend Request Format:**
```json
{
  "query": "{job=\"loki\"}",
  "limit": 100,
  "startTime": "2026-12-14T00:00:00Z",
  "endTime": "2026-12-14T01:00:00Z"
}
```

**Backend Response Format:**
```json
{
  "results": [
    {
      "stream": "loki",
      "values": [
        ["2026-12-14T00:00:00Z", "{\"level\":\"info\",\"message\":\"test\"}"]
      ]
    }
  ]
}
```

### Task 3: Add Missing Endpoints to Backend

**Priority:** Medium  
**Effort:** 4 hours

Add convenience endpoints that the frontend expects:

1. **GET `/metrics`** - Prometheus metrics endpoint (already exists, just needs to be accessible)
2. **GET `/logs`** - Convenience endpoint that wraps `/api/v1/telemetry/logs/query`
3. **GET `/api/v1/topology/subgraph`** - Already exists
4. **GET `/api/v1/topology/blast-radius`** - Already exists

### Task 4: Update Frontend Types

**Priority:** Medium  
**Effort:** 1 hour

Update TypeScript types to match actual backend response formats.

### Task 5: Implement Real-time WebSocket Server

**Priority:** High  
**Effort:** 8 hours

Implement WebSocket server for real-time updates:
- Topology changes
- Metric updates
- Log streaming
- Incident updates
- Investigation progress

### Task 6: Add Missing API Endpoints

**Priority:** Low  
**Effort:** 4 hours

Add any missing endpoints for complete API coverage:
- `/api/v1/agents/{id}` - Get single agent
- `/api/v1/agents/{id}` - Update agent
- `/api/v1/agents/{id}` - Delete agent
- `/api/v1/relationships` - Get relationships
- `/api/v1/relationships` - Create relationship
- `/api/v1/relationships/{id}` - Delete relationship

---

## Implementation Steps

### Step 1: Update API Client (2 hours)

Update `frontend/src/lib/api.ts`:

1. Change `/metrics` to `/api/v1/telemetry/metrics/query`
2. Change `/logs` to `/api/v1/telemetry/logs/query`
3. Update request/response formats

### Step 2: Update Backend Endpoints (4 hours)

Add convenience endpoints to `cmd/uptimefoundry/main.go`:

1. Add `/metrics` endpoint
2. Add `/logs` endpoint
3. Add agent CRUD endpoints

### Step 3: Update Frontend Types (1 hour)

Update `frontend/src/types/api.ts`:

1. Update response types to match backend
2. Add missing types

### Step 4: Implement WebSocket Server (8 hours)

Create `internal/controlplane/ws/server.go`:

1. WebSocket handler
2. Connection management
3. Real-time update broadcasting
4. Reconnection logic

### Step 5: Testing (4 hours)

1. Unit tests for API client
2. Integration tests for endpoints
3. E2E tests for frontend-backend connectivity

---

## Timeline

| Task | Duration | Dependencies |
|------|----------|--------------|
| Update API Client | 2 hours | - |
| Update Backend Endpoints | 4 hours | API Client update |
| Update Frontend Types | 1 hour | API Client update |
| Implement WebSocket Server | 8 hours | Backend endpoints |
| Testing | 4 hours | All tasks complete |
| **Total** | **19 hours** | - |

**Estimated Completion:** 2-3 days (working full-time)

---

## Success Criteria

- [ ] All frontend components can fetch data from backend
- [ ] No 404 errors in browser console
- [ ] Real-time updates working via WebSocket
- [ ] Error handling in place
- [ ] All API endpoints documented
- [ ] Tests passing

---

## Risk Assessment

| Risk | Impact | Mitigation |
|------|--------|------------|
| Backend response format mismatch | High | Update both frontend and backend to match |
| WebSocket library compatibility | Medium | Use well-tested library (gorilla/websocket) |
| Real-time update performance | Medium | Implement proper connection pooling |
| Authentication issues | Medium | Ensure auth token is passed correctly |

---

**Document Version:** 1.0  
**Last Updated:** December 14, 2026  
**Status:** Ready for Implementation
