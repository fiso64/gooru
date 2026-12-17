import { appendQueryTerm, topLevelTerms } from '$lib/search/tokens';

export const sidebarKindFilters = [
  { key: 'photo', label: 'Photos', icon: 'photo', query: 'type:photo' },
  { key: 'video', label: 'Videos', icon: 'video', query: 'type:video' },
  { key: 'gif', label: 'GIFs', icon: 'gif', query: 'type:gif' }
] as const;

const kindTerms = new Set([...sidebarKindFilters.map((kind) => kind.query), 'ext:cbz']);

// Only top-level AND-ed terms filter every result; a kind term inside an OR
// branch or a group belongs to the user's expression and is left alone.
function terms(query: string) {
  return topLevelTerms(query) ?? [];
}

export function isSidebarKindFilter(term: string) {
  return kindTerms.has(term.toLowerCase() as (typeof sidebarKindFilters)[number]['query'] | 'ext:cbz');
}

export function queryWithoutSidebarKind(query: string) {
  const topLevel = topLevelTerms(query);
  if (!topLevel) return query.trim();
  return topLevel.filter((term) => !isSidebarKindFilter(term)).join(' ');
}

export function sidebarKindActive(query: string, filter: string) {
  const normalized = filter.toLowerCase();
  return terms(query).some((term) => term.toLowerCase() === normalized);
}

export function replaceSidebarKind(query: string, filter: string) {
  const base = queryWithoutSidebarKind(query);
  if (sidebarKindActive(query, filter)) return base;
  return appendQueryTerm(base, filter);
}

export function appendSidebarKind(query: string, filter: string) {
  return appendQueryTerm(queryWithoutSidebarKind(query), filter);
}
