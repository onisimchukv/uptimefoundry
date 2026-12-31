// SPDX-License-Identifier: Apache-2.0
'use client';

import React, { useMemo, useState } from 'react';
import {
  AreaChart,
  Area,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  Legend,
  ResponsiveContainer,
} from 'recharts';
import { useQuery } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { LogEntry, MetricSeries } from '../types/api';

const LOG_COLORS: Record<string, string> = {
  debug: '#90caf9',
  info: '#4caf50',
  warn: '#ff9800',
  error: '#f44336',
};

export const MonitoringDashboard: React.FC = () => {
  const { data: monitoringData, isLoading, error } = useQuery({
    queryKey: ['monitoring'],
    queryFn: () => api.getMonitoring(),
    staleTime: 5000,
    refetchInterval: 5000,
  });

  const [selectedMetric, setSelectedMetric] = useState<string>('');
  const [logFilter, setLogFilter] = useState<string>('all');

  const seriesList: MetricSeries[] = useMemo(
    () => monitoringData?.data?.metrics ?? [],
    [monitoringData]
  );
  const logs: LogEntry[] = useMemo(
    () => monitoringData?.data?.logs ?? [],
    [monitoringData]
  );

  const activeMetricName = useMemo(() => {
    if (selectedMetric && seriesList.some((s) => s.metric === selectedMetric)) {
      return selectedMetric;
    }
    return seriesList[0]?.metric ?? '';
  }, [selectedMetric, seriesList]);

  const chartData = useMemo(() => {
    const match = seriesList.find((s) => s.metric === activeMetricName);
    if (!match) return [];
    return match.values.map(([ts, val]) => ({
      time: new Date(ts).toLocaleTimeString(),
      [activeMetricName]: val,
    }));
  }, [seriesList, activeMetricName]);

  const filteredLogs = useMemo(() => {
    if (logFilter === 'all') return logs;
    return logs.filter((log) => log.level === logFilter);
  }, [logs, logFilter]);

  return (
    <div className="card">
      <div className="card-header">
        <h3 className="card-title">Real-time Monitoring</h3>
      </div>

      {error && (
        <div
          style={{
            marginBottom: 16,
            padding: '10px 14px',
            borderRadius: 4,
            background: '#fff3cd',
            border: '1px solid #ffe69c',
            color: '#664d03',
            fontSize: '0.85rem',
          }}
        >
          Unable to load live telemetry from VictoriaMetrics/Loki. Ensure telemetry providers are
          configured and running on the control plane.
        </div>
      )}

      {/* Metrics Section */}
      <div style={{ marginBottom: 24 }}>
        <h4 style={{ margin: '0 0 12px 0', fontSize: '0.95rem', color: '#666' }}>Metrics</h4>

        {isLoading ? (
          <div style={{ padding: 24, color: '#999' }}>Loading metrics...</div>
        ) : seriesList.length === 0 ? (
          <div style={{ padding: 24, color: '#999', textAlign: 'center' }}>
            No live metric series returned. Configure VictoriaMetrics and verify ingestion.
          </div>
        ) : (
          <>
            <div style={{ marginBottom: 16, display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {seriesList.map((s) => (
                <button
                  key={s.metric}
                  onClick={() => setSelectedMetric(s.metric)}
                  style={{
                    padding: '6px 12px',
                    borderRadius: 4,
                    border: 'none',
                    background: activeMetricName === s.metric ? '#2d5a87' : '#e0e0e0',
                    color: activeMetricName === s.metric ? '#fff' : '#333',
                    fontSize: '0.8rem',
                    cursor: 'pointer',
                  }}
                >
                  {s.metric}
                </button>
              ))}
            </div>

            <div style={{ height: 250 }}>
              <ResponsiveContainer>
                <AreaChart data={chartData}>
                  <defs>
                    <linearGradient id="colorMetric" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="#2d5a87" stopOpacity={0.8} />
                      <stop offset="95%" stopColor="#2d5a87" stopOpacity={0} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="#e0e0e0" />
                  <XAxis dataKey="time" tick={{ fontSize: 10 }} />
                  <YAxis tick={{ fontSize: 10 }} />
                  <Tooltip />
                  <Legend />
                  <Area
                    type="monotone"
                    dataKey={activeMetricName}
                    stroke="#2d5a87"
                    fillOpacity={1}
                    fill="url(#colorMetric)"
                  />
                </AreaChart>
              </ResponsiveContainer>
            </div>
          </>
        )}
      </div>

      {/* Logs Section */}
      <div>
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            marginBottom: 12,
          }}
        >
          <h4 style={{ margin: 0, fontSize: '0.95rem', color: '#666' }}>Recent Logs</h4>
          <select
            value={logFilter}
            onChange={(e) => setLogFilter(e.target.value)}
            style={{ padding: '6px 12px', borderRadius: 4, border: '1px solid #ddd', fontSize: '0.8rem' }}
          >
            <option value="all">All Levels</option>
            <option value="debug">Debug</option>
            <option value="info">Info</option>
            <option value="warn">Warn</option>
            <option value="error">Error</option>
          </select>
        </div>

        <div style={{ height: 250, overflowY: 'auto' }}>
          {isLoading ? (
            <div style={{ textAlign: 'center', padding: 24, color: '#999' }}>Loading logs...</div>
          ) : filteredLogs.length === 0 ? (
            <div style={{ textAlign: 'center', padding: 24, color: '#999' }}>
              No live logs available. Configure Loki to stream log entries.
            </div>
          ) : (
            <table style={{ width: '100%', borderCollapse: 'collapse' }}>
              <thead style={{ position: 'sticky', top: 0, background: '#fff', zIndex: 1 }}>
                <tr style={{ borderBottom: '2px solid #e0e0e0' }}>
                  <th style={{ textAlign: 'left', padding: 8, fontSize: '0.8rem', color: '#666' }}>Time</th>
                  <th style={{ textAlign: 'left', padding: 8, fontSize: '0.8rem', color: '#666' }}>Level</th>
                  <th style={{ textAlign: 'left', padding: 8, fontSize: '0.8rem', color: '#666' }}>Service</th>
                  <th style={{ textAlign: 'left', padding: 8, fontSize: '0.8rem', color: '#666' }}>Message</th>
                </tr>
              </thead>
              <tbody>
                {filteredLogs.map((log) => (
                  <tr key={log.id} style={{ borderBottom: '1px solid #f0f0f0' }}>
                    <td style={{ padding: 8, fontSize: '0.85rem', color: '#666' }}>
                      {new Date(log.timestamp).toLocaleTimeString()}
                    </td>
                    <td style={{ padding: 8 }}>
                      <span
                        style={{
                          padding: '2px 8px',
                          borderRadius: 4,
                          fontSize: '0.75rem',
                          fontWeight: 600,
                          textTransform: 'uppercase',
                          background: LOG_COLORS[log.level] || '#ccc',
                        }}
                      >
                        {log.level}
                      </span>
                    </td>
                    <td style={{ padding: 8, fontSize: '0.85rem' }}>{log.service}</td>
                    <td style={{ padding: 8, fontSize: '0.85rem', color: '#333' }}>{log.message}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </div>
  );
};
