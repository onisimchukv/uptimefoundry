// Native WebSocket client for UptimeFoundry control plane real-time updates.
// Speaks the Go gorilla/websocket JSON protocol:
//   Client -> Server: { type: "subscribe" | "unsubscribe" | "get_topology" | "ping", event?: string, cluster_id?: string }
//   Server -> Client: { type: string, event_type?: string, timestamp?: string, ... }

import type {
  WebSocketMessage,
  TopologyUpdateEvent,
  MetricsUpdateEvent,
  IncidentUpdateEvent,
  InvestigationUpdateEvent,
  ActionStatusEvent,
} from '../types/api';

const DEFAULT_WS_URL = process.env.NEXT_PUBLIC_WS_URL || 'ws://127.0.0.1:8080/ws';
const HEARTBEAT_INTERVAL_MS = 25_000;
const INITIAL_RECONNECT_DELAY_MS = 1_000;
const MAX_RECONNECT_DELAY_MS = 30_000;
const MAX_RECONNECT_ATTEMPTS = 10;

export type WebSocketState = 'disconnected' | 'connecting' | 'connected' | 'reconnecting';
type MessageHandler = (message: WebSocketMessage) => void;
type TicketProvider = () => Promise<string | null>;

interface ServerEnvelope extends Record<string, unknown> {
  type?: string;
  event_type?: string;
  payload?: unknown;
  timestamp?: string;
  correlationId?: string;
}

class WebSocketClient {
  private socket: WebSocket | null = null;
  private url: string;
  private state: WebSocketState = 'disconnected';
  private reconnectAttempts = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private heartbeatTimer: ReturnType<typeof setInterval> | null = null;
  private manualDisconnect = false;
  private handlers: Map<string, Set<MessageHandler>> = new Map();
  private pendingMessages: string[] = [];
  private ticketProvider: TicketProvider | null = null;
  private connectInFlight = false;

  constructor(url: string = DEFAULT_WS_URL) {
    this.url = url;
  }

  /**
   * Registers an async callback returning a short-lived single-use WS ticket
   * (e.g. from POST /api/v1/ws/ticket). Appended as ?ticket=<value> on upgrade.
   */
  setTicketProvider(provider: TicketProvider | null): void {
    this.ticketProvider = provider;
  }

  connect(url?: string): void {
    if (typeof window === 'undefined') {
      return;
    }
    if (url) {
      this.url = url;
    }
    if (
      this.connectInFlight ||
      (this.socket &&
        (this.socket.readyState === WebSocket.OPEN ||
          this.socket.readyState === WebSocket.CONNECTING))
    ) {
      return;
    }

    this.manualDisconnect = false;
    this.clearReconnectTimer();
    this.state = this.reconnectAttempts > 0 ? 'reconnecting' : 'connecting';
    this.connectInFlight = true;

    void this.openSocket();
  }

  private async openSocket(): Promise<void> {
    let targetURL = this.url;
    if (this.ticketProvider) {
      try {
        const ticket = await this.ticketProvider();
        if (ticket) {
          const sep = targetURL.includes('?') ? '&' : '?';
          targetURL = `${targetURL}${sep}ticket=${encodeURIComponent(ticket)}`;
        }
      } catch (error) {
        console.error('[WebSocket] Failed to acquire ticket:', error);
        this.connectInFlight = false;
        this.scheduleReconnect();
        return;
      }
    }

    if (this.manualDisconnect) {
      this.connectInFlight = false;
      return;
    }

    try {
      const ws = new WebSocket(targetURL);
      this.socket = ws;

      ws.onopen = () => {
        this.connectInFlight = false;
        this.state = 'connected';
        this.reconnectAttempts = 0;
        this.resubscribeAll();
        this.flushPending();
        this.startHeartbeat();
      };

      ws.onmessage = (event: MessageEvent) => {
        if (typeof event.data !== 'string') {
          return;
        }
        try {
          const parsed = JSON.parse(event.data) as ServerEnvelope;
          this.handleMessage(parsed);
        } catch (error) {
          console.error('[WebSocket] Failed to parse message:', error);
        }
      };

      ws.onerror = (event) => {
        console.error('[WebSocket] Connection error:', event);
      };

      ws.onclose = () => {
        this.connectInFlight = false;
        this.stopHeartbeat();
        this.socket = null;
        if (this.manualDisconnect) {
          this.state = 'disconnected';
          return;
        }
        this.scheduleReconnect();
      };
    } catch (error) {
      this.connectInFlight = false;
      console.error('[WebSocket] Failed to create socket:', error);
      this.scheduleReconnect();
    }
  }

  private scheduleReconnect(): void {
    if (this.reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
      this.state = 'disconnected';
      console.warn('[WebSocket] Max reconnection attempts reached');
      return;
    }

    this.state = 'reconnecting';
    const expDelay = Math.min(
      INITIAL_RECONNECT_DELAY_MS * Math.pow(2, this.reconnectAttempts),
      MAX_RECONNECT_DELAY_MS
    );
    const jitter = expDelay * 0.2 * Math.random();
    const delay = Math.max(250, Math.round(expDelay - jitter));
    this.reconnectAttempts += 1;

    this.clearReconnectTimer();
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, delay);
  }

  private startHeartbeat(): void {
    this.stopHeartbeat();
    this.heartbeatTimer = setInterval(() => {
      if (this.isConnected()) {
        this.sendRaw({ type: 'ping' });
      }
    }, HEARTBEAT_INTERVAL_MS);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer !== null) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private handleMessage(raw: ServerEnvelope): void {
    const channel = raw.type || raw.event_type;
    if (!channel || channel === 'pong') {
      return;
    }

    const message: WebSocketMessage = {
      type: channel,
      payload: raw.payload !== undefined ? raw.payload : raw,
      timestamp: typeof raw.timestamp === 'string' ? raw.timestamp : new Date().toISOString(),
      correlationId: typeof raw.correlationId === 'string' ? raw.correlationId : undefined,
    };

    const channelHandlers = this.handlers.get(channel);
    if (!channelHandlers) {
      return;
    }
    channelHandlers.forEach((handler) => {
      try {
        handler(message);
      } catch (error) {
        console.error(`[WebSocket] Error handling ${channel}:`, error);
      }
    });
  }

  private resubscribeAll(): void {
    this.handlers.forEach((set, eventType) => {
      if (set.size > 0) {
        this.sendRaw({ type: 'subscribe', event: eventType });
      }
    });
  }

  private flushPending(): void {
    if (!this.isConnected() || this.pendingMessages.length === 0) {
      return;
    }
    const queue = this.pendingMessages.splice(0, this.pendingMessages.length);
    for (const encoded of queue) {
      this.socket?.send(encoded);
    }
  }

  private sendRaw(message: Record<string, unknown>): void {
    const encoded = JSON.stringify(message);
    if (this.isConnected()) {
      this.socket!.send(encoded);
      return;
    }
    if (this.pendingMessages.length < 100) {
      this.pendingMessages.push(encoded);
    }
  }

  subscribe(eventType: string, handler: MessageHandler): () => void {
    let set = this.handlers.get(eventType);
    const isFirst = !set || set.size === 0;
    if (!set) {
      set = new Set();
      this.handlers.set(eventType, set);
    }
    set.add(handler);

    if (typeof window !== 'undefined') {
      this.connect();
      if (isFirst) {
        this.sendRaw({ type: 'subscribe', event: eventType });
      }
    }

    return () => {
      const current = this.handlers.get(eventType);
      if (!current) {
        return;
      }
      current.delete(handler);
      if (current.size === 0) {
        this.handlers.delete(eventType);
        if (this.isConnected()) {
          this.sendRaw({ type: 'unsubscribe', event: eventType });
        }
      }
    };
  }

  subscribeTopology(onUpdate: (data: TopologyUpdateEvent) => void): () => void {
    return this.subscribe('topology:update', (msg) => onUpdate(msg as TopologyUpdateEvent));
  }

  subscribeMetrics(onUpdate: (data: MetricsUpdateEvent) => void): () => void {
    return this.subscribe('metrics:update', (msg) => onUpdate(msg as MetricsUpdateEvent));
  }

  subscribeIncidents(onUpdate: (data: IncidentUpdateEvent) => void): () => void {
    return this.subscribe('incident:update', (msg) => onUpdate(msg as IncidentUpdateEvent));
  }

  subscribeInvestigations(onUpdate: (data: InvestigationUpdateEvent) => void): () => void {
    return this.subscribe('investigation:update', (msg) =>
      onUpdate(msg as InvestigationUpdateEvent)
    );
  }

  subscribeAgents(onUpdate: (data: WebSocketMessage) => void): () => void {
    return this.subscribe('agent:update', onUpdate);
  }

  subscribeActionStatus(onUpdate: (data: ActionStatusEvent) => void): () => void {
    return this.subscribe('action:status', (msg) => onUpdate(msg as ActionStatusEvent));
  }

  requestTopology(clusterId = 'default'): void {
    this.connect();
    this.sendRaw({ type: 'get_topology', cluster_id: clusterId });
  }

  send(type: string, payload?: unknown): void {
    this.connect();
    this.sendRaw(
      payload && typeof payload === 'object' && !Array.isArray(payload)
        ? { type, ...(payload as Record<string, unknown>) }
        : { type, payload }
    );
  }

  disconnect(): void {
    this.manualDisconnect = true;
    this.clearReconnectTimer();
    this.stopHeartbeat();
    this.pendingMessages = [];
    if (this.socket) {
      this.socket.close(1000, 'client disconnect');
      this.socket = null;
    }
    this.state = 'disconnected';
  }

  isConnected(): boolean {
    return this.socket !== null && this.socket.readyState === WebSocket.OPEN;
  }

  getState(): WebSocketState {
    return this.state;
  }
}

export const wsClient = new WebSocketClient();

export default wsClient;
