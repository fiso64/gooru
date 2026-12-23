import { createQuery } from '@tanstack/svelte-query';
import type { SmartSearchStatus } from '$lib/api/types';

export const smartSearchKey = ['smart-search'] as const;

/** Whether nothing is left to report after turning it on. The job may take a moment to start. */
export function smartSearchSettled(status: SmartSearchStatus): boolean {
  if (!status.enabled || status.stopped) return true;
  return !status.activity && !status.error && (status.indexed_files > 0 || status.files === 0);
}

export function createSmartSearchQuery(enabled: () => boolean = () => true) {
  return createQuery<SmartSearchStatus>(() => ({
    queryKey: smartSearchKey,
    enabled: enabled(),
    queryFn: async ({ signal }) => {
      const response = await fetch('/api/v1/smart-search', { credentials: 'same-origin', signal });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.json();
    },
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.activity ? 2000 : query.state.data?.enabled ? 15_000 : false)
  }));
}
