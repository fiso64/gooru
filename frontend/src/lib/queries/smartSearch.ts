import { createQuery } from '@tanstack/svelte-query';
import type { components } from '$lib/api/openapi';

export type SmartSearchStatus = components['schemas']['SmartSearchStatusResponse'];

export function createSmartSearchQuery() {
  return createQuery<SmartSearchStatus>(() => ({
    queryKey: ['smart-search'],
    queryFn: async ({ signal }) => {
      const response = await fetch('/api/v1/smart-search', { credentials: 'same-origin', signal });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.json();
    },
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.activity ? 2000 : 15_000)
  }));
}
