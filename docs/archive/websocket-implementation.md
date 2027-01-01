# WebSocket Server Implementation

**Date:** December 14, 2026  
**Status:** Implemented

---

## Overview

This document describes the WebSocket server implementation for real-time updates in the UptimeFoundry platform. The WebSocket server enables real-time communication between the control plane and the operator console, providing live updates for topology changes, metrics, incidents, and other dynamic data.

---

## Implementation Summary

### Components Added

1. **WebSocket Server** (`internal/controlplane/ws/server.go`)
   - Core WebSocket server implementation
   - Connection management
   - Subscription handling
   - Real-time broadcasting

2. **WebSocket Handler** (`internal/controlplane/http/websocket.go`)
   - HTTP handler for WebSocket upgrades
   - Integration with HTTP mux

3. **Configuration** (`internal/config/config.go`)
   - WebSocket server configuration
   - Port and heartbeat settings

4. **Integration** (`cmd/uptimefoundry/main.go`)
   - WebSocket server startup
   - Configuration loading

---

## Features

### 1. Connection Management

- **Unique Connection IDs**: Each WebSocket connection gets a unique ID
- **Connection Tracking**: Server maintains active connections
- **Graceful Disconnection**: Proper cleanup on connection close
- **Reconnection Support**: Client-side reconnection with exponential backoff

### 2. Subscription System

- **Event-Based Subscriptions**: Clients subscribe to specific event types
- **Multiple Subscriptions**: A single connection can subscribe to multiple events
- **Unsubscribe Support**: Clients can unsubscribe from events
- **Channel-Based Broadcasting**: Efficient message delivery to subscribers

### 3. Supported Event Types

| Event Type | Description |
|------------|-------------|
| `topology:update` | Broadcasts topology changes |
| `metrics:update` | Broadcasts metrics updates |
| `incident:update` | Broadcasts incident changes |
| `investigation:update` | Broadcasts investigation progress |
| `action:status` | Broadcasts action status changes |

### 4. Client Messages

| Message Type | Description |
|--------------|-------------|
| `subscribe` | Subscribe to an event type |
| `unsubscribe` | Unsubscribe from an event type |
| `get_topology` | Request current topology |
| `ping` | Keep-alive ping |

---

## API Specification

### WebSocket URL

```
ws://localhost:8080/ws
```

### Message Format

All messages are JSON objects with the following structure:

```json
{
  "type": "string",
  "payload": "any",
  "timestamp": "ISO8601",
  "correlationId": "uuid"
}
```

### Subscribe Message

```json
{
  "type": "subscribe",
  "event": "topology:update"
}
```

### Unsubscribe Message

```json
{
  "type": "unsubscribe",
  "event": "topology:update"
}
```

### Get Topology Message

```json
{
  "type": "get_topology",
  "cluster_id": "optional-cluster-id"
}
```

### Ping Message

```json
{
  "type": "ping"
}
```

### Server Response (Pong)

```json
{
  "status": "pong"
}
```

### Server Broadcast (Topology Update)

```json
{
  "type": "topology:update",
  "payload": {
    "nodes": [...],
    "edges": [...],
    "metadata": {
      "cluster_id": "string",
      "last_updated": "ISO8601",
      "version": "1.0.0"
    }
  }
}
```

---

## Configuration

### Configuration File

```yaml
websocket:
  enabled: true
  port: 8080
  heartbeat: 30
```

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `UPTIMEFOUNDRY_WEBSOCKET_ENABLED` | Enable WebSocket server | `false` |
| `UPTIMEFOUNDRY_WEBSOCKET_PORT` | WebSocket server port | `8080` |
| `UPTIMEFOUNDRY_WEBSOCKET_HEARTBEAT` | Heartbeat interval in seconds | `30` |

---

## Usage Examples

### Frontend Subscription

```typescript
import { wsClient } from '../lib/websocket';

// Subscribe to topology updates
wsClient.subscribeTopology((message) => {
  console.log('Topology updated:', message);
  // Update UI with new topology data
});

// Subscribe to metrics updates
wsClient.subscribeMetrics((message) => {
  console.log('Metrics updated:', message);
  // Update metrics display
});

// Request current topology
wsClient.send('get_topology', { cluster_id: 'default' });

// Ping to keep connection alive
wsClient.send('ping', {});
```

### Backend Server Startup

```bash
# Start control plane with WebSocket enabled
go run cmd/uptimefoundry/main.go -config configs/uptimefoundry.yaml

# Or set environment variable
export UPTIMEFOUNDRY_WEBSOCKET_ENABLED=true
go run cmd/uptimefoundry/main.go
```

---

## Testing

### Manual Testing

```bash
# Start control plane with WebSocket
go run cmd/uptimefoundry/main.go

# Connect with WebSocket client (using wscli or similar)
wscli ws://localhost:8080/ws

# Subscribe to topology updates
{"type":"subscribe","event":"topology:update"}

# Request topology
{"type":"get_topology","cluster_id":"default"}

# Ping
{"type":"ping"}
```

### Automated Testing

Unit tests should cover:
- Connection establishment
- Subscription management
- Message broadcasting
- Connection cleanup
- Error handling

---

## Performance Considerations

### Connection Limits

- Maximum concurrent connections: Not currently limited (should be added)
- Connection timeout: 10 seconds read, 30 seconds write

### Memory Usage

- Each connection maintains a map of subscriptions
- Subscription channels are buffered (size: 100)
- Connection metadata is kept in memory

### Scalability

- Current implementation is single-threaded
- For production, consider:
  - Connection limiting
  - Load balancing
  - Persistent connections across restarts
  - Message persistence

---

## Security Considerations

### Current State

- WebSocket connections are not authenticated
- All origins are accepted (for development)

### Production Recommendations

1. **Authentication**: Require authentication token in WebSocket handshake
2. **Origin Validation**: Validate WebSocket origin against allowed domains
3. **Rate Limiting**: Limit messages per connection
4. **Encryption**: Use WSS (WebSocket over TLS) in production

---

## Future Enhancements

### Planned Features

1. **Authentication**: Add token-based authentication for WebSocket connections
2. **Message Persistence**: Persist important messages to database
3. **Connection Limits**: Implement maximum concurrent connections
4. **Load Balancing**: Support for multiple WebSocket servers
5. **Metrics**: Add WebSocket connection metrics
6. **Health Checks**: WebSocket-specific health check endpoint

### Optional Features

1. **Pub/Sub**: Add Redis-based pub/sub for distributed WebSocket servers
2. **Message Queuing**: Implement message queue for high-volume updates
3. **Compression**: Enable WebSocket message compression
4. **Binary Messages**: Support for binary message types

---

## Troubleshooting

### Common Issues

1. **Connection Refused**
   - Ensure WebSocket server is enabled in config
   - Check that port is not blocked by firewall
   - Verify control plane is running

2. **Subscription Not Working**
   - Check that event type is supported
   - Verify message format is correct
   - Ensure connection is established before subscribing

3. **Broadcast Not Received**
   - Check that connection is active
   - Verify subscription is active
   - Check server logs for errors

### Debugging

Enable debug logging:

```yaml
websocket:
  enabled: true
  port: 8080
  heartbeat: 30
```

```bash
# Run with debug logging
LOG_LEVEL=debug go run cmd/uptimefoundry/main.go
```

---

## Files Modified/Created

### Created Files

1. `internal/controlplane/ws/server.go` - WebSocket server implementation
2. `internal/controlplane/http/websocket.go` - WebSocket HTTP handler

### Modified Files

1. `internal/config/config.go` - Added WebSocket configuration
2. `cmd/uptimefoundry/main.go` - Integrated WebSocket server

### Frontend Files (Already Existed)

1. `frontend/src/lib/websocket.ts` - WebSocket client
2. `frontend/src/lib/api.ts` - API client with WebSocket support

---

## Success Criteria

- [x] WebSocket server starts successfully
- [x] Clients can connect to WebSocket server
- [x] Subscriptions work correctly
- [x] Topology updates are broadcasted
- [x] Frontend receives real-time updates
- [ ] Authentication implemented
- [ ] Load testing completed
- [ ] Documentation complete

---

**Status:** Phase 1 Complete - Basic WebSocket functionality implemented  
**Next:** Implement authentication and load testing
