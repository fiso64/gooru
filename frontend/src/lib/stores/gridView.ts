import { derived, get, writable } from 'svelte/store';
import { browserPersistenceRegistry, readBrowserSessionPreference, writeBrowserSessionPreference } from '$lib/utils/browserStorage';
import { runtimeConfig, type RuntimeConfig } from './runtimeConfig';

/** Display options the library view can change for the current browser session. */
export type GridView = Pick<RuntimeConfig, 'gridType' | 'gridSize' | 'paginationMode' | 'itemsPerPage' | 'hoverPlayGifs' | 'hoverPlayVideos'>;

/** The setting that holds each option's default. */
export const gridViewSettings: Record<keyof GridView, string> = {
  gridType: 'ui.grid_type',
  gridSize: 'ui.grid_size',
  paginationMode: 'ui.pagination_mode',
  itemsPerPage: 'ui.items_per_page',
  hoverPlayGifs: 'ui.hover_play_gifs',
  hoverPlayVideos: 'ui.hover_play_videos'
};
const options = Object.keys(gridViewSettings) as Array<keyof GridView>;
const storageKey = browserPersistenceRegistry.gridView.key;

const allowed: { [Option in keyof GridView]: (value: unknown) => boolean } = {
  gridType: (value) => value === 'square' || value === 'fit' || value === 'tile',
  gridSize: (value) => within(value, 64, 1024),
  paginationMode: (value) => value === 'infinite' || value === 'paged',
  itemsPerPage: (value) => within(value, 1, 200),
  hoverPlayGifs: (value) => typeof value === 'boolean',
  hoverPlayVideos: (value) => typeof value === 'boolean'
};

function within(value: unknown, min: number, max: number) {
  return Number.isInteger(value) && Number(value) >= min && Number(value) <= max;
}

export function isGridViewChange(value: unknown): value is Partial<GridView> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    && Object.entries(value).every(([option, setting]) => Object.hasOwn(allowed, option) && allowed[option as keyof GridView](setting));
}

const configured = writable<RuntimeConfig | null>(null);
const session = writable<Partial<GridView>>(readBrowserSessionPreference(storageKey, {}, isGridViewChange));

/** Options that currently differ from the configured default. */
export const changedGridView = derived([configured, session], ([$configured, $session]) =>
  options.filter((option) => $configured && option in $session && $session[option] !== $configured[option]));

/** Applies a config from the server under this session's changes. */
export function configureRuntime(next: RuntimeConfig) {
  const previous = get(configured);
  const changes = { ...get(session) };
  // A new default is the later decision, wherever it was made.
  for (const option of options) if (previous && previous[option] !== next[option]) delete changes[option];
  configured.set(next);
  apply(next, changes);
}

export function changeGridView(change: Partial<GridView>) {
  const base = get(configured);
  if (base && isGridViewChange(change)) apply(base, { ...get(session), ...change });
}

export function resetGridView() {
  const base = get(configured);
  if (base) apply(base, {});
}

function apply(base: RuntimeConfig, changes: Partial<GridView>) {
  session.set(changes);
  writeBrowserSessionPreference(storageKey, changes);
  runtimeConfig.set({ ...base, ...changes });
}
