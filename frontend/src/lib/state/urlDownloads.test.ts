import { describe, expect, it, vi } from 'vitest';
import type { URLImport } from '$lib/api/urlImports';
import { createURLDownloads } from './urlDownloads.svelte';

function setup() {
  const pending = new Map<string, { resolve: (file: URLImport) => void; reject: (error: Error) => void; signal: AbortSignal }>();
  const release = vi.fn();
  const staged: string[] = [];
  const downloads = createURLDownloads({
    download: (url, _onProgress, signal) => new Promise((resolve, reject) => pending.set(url, { resolve, reject, signal })),
    release,
    onDownloaded: (files) => staged.push(...files.map((file) => file.id))
  });
  const settle = () => new Promise((resolve) => setTimeout(resolve));
  const finish = async (url: string) => {
    pending.get(url)!.resolve({ id: url, name: url, size: 1, type: 'image/png' });
    await settle();
  };
  const fail = async (url: string) => {
    pending.get(url)!.reject(new Error('nope'));
    await settle();
  };
  return { downloads, pending, release, staged, finish, fail };
}

describe('downloads of pasted links', () => {
  it('stages in pasted order and is not held up by failures', async () => {
    const { downloads, pending, staged, finish, fail } = setup();
    downloads.add(['a', 'b', 'c', 'd']);
    expect([...pending.keys()]).toEqual(['a', 'b', 'c']);
    await finish('c');
    expect(staged).toEqual([]);
    expect(pending.has('d')).toBe(true);
    await fail('a');
    await finish('b');
    expect(staged).toEqual(['b', 'c']);
    expect(downloads.items.map((item) => [item.url, item.status, item.error])).toEqual([['a', 'error', 'nope'], ['d', 'downloading', '']]);
    downloads.retry(downloads.items[0].key);
    await finish('a');
    expect(staged).toEqual(['b', 'c', 'a']);
  });

  it('releases what is removed before it was staged', async () => {
    const { downloads, pending, release, staged, finish } = setup();
    downloads.add(['a', 'b']);
    await finish('b');
    downloads.remove(downloads.items[1].key);
    expect(release).toHaveBeenLastCalledWith(['b']);
    const { signal } = pending.get('a')!;
    downloads.remove(downloads.items[0].key);
    expect(signal.aborted).toBe(true);
    await finish('a');
    expect(release).toHaveBeenLastCalledWith(['a']);
    expect(staged).toEqual([]);
    expect(downloads.items).toEqual([]);
  });
});
