import { get } from 'svelte/store';
import { beforeEach, describe, expect, it } from 'vitest';
import { changedGridView, changeGridView, configureRuntime, isGridViewChange, resetGridView } from './gridView';
import { runtimeConfig } from './runtimeConfig';

const base = { ...get(runtimeConfig), gridSize: 200, itemsPerPage: 60 };

describe('grid view', () => {
  beforeEach(() => {
    configureRuntime(base);
    resetGridView();
  });

  it('layers session changes over the configured default', () => {
    changeGridView({ gridSize: 320, gridType: 'tile' });
    expect(get(runtimeConfig)).toMatchObject({ gridSize: 320, gridType: 'tile', itemsPerPage: 60 });
    expect(get(changedGridView)).toEqual(['gridType', 'gridSize']);
    changeGridView({ gridSize: 200 });
    expect(get(changedGridView)).toEqual(['gridType']);
    resetGridView();
    expect(get(runtimeConfig)).toEqual(base);
  });

  it('keeps session changes when another setting changes, but follows a new default', () => {
    changeGridView({ gridSize: 320, itemsPerPage: 30 });
    configureRuntime({ ...base, viewerScaling: 'nearest', gridSize: 250 });
    expect(get(runtimeConfig)).toMatchObject({ viewerScaling: 'nearest', gridSize: 250, itemsPerPage: 30 });
  });

  it('rejects values the grid cannot use', () => {
    expect(isGridViewChange({ gridSize: 12 })).toBe(false);
    expect(isGridViewChange({ itemsPerPage: 1.5 })).toBe(false);
    expect(isGridViewChange({ theme: 'default' })).toBe(false);
    expect(isGridViewChange({ gridSize: 64, hoverPlayGifs: false })).toBe(true);
  });
});
