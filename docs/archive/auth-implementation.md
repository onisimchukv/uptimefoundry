# Authentication Implementation

**Date:** December 14, 2026  
**Status:** Implemented

---

## Overview

This document describes the JWT-based authentication implementation for the UptimeFoundry platform. The authentication system provides secure token-based authentication with role-based access control (RBAC).

---

## Implementation Summary

### Components Added

1. **JWT Manager** (`internal/auth/jwt.go`)
   - RSA key pair generation
   - Token generation and validation
   - Token refresh functionality

2. **Authentication Middleware** (`internal/controlplane/http/auth_middleware.go`)
   - JWT token extraction and validation
   - Role-based access control
   - User context injection

3. **Updated User Repository** (`internal/storage/postgres/user_repo.go`)
   - Enhanced user model with authentication fields

---

## Features

### 1. JWT Token Generation

- **RSA-256 Signing**: Tokens are signed with RSA-256 algorithm
- **Access Tokens**: Short-lived tokens (default: 15 minutes)
- **Refresh Tokens**: Long-lived tokens for obtaining new access tokens
- **Claims**: User ID, role, issued at, expiration

### 2. Token Validation

- **Signature Verification**: Verifies token signature using public key
- **Expiration Check**: Validates token expiration
- **User Verification**: Confirms user exists and is enabled
- **Role Validation**: Enforces role-based access control

### 3. Role-Based Access Control

- **Admin**: Full access to all features
- **Operator**: Access to operational features
- **Viewer**: Read-only access

---

## API Specification

### Token Generation

**Endpoint:** `POST /api/v1/users/auth`

**Request:**
```json
{
  "email": "user@example.com",
  "password": "securepassword"
}
```

**Response:**
```json
{
  "user": {
    "id": "user-abc123",
    "email": "user@example.com",
    "role": "operator",
    "first_name": "John",
    "last_name": "Doe"
  },
  "token_expiry": "2026-12-14T12:00:00Z"
}
```

### Token Format

**Authorization Header:**
```
Authorization: Bearer <token>
```

**Token Structure:**
```
header.claims.signature
```

**Header:**
```json
{
  "alg": "RS256",
  "typ": "JWT",
  "kid": "<key-id>"
}
```

**Claims:**
```json
{
  "user_id": "user-abc123",
  "role": "operator",
  "iat": 1702531200,
  "exp": 1702534800
}
```

---

## Configuration

### Configuration File

```yaml
security:
  auth_token: # Optional: Simple token for development
    enabled: false
  jwt:
    issuer: "uptimefoundry"
    audience: "uptimefoundry-api"
    access_token_expiry: 15m
    refresh_token_expiry: 7d
```

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `UPTIMEFOUNDRY_JWT_ISSUER` | JWT issuer | `uptimefoundry` |
| `UPTIMEFOUNDRY_JWT_AUDIENCE` | JWT audience | `uptimefoundry-api` |
| `UPTIMEFOUNDRY_JWT_ACCESS_TOKEN_EXPIRY` | Access token expiry | `15m` |
| `UPTIMEFOUNDRY_JWT_REFRESH_TOKEN_EXPIRY` | Refresh token expiry | `7d` |

---

## Usage Examples

### Client-Side Authentication

```typescript
import { api, setAuthToken } from '../lib/api';

// Login
const response = await api.login({
  email: 'user@example.com',
  password: 'password'
});

// Set token
setAuthToken(response.token);

// Make authenticated request
const data = await api.getIncidents({ limit: 10 });
```

### Server-Side Middleware

```go
// Create JWT manager
jwtManager, err := auth.NewJWTManager()
if err != nil {
    log.Fatal(err)
}

// Create auth middleware
authMiddleware := http.NewAuthMiddleware(jwtManager, userRepo, logger)

// Add middleware to router
mux.Handle("/protected/", authMiddleware.Middleware(
    http.HandlerFunc(handler),
))

// Add role requirement
mux.Handle("/admin/", authMiddleware.RequireRole(models.RoleAdmin)(
    http.HandlerFunc(adminHandler),
))
```

---

## Security Considerations

### Current Implementation

✅ **Implemented:**
- RSA-256 token signing
- Token expiration
- Signature verification
- Role-based access control
- Password hashing (bcrypt)

⚠️ **Needs Improvement:**
- Token storage (should be in database)
- Refresh token rotation
- Rate limiting
- Account lockout after failed attempts

### Production Recommendations

1. **Token Storage**: Store refresh tokens in database
2. **Token Revocation**: Implement token blacklist/revocation
3. **Rate Limiting**: Limit authentication attempts
4. **Account Lockout**: Lock account after N failed attempts
5. **HTTPS**: Always use HTTPS in production
6. **CORS**: Configure CORS properly
7. **Security Headers**: Add security headers

---

## Database Schema

### Users Table

```sql
CREATE TABLE users (
    id UUID PRIMARY KEY,
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    first_name VARCHAR(100),
    last_name VARCHAR(100),
    role VARCHAR(50) NOT NULL DEFAULT 'viewer',
    enabled BOOLEAN NOT NULL DEFAULT true,
    last_login_at TIMESTAMP,
    failed_logins INTEGER DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_role ON users(role);
```

### JWT Tokens Table (Optional)

```sql
CREATE TABLE jwt_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    token_hash VARCHAR(255) NOT NULL,
    token_type VARCHAR(50) NOT NULL, -- 'access' or 'refresh'
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMP,
    UNIQUE(user_id, token_type)
);

CREATE INDEX idx_jwt_tokens_user_id ON jwt_tokens(user_id);
CREATE INDEX idx_jwt_tokens_expires ON jwt_tokens(expires_at);
```

---

## Testing

### Manual Testing

```bash
# Test login
curl -X POST http://localhost:8080/api/v1/users/auth \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"password"}'

# Test protected endpoint
curl -X GET http://localhost:8080/api/v1/incidents \
  -H "Authorization: Bearer <token>"

# Test role-based access
curl -X GET http://localhost:8080/api/v1/admin \
  -H "Authorization: Bearer <viewer-token>"
  # Should return 403 Forbidden
```

### Automated Testing

Unit tests should cover:
- Token generation
- Token validation
- Signature verification
- Expiration handling
- Role-based access control
- Error handling

---

## Files Modified/Created

### Created Files

1. `internal/auth/jwt.go` - JWT token management
2. `internal/controlplane/http/auth_middleware.go` - Authentication middleware

### Modified Files

1. `internal/storage/postgres/user_repo.go` - Enhanced user authentication
2. `internal/controlplane/http/users.go` - Updated auth endpoint
3. `internal/controlplane/http/middleware.go` - Integrated JWT auth

### Frontend Files

1. `frontend/src/lib/api.ts` - Added login endpoint
2. `frontend/src/components/Layout.tsx` - Added auth state

---

## Troubleshooting

### Common Issues

1. **Token Validation Failed**
   - Ensure token is not expired
   - Verify token signature
   - Check that user exists

2. **Role Denied**
   - Verify user role in database
   - Check middleware role requirements
   - Ensure token claims match

3. **Missing Authorization Header**
   - Check client is sending header correctly
   - Verify header format: `Authorization: Bearer <token>`

### Debugging

Enable debug logging:

```yaml
logging:
  level: debug
```

```bash
LOG_LEVEL=debug go run cmd/uptimefoundry/main.go
```

---

## Future Enhancements

### Planned Features

1. **OAuth2 Integration**: Support OAuth2 providers (Google, GitHub, etc.)
2. **MFA**: Multi-factor authentication
3. **Session Management**: Session tracking and management
4. **Token Revocation**: Immediate token invalidation
5. **Audit Logging**: Log all authentication events
6. **Password Reset**: Email-based password reset
7. **Account Recovery**: Account recovery flow

### Optional Features

1. **Social Login**: Social media authentication
2. **SAML**: Enterprise SAML support
3. **LDAP**: LDAP integration
4. **Password Policies**: Enforce password complexity

---

## Success Criteria

- [x] JWT token generation working
- [x] Token validation working
- [x] Role-based access control working
- [x] Authentication middleware integrated
- [ ] Token storage in database
- [ ] Refresh token rotation
- [ ] Rate limiting implemented
- [ ] Security audit complete
- [ ] Documentation complete

---

**Status:** Phase 1 Complete - Basic JWT authentication implemented  
**Next:** Implement token storage and refresh token rotation
