import { createQuery } from '@tanstack/svelte-query';
import type { components } from '$lib/api/openapi';

export type ExternalLinks = components['schemas']['ExternalLinksResponse'];

export const externalLinksKey = ['external-links'] as const;

export function createExternalLinksQuery(getScope: () => string) {
  return createQuery<ExternalLinks>(() => ({
    queryKey: [...externalLinksKey, getScope()],
    // Links to other sites are an extra: without them the viewer has no menu.
    queryFn: async ({ signal }) => {
      const response = await fetch('/api/v1/external-links', { credentials: 'same-origin', signal });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.json();
    },
    retry: false,
    staleTime: Infinity
  }));
}
