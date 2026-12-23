import { createQuery } from '@tanstack/svelte-query';
import type { SmartSearchStatus } from '$lib/api/types';

export const smartSearchKey = ['smart-search'] as const;

export function createSmartSearchQuery() {
  return createQuery<SmartSearchStatus>(() => ({
    queryKey: smartSearchKey,
    queryFn: async ({ signal }) => {
      const response = await fetch('/api/v1/smart-search', { credentials: 'same-origin', signal });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.json();
    },
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.activity ? 2000 : query.state.data?.enabled ? 15_000 : false)
  }));
}
