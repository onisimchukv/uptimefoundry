// API client for UptimeFoundry control plane

import axios, {
  AxiosInstance,
  AxiosRequestConfig,
  AxiosResponse,
  InternalAxiosRequestConfig,
} from 'axios';
import { v4 as uuidv4 } from 'uuid';
import { wsClient } from './websocket';
import type {
  ApiResponse,
  TopologyResponse,
  MetricsResponse,
  LogsResponse,
  IncidentsResponse,
  InvestigationResponse,
  InvestigationsResponse,
  ActionsResponse,
  ActionApprovalRequest,
  InvestigationRequest,
  LogsRequest,
  MetricsRequest,
  IncidentsRequest,
  TopologyRequest,
  IncidentCreateRequest,
  IncidentUpdateRequest,
  ActionsRequest,
  RemediationAction,
  Incident,
  MonitoringResponse,
  LogEntry,
  DashboardResponse,
} from '../types/api';
import type {
  InvestigationResult,
  InvestigationFinding,
  InvestigationStatus,
} from '../types';

// Configuration
const API_BASE_URL = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:8080/api/v1';

// Create axios instance
const client: AxiosInstance = axios.create({
  baseURL: API_BASE_URL,
  timeout: 30000,
  headers: {
    'Content-Type': 'application/json',
  },
});

// Request interceptor for auth token
const ACCESS_TOKEN_KEY = 'uptimefoundry_access_token';
const REFRESH_TOKEN_KEY = 'uptimefoundry_refresh_token';

let accessToken: string | null = null;
let refreshToken: string | null = null;
let refreshInFlight: Promise<string | null> | null = null;
let onUnauthorizedHandler: (() => void) | null = null;

export function setOnUnauthorizedHandler(handler: (() => void) | null): void {
  onUnauthorizedHandler = handler;
}

export function setAuthToken(token: string, nextRefreshToken?: string): void {
  accessToken = token;
  client.defaults.headers.common['Authorization'] = `Bearer ${token}`;
  if (nextRefreshToken !== undefined) {
    refreshToken = nextRefreshToken;
  }
  if (typeof window !== 'undefined') {
    window.sessionStorage.setItem(ACCESS_TOKEN_KEY, token);
    if (nextRefreshToken) {
      window.sessionStorage.setItem(REFRESH_TOKEN_KEY, nextRefreshToken);
    }
  }
  wsClient.setTicketProvider(async () => {
    const ticket = await requestWSTicket();
    return ticket;
  });
}

export function restoreAuthSession(): boolean {
  if (typeof window === 'undefined') {
    return false;
  }
  const storedAccess = window.sessionStorage.getItem(ACCESS_TOKEN_KEY);
  const storedRefresh = window.sessionStorage.getItem(REFRESH_TOKEN_KEY);
  if (storedRefresh) {
    refreshToken = storedRefresh;
  }
  if (storedAccess) {
    setAuthToken(storedAccess, storedRefresh ?? undefined);
    return true;
  }
  return false;
}

export function clearAuthToken(): void {
  accessToken = null;
  refreshToken = null;
  delete client.defaults.headers.common['Authorization'];
  wsClient.setTicketProvider(null);
  if (typeof window !== 'undefined') {
    window.sessionStorage.removeItem(ACCESS_TOKEN_KEY);
    window.sessionStorage.removeItem(REFRESH_TOKEN_KEY);
  }
}

async function tryRefreshAccessToken(): Promise<string | null> {
  if (!refreshToken && typeof window !== 'undefined') {
    refreshToken = window.sessionStorage.getItem(REFRESH_TOKEN_KEY);
  }
  if (!refreshToken) {
    return null;
  }
  if (refreshInFlight) {
    return refreshInFlight;
  }
  refreshInFlight = (async () => {
    try {
      const resp = await axios.post<{ auth_token?: string; access_token?: string; refresh_token?: string }>(
        `${API_BASE_URL}/users/refresh`,
        { refresh_token: refreshToken },
        { headers: { 'Content-Type': 'application/json' } }
      );
      const nextAccess = resp.data?.auth_token || resp.data?.access_token;
      if (!nextAccess) {
        return null;
      }
      setAuthToken(nextAccess, resp.data?.refresh_token);
      return nextAccess;
    } catch {
      return null;
    } finally {
      refreshInFlight = null;
    }
  })();
  return refreshInFlight;
}

export async function requestWSTicket(): Promise<string | null> {
  if (!accessToken) {
    return null;
  }
  const resp = await client.post<unknown, { ticket?: string }>('/ws/ticket');
  return resp?.ticket ?? null;
}

// Request interceptor to add request ID
client.interceptors.request.use(
  (config: InternalAxiosRequestConfig) => {
    config.headers['X-Request-ID'] = uuidv4();
    return config;
  },
  (error) => {
    return Promise.reject(error);
  }
);

// Response interceptor for error handling & single-retry JWT refresh
client.interceptors.response.use(
  (response: AxiosResponse) => response.data,
  async (error) => {
    const response = error.response;
    const originalRequest = error.config as (InternalAxiosRequestConfig & { _retry?: boolean }) | undefined;
    const requestUrl = originalRequest?.url || '';
    const isAuthEndpoint = requestUrl.includes('/users/auth') || requestUrl.includes('/users/refresh');

    if (response?.status === 401 && originalRequest && !originalRequest._retry && !isAuthEndpoint) {
      originalRequest._retry = true;
      const newToken = await tryRefreshAccessToken();
      if (newToken) {
        originalRequest.headers['Authorization'] = `Bearer ${newToken}`;
        return client(originalRequest);
      }
    }

    if (response?.status === 401 && !isAuthEndpoint) {
      clearAuthToken();
      if (onUnauthorizedHandler) {
        onUnauthorizedHandler();
      }
    }
    return Promise.reject({
      success: false,
      error: {
        code: response?.status.toString() || 'NETWORK_ERROR',
        message: response?.data?.message || response?.data?.error || error.message || 'Request failed',
        details: response?.data?.details,
        requestId: response?.headers?.['x-request-id'],
      },
      timestamp: new Date().toISOString(),
    });
  }
);

// ============ Topology API ============

export async function getTopology(
  params: TopologyRequest
): Promise<TopologyResponse> {
  // Response interceptor already unwraps AxiosResponse.data, and baseURL includes /api/v1.
  // GET /topology accepts format, depth and cluster-id (backend query params).
  const data = await client.get<unknown, TopologyResponse>('/topology', {
    params: {
      format: params.format,
      depth: params.depth,
      ...(params.clusterId ? { 'cluster-id': params.clusterId } : {}),
    },
  });
  return data;
}

export async function getTopologyStream(
  clusterId: string,
  onMessage: (message: TopologyResponse) => void
): Promise<() => void> {
  const unsubscribe = wsClient.subscribeTopology((event) => {
    if (event.payload) {
      onMessage(event.payload);
    }
  });
  wsClient.requestTopology(clusterId);
  return unsubscribe;
}

// ============ Metrics API ============

export async function getMetrics(
  params: MetricsRequest
): Promise<ApiResponse<MetricsResponse>> {
  // Backend expects POST to /api/v1/telemetry/metrics/query and returns telemetry.MetricResult.
  const requestBody = {
    query: params.metrics.join(','),
    time: new Date(params.startTime).toISOString(),
  };

  const result = await client.post<
    unknown,
    {
      result_type?: string;
      series?: {
        metric: Record<string, string>;
        points: { timestamp: string; value: number }[];
      }[];
    }
  >('/telemetry/metrics/query', requestBody, {
    params: {
      startTime: params.startTime,
      endTime: params.endTime,
      resolution: params.resolution,
    },
  });

  if (result && Array.isArray(result.series)) {
    const labelSet = new Set<string>();
    const metricsResponse: MetricsResponse = {
      series: result.series.map((s) => {
        const rawLabels = s.metric || {};
        const metricName = rawLabels.__name__ || params.metrics[0] || 'metric';
        const labels = Object.entries(rawLabels)
          .filter(([k]) => k !== '__name__')
          .reduce<Record<string, string>>((acc, [key, value]) => {
            labelSet.add(key);
            acc[key] = value;
            return acc;
          }, {});
        return {
          metric: metricName,
          values: (s.points || []).map((p) => [new Date(p.timestamp).getTime(), p.value]),
          labels,
        };
      }),
      labels: Array.from(labelSet),
    };
    return { success: true, data: metricsResponse, timestamp: new Date().toISOString() };
  }

  return {
    success: false,
    error: {
      code: 'INVALID_RESPONSE',
      message: 'Invalid metrics response format',
      details: result ? { response: result } : undefined,
      requestId: uuidv4(),
    },
    timestamp: new Date().toISOString(),
  };
}

// ============ Logs API ============

export async function getLogs(
  params: LogsRequest
): Promise<ApiResponse<LogsResponse>> {
  // Backend expects POST to /api/v1/telemetry/logs/query with {query, start, end, limit}.
  const selectors: string[] = ['job="loki"'];
  if (params.service && params.service !== '*') selectors.push(`service="${params.service}"`);
  if (params.container) selectors.push(`container="${params.container}"`);
  if (params.level) selectors.push(`level="${params.level}"`);

  const requestBody = {
    query: `{${selectors.join(',')}}`,
    limit: params.limit,
    start: params.startTime,
    end: params.endTime,
  };

  const result = await client.post<
    unknown,
    { entries?: { timestamp: string; line: string; labels?: Record<string, string> }[]; total?: number }
  >('/telemetry/logs/query', requestBody);

  const entries: LogEntry[] = (result?.entries || []).map((e, idx) => ({
    id: `${e.timestamp}-${idx}`,
    timestamp: new Date(e.timestamp).toISOString(),
    message: e.line,
    level: (e.labels?.level as LogEntry['level']) || 'info',
    service: e.labels?.service || params.service || 'unknown',
    container: e.labels?.container || params.container || 'unknown',
  }));

  const logsResponse: LogsResponse = {
    entries,
    total: result?.total ?? entries.length,
    hasNextPage: entries.length >= params.limit,
  };

  return { success: true, data: logsResponse, timestamp: new Date().toISOString() };
}

// ============ Incidents API ============

export async function getIncidents(
  params: IncidentsRequest
): Promise<ApiResponse<IncidentsResponse>> {
  const data = await client.get<unknown, IncidentsResponse | Incident[]>('/incidents', { params });
  const normalized: IncidentsResponse = Array.isArray(data)
    ? { incidents: data, total: data.length, hasNextPage: false }
    : data;
  return { success: true, data: normalized, timestamp: new Date().toISOString() };
}

export async function createIncident(
  data: IncidentCreateRequest
): Promise<ApiResponse<Incident>> {
  const created = await client.post<unknown, Incident>('/incidents', data);
  return { success: true, data: created, timestamp: new Date().toISOString() };
}

export async function updateIncident(
  incidentId: string,
  data: IncidentUpdateRequest
): Promise<ApiResponse<Incident>> {
  const updated = await client.patch<unknown, Incident>(`/incidents/${incidentId}`, data);
  return { success: true, data: updated, timestamp: new Date().toISOString() };
}

export async function deleteIncident(
  incidentId: string
): Promise<ApiResponse<null>> {
  await client.delete(`/incidents/${incidentId}`);
  return { success: true, data: null, timestamp: new Date().toISOString() };
}

// ============ AI Investigation API ============

// ============ Investigation normalization ============
//
// The control plane persists investigations as snake_case storage records
// (internal/core/models.Investigation). The UI consumes the richer
// InvestigationResult contract. These adapters map the fields that exist and
// apply conservative defaults for UI-only fields the backend does not persist
// (per-finding severity/category, recommendations).

interface BackendHypothesis {
  id?: string;
  rank?: number;
  title?: string;
  explanation?: string;
  confidence?: number;
  supporting_evidence_ids?: string[];
}

interface BackendInvestigationRecord {
  id: string;
  incident_id: string;
  status: string;
  started_at: string;
  completed_at?: string;
  hypotheses?: BackendHypothesis[];
  summary?: string;
  confidence?: number;
  model_metadata?: Record<string, unknown>;
}

function mapInvestigationStatus(status: string): InvestigationStatus {
  switch (status) {
    case 'running':
      return 'analyzing';
    case 'completed':
      return 'complete';
    case 'failed':
      return 'failed';
    default:
      return 'pending';
  }
}

function toInvestigationResult(record: BackendInvestigationRecord): InvestigationResult {
  const findings: InvestigationFinding[] = (record.hypotheses ?? []).map((h, i) => ({
    id: h.id ?? `hypothesis-${i + 1}`,
    title: h.title ?? 'Untitled hypothesis',
    description: h.explanation ?? '',
    evidence: h.supporting_evidence_ids ?? [],
    // The storage record does not persist per-finding severity/category.
    severity: 'medium',
    category: 'unknown',
  }));
  const modelName =
    typeof record.model_metadata?.model === 'string' ? (record.model_metadata.model as string) : 'unknown';
  return {
    id: record.id,
    incidentId: record.incident_id,
    title: record.summary ?? 'Investigation',
    summary: record.summary ?? '',
    findings,
    recommendations: [],
    rootCause: record.summary || undefined,
    confidence: record.confidence ?? 0,
    model: modelName,
    createdAt: record.started_at,
    expiresAt: record.completed_at ?? record.started_at,
    status: mapInvestigationStatus(record.status),
    completedAt: record.completed_at,
  };
}

export async function triggerInvestigation(
  params: InvestigationRequest
): Promise<ApiResponse<InvestigationResponse>> {
  const record = await client.post<unknown, BackendInvestigationRecord>('/incidents/investigate', params);
  const data: InvestigationResponse = { result: toInvestigationResult(record), processingTimeMs: 0 };
  return { success: true, data, timestamp: new Date().toISOString() };
}

export async function getInvestigation(
  investigationId: string
): Promise<ApiResponse<InvestigationResponse>> {
  const record = await client.get<unknown, BackendInvestigationRecord>('/investigations', {
    params: { id: investigationId },
  });
  const data: InvestigationResponse = { result: toInvestigationResult(record), processingTimeMs: 0 };
  return { success: true, data, timestamp: new Date().toISOString() };
}

export async function getInvestigations(
  params?: {
    status?: string;
    limit?: number;
    offset?: number;
  }
): Promise<ApiResponse<InvestigationsResponse>> {
  const queryParams = new URLSearchParams();
  if (params?.status) queryParams.append('status', params.status);
  if (params?.limit) queryParams.append('limit', params.limit.toString());
  if (params?.offset) queryParams.append('offset', params.offset.toString());

  const raw = await client.get<unknown, { investigations?: BackendInvestigationRecord[]; total?: number; hasNextPage?: boolean }>(
    `/investigations${queryParams.toString() ? '?' + queryParams.toString() : ''}`
  );
  const data: InvestigationsResponse = {
    investigations: (raw.investigations ?? []).map(toInvestigationResult),
    total: raw.total ?? (raw.investigations?.length ?? 0),
    hasNextPage: raw.hasNextPage ?? false,
  };
  return { success: true, data, timestamp: new Date().toISOString() };
}

// ============ Actions API ============

export async function approveAction(
  actionId: string,
  approval: ActionApprovalRequest
): Promise<ApiResponse<ActionsResponse>> {
  const data = await client.post<unknown, ActionsResponse>('/remediations/approve', {
    id: actionId,
    ...approval,
  });
  return { success: true, data, timestamp: new Date().toISOString() };
}

export async function rejectAction(
  actionId: string,
  reason: string
): Promise<ApiResponse<ActionsResponse>> {
  const data = await client.post<unknown, ActionsResponse>('/remediations/reject', { id: actionId, reason });
  return { success: true, data, timestamp: new Date().toISOString() };
}

// ============ Remediation API ============

export async function listRemediations(
  params?: { status?: string; limit?: number; offset?: number }
): Promise<ApiResponse<RemediationAction[]>> {
  const data = await client.get<unknown, RemediationAction[]>('/remediations', { params });
  return { success: true, data: Array.isArray(data) ? data : [], timestamp: new Date().toISOString() };
}

export async function getRemediation(
  remediationId: string
): Promise<ApiResponse<RemediationAction>> {
  const data = await client.get<unknown, RemediationAction>('/remediations', {
    params: { id: remediationId },
  });
  return { success: true, data, timestamp: new Date().toISOString() };
}

export async function executeRemediation(
  remediationId: string,
  targetId?: string,
  mode: 'single' | 'all' = 'all'
): Promise<ApiResponse<RemediationAction>> {
  const data = await client.post<unknown, RemediationAction>('/remediations/approve', {
    id: remediationId,
    targetId,
    mode,
  });
  return { success: true, data, timestamp: new Date().toISOString() };
}

export async function cancelRemediation(
  remediationId: string
): Promise<ApiResponse<RemediationAction>> {
  const data = await client.post<unknown, RemediationAction>('/remediations/cancel', {
    id: remediationId,
  });
  return { success: true, data, timestamp: new Date().toISOString() };
}

// ============ Monitoring API ============

export async function getMonitoring(): Promise<ApiResponse<MonitoringResponse>> {
  // Fetch metrics and logs for monitoring
  const metricsResponse = await getMetrics({
    service: '*',
    metrics: ['cpu_usage', 'memory_usage', 'disk_usage', 'network_in', 'network_out'],
    resolution: '1m',
    startTime: new Date(Date.now() - 3600000).toISOString(), // 1 hour ago
    endTime: new Date().toISOString(),
  });
  const logsResponse = await getLogs({
    service: '*',
    level: 'info',
    limit: 100,
    startTime: new Date(Date.now() - 3600000).toISOString(), // 1 hour ago
    endTime: new Date().toISOString(),
  });
  
  return {
    success: true,
    data: {
      metrics: (metricsResponse.data as MetricsResponse).series,
      logs: (logsResponse.data as LogsResponse).entries,
    },
    timestamp: new Date().toISOString(),
  };
}

// ============ Dashboard API ============

export async function getDashboard(): Promise<ApiResponse<DashboardResponse>> {
  // Fetch both topology and incidents for the dashboard
  const topologyResponse = await getTopology({ format: 'tree', depth: 2 });
  const incidentsResponse = await getIncidents({ limit: 5 });
  
  return {
    success: true,
    data: {
      topology: topologyResponse || ({} as TopologyResponse),
      incidents: {
        count: incidentsResponse.data?.total || 0,
        recent: incidentsResponse.data?.incidents?.slice(0, 5) || [],
      },
    },
    timestamp: new Date().toISOString(),
  };
}

// Create and export API object for namespace-style imports
export const api = {
  setAuthToken,
  restoreAuthSession,
  clearAuthToken,
  setOnUnauthorizedHandler,
  requestWSTicket,
  getTopology,
  getTopologyStream,
  getMetrics,
  getLogs,
  getMonitoring,
  getIncidents,
  createIncident,
  updateIncident,
  deleteIncident,
  triggerInvestigation,
  getInvestigation,
  getInvestigations,
  approveAction,
  rejectAction,
  listRemediations,
  getRemediation,
  executeRemediation,
  cancelRemediation,
  getDashboard,
};

// Export types
export type {
  ApiResponse,
  TopologyResponse,
  MetricsResponse,
  LogsResponse,
  IncidentsResponse,
  InvestigationResponse,
  ActionsResponse,
  ActionApprovalRequest,
  InvestigationRequest,
  LogsRequest,
  MetricsRequest,
  IncidentsRequest,
  TopologyRequest,
  IncidentCreateRequest,
  IncidentUpdateRequest,
  ActionsRequest,
} from '../types/api';
