import type { SavedSearch } from '$lib/api/types';

export const fileSortOptions: Array<{ value: SavedSearch['sort']; label: string }> = [
  { value: 'added', label: 'Added' },
  { value: 'name', label: 'Name' },
  { value: 'size', label: 'Size' }
];

const orderLabels: Record<SavedSearch['sort'], Record<SavedSearch['order'], string>> = {
  added: { desc: 'Newest', asc: 'Oldest' },
  modified: { desc: 'Newest', asc: 'Oldest' },
  name: { desc: 'Z to A', asc: 'A to Z' },
  kind: { desc: 'Z to A', asc: 'A to Z' },
  size: { desc: 'Largest', asc: 'Smallest' }
};

/** What comes first. */
export function sortOrderLabel(sort: SavedSearch['sort'], order: SavedSearch['order']): string {
  return orderLabels[sort][order];
}
