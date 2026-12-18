<!-- SPDX-License-Identifier: Apache-2.0 -->
# Work Stream 3: Implementation Plan

**Date:** November 28, 2026  
**Author:** Vitalii Onisimchuk  
**Status:** Draft

---

## 1. Overview

This document provides a detailed implementation plan for Work Stream 3: Operator Web Console. The console will provide a web-based interface for managing agent topology, monitoring agent health, and executing remediation workflows.

### 1.1 Objectives

1. Provide a web-based operator console for managing agent topology
2. Enable visualization of agent relationships and dependencies
3. Support remediation workflow execution and approval
4. Provide real-time agent status updates via WebSocket/SSE
5. Maintain audit logs for all remediation actions

---

## 2. Implementation Phases

### Phase 1: Platform Foundation (Weeks 1-2)

**Goal:** Establish the foundational Go backend with REST API and authentication.

#### Week 1: Go Foundation (M1)

**Day 1-2: Repository Structure**
- [ ] Set up Go module structure
- [ ] Create directory layout following Go conventions
- [ ] Set up CI/CD pipeline (GitHub Actions)
- [ ] Configure Go modules and dependencies

**Day 3-4: REST API Framework**
- [ ] Implement REST API framework (chi or gin)
- [ ] Set up routing conventions
- [ ] Implement middleware (logging, recovery, CORS)
- [ ] Create base controller structure

**Day 5: Health and Configuration**
- [ ] Implement `/health` endpoint
- [ ] Implement `/ready` endpoint
- [ ] Create configuration validation
- [ ] Set up structured logging (zap or logrus)

**Deliverables:**
- Working Go module with basic structure
- REST API framework with health endpoints
- Structured logging configured
- CI/CD pipeline in place

#### Week 2: PostgreSQL Storage (M2)

**Day 1-2: Database Schema**
- [ ] Implement DDL for resource model
- [ ] Implement DDL for relationship model
- [ ] Create migration tool (golang-migrate)
- [ ] Implement database connection pool

**Day 3-4: Data Access Layer**
- [ ] Implement repository pattern
- [ ] Create base repository interface
- [ ] Implement generic query builder
- [ ] Set up connection pooling (pgx)

**Day 5: Authentication System**
- [ ] Implement JWT-based authentication
- [ ] Create user model and schema
- [ ] Implement token generation and validation
- [ ] Set up password hashing (bcrypt)

**Deliverables:**
- PostgreSQL schema with resource and relationship models
- Database migration tool configured
- REST API with authentication
- Repository pattern implemented

---

### Phase 2: Agent Topology (Weeks 3-4)

**Goal:** Implement agent topology data model and MCP Server interface.

#### Week 3: Agent Topology Data Model

**Day 1-2: Agent Schema Design**
- [ ] Define agent model (name, status, version, hostname)
- [ ] Define agent relationship model (parent-child, peer-to-peer)
- [ ] Define agent configuration schema
- [ ] Define agent metrics schema

**Day 3-4: Topology Database Schema**
- [ ] Implement agent tables in PostgreSQL
- [ ] Implement relationship tables
- [ ] Add indexes for performance
- [ ] Create migration scripts

**Day 5: Repository Implementation**
- [ ] Implement AgentRepository
- [ ] Implement RelationshipRepository
- [ ] Implement ConfigurationRepository
- [ ] Add CRUD operations

**Deliverables:**
- Agent topology database schema
- Repository implementations
- Agent CRUD API endpoints

#### Week 4: MCP Server Interface

**Day 1-2: MCP Protocol Implementation**
- [ ] Implement stdio transport
- [ ] Implement SSE transport
- [ ] Create tool definitions
- [ ] Create prompt templates

**Day 3-4: Agent Communication**
- [ ] Implement agent-to-controller communication
- [ ] Create status reporting endpoint
- [ ] Implement configuration sync
- [ ] Add heartbeat mechanism

**Day 5: WebSocket/SSE Server**
- [ ] Implement WebSocket server
- [ ] Implement SSE server
- [ ] Create client reconnection logic
- [ ] Add message queuing

**Deliverables:**
- MCP Server implementation (stdio and SSE)
- WebSocket/SSE server for real-time updates
- Agent communication protocol
- Heartbeat and status reporting

---

### Phase 3: Operator Console (Weeks 5-8)

**Goal:** Build the web-based operator console UI.

#### Week 5-6: Frontend Foundation

**Day 1-2: Technology Selection and Setup**
- [ ] Select frontend framework (React/Next.js recommended)
- [ ] Set up project structure
- [ ] Configure TypeScript
- [ ] Set up build pipeline

**Day 3-4: Authentication Integration**
- [ ] Implement OAuth2/OIDC flow
- [ ] Create login/logout pages
- [ ] Implement token refresh
- [ ] Set up protected routes

**Day 5: Basic UI Components**
- [ ] Create layout components (sidebar, header)
- [ ] Implement navigation
- [ ] Create common UI elements (buttons, forms)
- [ ] Set up theming

**Deliverables:**
- Frontend framework configured
- Authentication integrated
- Basic UI components created
- Protected routes implemented

#### Week 7-8: Topology Visualization

**Day 1-2: Topology Data Integration**
- [ ] Create API client for backend
- [ ] Implement topology data fetching
- [ ] Create data models for frontend
- [ ] Implement caching strategy

**Day 3-4: Graph Visualization**
- [ ] Select graph visualization library (D3.js, Cytoscape.js, or React Flow)
- [ ] Implement topology graph component
- [ ] Add zoom and pan functionality
- [ ] Implement node selection

**Day 5: Agent Details Panel**
- [ ] Create agent detail view
- [ ] Implement agent status display
- [ ] Add configuration view
- [ ] Create metrics panel

**Deliverables:**
- Topology graph visualization
- Agent detail views
- Real-time status updates
- Agent configuration management

---

### Phase 4: Remediation Workflow (Weeks 9-12)

**Goal:** Implement remediation workflow execution and approval.

#### Week 9-10: Remediation Engine

**Day 1-2: Remediation Schema**
- [ ] Define remediation action schema
- [ ] Implement remediation action model
- [ ] Create action templates
- [ ] Implement action validation

**Day 3-4: Approval Workflow**
- [ ] Implement approval request model
- [ ] Create approval workflow state machine
- [ ] Implement notification system
- [ ] Add approval UI

**Day 5: Remediation Execution**
- [ ] Implement action executor
- [ ] Create execution engine
- [ ] Add timeout handling
- [ ] Implement rollback logic

**Deliverables:**
- Remediation action schema
- Approval workflow implementation
- Remediation execution engine
- Timeout and rollback handling

#### Week 11-12: Audit and Hardening

**Day 1-2: Audit Logging**
- [ ] Implement audit log schema
- [ ] Create audit logger
- [ ] Add audit middleware
- [ ] Implement audit queries

**Day 3-4: Security Hardening**
- [ ] Implement rate limiting
- [ ] Add request validation
- [ ] Configure CORS properly
- [ ] Implement input sanitization

**Day 5: Testing and Documentation**
- [ ] Write integration tests
- [ ] Document API endpoints
- [ ] Create user documentation
- [ ] Performance testing

**Deliverables:**
- Complete audit logging
- Security-hardened API
- Comprehensive test suite
- Documentation complete

---

## 3. Technology Stack

### Backend
- **Language:** Go 1.21+
- **Web Framework:** Chi or Gin
- **Database:** PostgreSQL 15+
- **ORM/Query:** pgx with manual query building
- **Authentication:** JWT (golang-jwt/jwt)
- **Logging:** Zap or Logrus
- **Migrations:** golang-migrate
- **WebSocket:** gorilla/websocket or nats
- **SSE:** Standard HTTP server with Server-Sent Events

### Frontend
- **Framework:** React 18+ or Next.js 13+
- **Language:** TypeScript 5+
- **State Management:** Zustand or React Query
- **Styling:** Tailwind CSS
- **Graph Visualization:** React Flow or Cytoscape.js
- **Build Tool:** Vite
- **Testing:** Vitest + React Testing Library

### DevOps
- **Containerization:** Docker
- **Orchestration:** Kubernetes manifests
- **CI/CD:** GitHub Actions
- **Monitoring:** Prometheus + Grafana
- **Logging:** Loki

---

## 4. API Design

### 4.1 REST API Endpoints

#### Authentication
```
POST   /api/v1/auth/login
POST   /api/v1/auth/logout
POST   /api/v1/auth/refresh
GET    /api/v1/auth/me
```

#### Agents
```
GET    /api/v1/agents
POST   /api/v1/agents
GET    /api/v1/agents/:id
PUT    /api/v1/agents/:id
DELETE /api/v1/agents/:id
GET    /api/v1/agents/:id/status
```

#### Topology
```
GET    /api/v1/topology
GET    /api/v1/topology/:agentId/graph
POST   /api/v1/topology/:agentId/relationships
GET    /api/v1/relationships
DELETE /api/v1/relationships/:id
```

#### Configuration
```
GET    /api/v1/config
PUT    /api/v1/config
GET    /api/v1/agents/:id/config
PUT    /api/v1/agents/:id/config
```

#### Remediation
```
GET    /api/v1/remediations
POST   /api/v1/remediations
GET    /api/v1/remediations/:id
PUT    /api/v1/remediations/:id/approve
DELETE /api/v1/remediations/:id
```

#### Audit
```
GET    /api/v1/audit
GET    /api/v1/audit/:type
```

### 4.2 WebSocket/SSE Events

#### Server-to-Client
```
agent.status.update      - Agent status changed
agent.config.sync        - Configuration updated
remediation.approval     - Approval received
remediation.started      - Remediation started
remediation.completed    - Remediation completed
remediation.failed       - Remediation failed
```

#### Client-to-Server
```
agent.heartbeat          - Agent heartbeat
agent.config.request     - Request config sync
remediation.request      - Request remediation
```

---

## 5. Data Models

### 5.1 Agent Model
```typescript
interface Agent {
  id: string;
  name: string;
  hostname: string;
  status: AgentStatus;
  version: string;
  lastHeartbeat: string;
  createdAt: string;
  updatedAt: string;
  config: AgentConfig;
}

enum AgentStatus {
  Active,
  Inactive,
  Error,
  Maintenance
}

interface AgentConfig {
  capabilities: string[];
  permissions: string[];
  endpoints: Endpoint[];
}

interface Endpoint {
  url: string;
  port: number;
  protocol: string;
  secured: boolean;
}
```

### 5.2 Relationship Model
```typescript
interface Relationship {
  id: string;
  sourceAgentId: string;
  targetAgentId: string;
  type: RelationshipType;
  metadata: Record<string, unknown>;
  createdAt: string;
}

enum RelationshipType {
  Parent,
  Child,
  Peer,
  Upstream,
  Downstream
}
```

### 5.3 Remediation Model
```typescript
interface Remediation {
  id: string;
  title: string;
  description: string;
  action: string;
  targetAgentId: string[];
  status: RemediationStatus;
  requesterId: string;
  approverId?: string;
  createdAt: string;
  approvedAt?: string;
  completedAt?: string;
  logs: string[];
}

enum RemediationStatus {
  Pending,
  Approved,
  InProgress,
  Completed,
  Failed,
  Cancelled
}
```

---

## 6. Security Considerations

### 6.1 Authentication
- JWT tokens with short expiration (15 minutes)
- Refresh token rotation
- Password hashing with bcrypt
- Rate limiting on login attempts

### 6.2 Authorization
- Role-based access control (RBAC)
- Resource-level permissions
- Audit all privileged operations
- Principle of least privilege

### 6.3 Data Protection
- TLS for all communications
- Encrypted secrets
- Input validation and sanitization
- SQL injection prevention

### 6.4 Network Security
- Rate limiting
- CORS configuration
- Request size limits
- Timeout handling

---

## 7. Testing Strategy

### 7.1 Unit Tests
- Backend: Go test framework (target 80% coverage)
- Frontend: Vitest + React Testing Library

### 7.2 Integration Tests
- API endpoint testing with Testcontainers
- Database schema validation
- Authentication flow testing

### 7.3 E2E Tests
- Happy path scenarios
- Error handling
- Security scenarios

---

## 8. Monitoring and Observability

### 8.1 Backend Monitoring
- Health checks (`/health`, `/ready`)
- Request metrics
- Error tracking
- Slow query detection

### 8.2 Frontend Monitoring
- Error tracking (Sentry)
- Performance monitoring
- User analytics (anonymized)

### 8.3 Agent Monitoring
- Heartbeat tracking
- Status reporting
- Error aggregation

---

## 9. Deployment Strategy

### 9.1 Development
- Docker Compose for local development
- Hot reload for Go and TypeScript
- Local PostgreSQL instance

### 9.2 Staging
- Kubernetes deployment
- Load testing
- Security scanning

### 9.3 Production
- Kubernetes with multiple replicas
- Horizontal pod autoscaling
- Database replication
- Backup strategy

---

## 10. Success Criteria

### Week 2 (Phase 1 Complete)
- [ ] REST API endpoints responding
- [ ] Authentication working
- [ ] Database migrations applied
- [ ] CI/CD pipeline functional

### Week 4 (Phase 2 Complete)
- [ ] Agent CRUD working
- [ ] Topology data stored
- [ ] MCP Server responding
- [ ] WebSocket/SSE connections established

### Week 8 (Phase 3 Complete)
- [ ] Operator console accessible
- [ ] Topology visualization working
- [ ] Real-time updates functional
- [ ] Agent management complete

### Week 12 (Phase 4 Complete)
- [ ] Remediation workflow complete
- [ ] Audit logging functional
- [ ] Security hardened
- [ ] Documentation complete

---

## 11. Risks and Mitigations

| Risk | Impact | Mitigation |
|------|--------|------------|
| Backend foundation delays | High | Dedicated Week 1-2 for M1-M2 |
| Frontend framework selection | Medium | Evaluate 2-3 options, prototype |
| Agent topology complexity | Medium | Start simple, extend iteratively |
| MCP Server edge cases | Medium | Comprehensive testing |
| Scope creep | High | Strict milestone boundaries |

---

## 12. Timeline Summary

```
Week 1-2:  Platform Foundation (M1 + M2)
Week 3-4:  Agent Topology (M2/M3 extension + M7)
Week 5-8:  Operator Console UI
Week 9-12: Remediation Engine + Audit + Hardening
```

**Total Duration:** 12 weeks  
**Team Size:** 2-3 developers  
**Buffer:** 2 weeks for unforeseen issues

---

**Document Version:** 1.0  
**Last Updated:** November 28, 2026  
**Next Review:** After Phase 1 completion