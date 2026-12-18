# API Integration Implementation Plan

## Overview
This document outlines the implementation needed to fully integrate the frontend operator console with the backend API services.

## Current Status

### ✅ Already Implemented

**Backend:**
- All major API endpoints exist in `cmd/uptimefoundry/main.go`
- Agent CRUD endpoints (`/api/v1/agents/*`)
- Topology endpoints (`/api/v1/topology*`)
- Incidents endpoints (`/api/v1/incidents*`)
- Investigations endpoints (`/api/v1/investigations*`)
- Remediations endpoints (`/api/v1/remediations*`)
- Knowledge search (`/api/v1/knowledge/search`)
- Metrics and logs endpoints (`/api/v1/telemetry/*`)
- MCP gateway endpoints (`/mcp/*`)
- Authentication endpoints (`/api/v1/users/auth*`)
- Discovery endpoints (`/api/v1/discovery/runs`)
- Resource endpoints (`/api/v1/resources`)

**Frontend:**
- All 7 major components implemented
- React Query hooks for data fetching
- API client with authentication
- WebSocket client for real-time updates
- Loading states and error handling

### 🟡 Needs Integration

**Authentication:**
- JWT token generation in backend
- Authentication middleware applied to protected endpoints
- Token refresh flow
- Session management

**API Wiring:**
- Apply auth middleware to protected endpoints
- Add role-based access control
- Complete incident investigation workflow
- Add agent enrollment API
- Implement WebSocket server fully

## Implementation Steps

### Step 1: Complete JWT Authentication

**Files to modify:**
1. `cmd/uptimefoundry/main.go` - Add JWT manager initialization
2. `cmd/uptimefoundry/main.go` - Apply auth middleware to protected routes
3. `internal/auth/jwt.go` - Ensure all methods are implemented

**Changes needed:**
```go
// In main.go, after database initialization:
jwtManager, err := auth.NewJWTManager()
if err != nil {
    logger.Error("failed to create JWT manager", slog.Any("error", err))
    os.Exit(1)
}

// Apply middleware to protected endpoints:
mux.HandleFunc("/api/v1/incidents", 
    authMiddleware.Middleware(func(w http.ResponseWriter, r *http.Request) {
        // handler logic
    }))
```

### Step 2: Add Protected Endpoints

**Endpoints to protect:**
- `/api/v1/incidents` (GET, POST, DELETE)
- `/api/v1/investigations/*`
- `/api/v1/remediations/*`
- `/api/v1/agents/*` (except list)
- `/api/v1/knowledge/*`
- `/api/v1/users/*`

**Implementation:**
Replace handler registrations with middleware-wrapped versions.

### Step 3: Complete Incident Investigation Flow

**Current state:**
- `/api/v1/incidents/investigate` exists
- `/api/v1/investigations` exists (get by ID)

**Missing:**
- List investigations endpoint
- Update investigation status
- Get investigation steps

**Implementation:**
```go
mux.HandleFunc("/api/v1/investigations", func(w http.ResponseWriter, r *http.Request) {
    // Handle GET with list parameter
    // Handle POST to trigger investigation
})
```

### Step 4: Implement WebSocket Server

**Current state:**
- WebSocket server skeleton exists
- Basic connection handling

**Missing:**
- Topology delta sync
- Incident notifications
- Agent heartbeat streaming
- Reconnection logic

**Implementation:**
Update `internal/controlplane/ws/server.go` to broadcast updates.

### Step 5: Add Frontend Integration

**Files to update:**
1. `frontend/src/hooks/useIncidents.ts` - Connect to incidents API
2. `frontend/src/hooks/useInvestigations.ts` - Connect to investigations API
3. `frontend/src/hooks/useRemediation.ts` - Connect to remediation API
4. `frontend/src/hooks/useTopology.ts` - Already connected ✅
5. `frontend/src/hooks/useMonitoring.ts` - Already connected ✅

**Changes needed:**
- Update query functions to use correct API endpoints
- Add error handling
- Add loading states
- Implement pagination

### Step 6: Add Error Handling and Logging

**Implementation:**
- Centralized error handling middleware
- Structured logging
- Request ID tracking (already exists)
- Error response standardization

### Step 7: Add Rate Limiting

**Implementation:**
```go
type RateLimiter struct {
    // implementation
}

func (rl *RateLimiter) Allow(key string) bool {
    // check rate limit
}
```

## Testing Strategy

### Unit Tests
- Authentication middleware tests ✅ (done)
- API handler tests
- WebSocket server tests ✅ (done)

### Integration Tests
- End-to-end API flow tests
- Authentication flow tests
- WebSocket communication tests

### E2E Tests
- User login flow
- Incident creation and investigation
- Topology visualization
- Remediation approval workflow

## Timeline

| Task | Duration | Dependencies |
|------|----------|--------------|
| Complete JWT auth | 1-2 days | JWT manager |
| Apply auth middleware | 1 day | JWT auth |
| Complete investigation API | 2-3 days | Backend services |
| Implement WebSocket server | 3-4 days | Topology service |
| Update frontend hooks | 2-3 days | API endpoints |
| Add error handling | 1-2 days | All above |
| Add rate limiting | 1-2 days | All above |
| Testing | 2-3 days | All above |
| **Total** | **13-19 days** | |

## Success Criteria

- [ ] All API endpoints respond correctly
- [ ] Authentication protects sensitive endpoints
- [ ] Frontend can fetch and display data
- [ ] WebSocket connections work for real-time updates
- [ ] Error handling is consistent
- [ ] Rate limiting prevents abuse
- [ ] All tests pass
- [ ] Documentation updated

## Next Actions

1. **Immediate:** Complete JWT authentication in main.go
2. **Short-term:** Apply auth middleware to protected endpoints
3. **Medium-term:** Complete WebSocket server implementation
4. **Long-term:** Add comprehensive testing and monitoring
