'use client';

import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { Topology } from '../types';

export function useTopology(refetchInterval?: number) {
  return useQuery<Topology, Error>({
    queryKey: ['topology'],
    queryFn: async () => {
      const topologyResponse = await api.getTopology({ 
        format: 'tree', 
        depth: 2 
      });
      // Map TopologyResponse to Topology format
      return {
        nodes: topologyResponse.nodes || [],
        edges: topologyResponse.edges || [],
        metadata: topologyResponse.metadata || {
          clusterId: '',
          lastUpdated: new Date().toISOString(),
          version: '1.0.0'
        }
      };
    },
    refetchInterval: refetchInterval || false,
  });
}
