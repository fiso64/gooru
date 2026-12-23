import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createLibraryCheck, type CheckedFile, type CheckResult } from './libraryCheck';

const entry = (key: number, content: string): CheckedFile => ({ key, size: content.length, file: new Blob([content]) });

function setup(library: Record<string, string>) {
  const hashedContents: string[] = [];
  const results = new Map<number, CheckResult>();
  const remaining: number[] = [];
  const match = vi.fn(async ({ sizes = [], hashes = [] }: { sizes?: number[]; hashes?: string[] }) => ({
    hashing_strategy: 'partial' as const,
    sizes: sizes.filter((size) => Object.keys(library).some((content) => content.length === size)),
    files: hashes.flatMap((hash) => library[hash] ? [{ content_id: hash, id: library[hash], tags: ['old'] }] : [])
  }));
  const check = createLibraryCheck({
    match,
    onResults: (batch) => batch.forEach((value, key) => results.set(key, value)),
    onRemaining: (count) => remaining.push(count),
    hashers: 2,
    createHasher: () => ({
      hash: async (file) => {
        const content = await file.text();
        hashedContents.push(content);
        return content;
      },
      close: () => undefined
    })
  });
  return { check, match, results, remaining, hashedContents };
}

describe('library check', () => {
  beforeEach(() => { vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] }); });
  afterEach(() => { vi.useRealTimers(); });

  const settle = async () => {
    for (let round = 0; round < 5; round += 1) {
      await new Promise((resolve) => setImmediate(resolve));
      await vi.advanceTimersByTimeAsync(200);
    }
  };

  it('reads only files whose size the library has', async () => {
    const { check, results, hashedContents, remaining } = setup({ cat: 'file-cat' });
    check.sync([entry(1, 'cat'), entry(2, 'dog'), entry(3, 'elephant')]);
    await settle();
    expect(hashedContents.sort()).toEqual(['cat', 'dog']);
    expect(results.get(1)?.match).toEqual({ id: 'file-cat', tags: ['old'] });
    expect(results.get(2)).toEqual({ hash: 'dog', match: undefined });
    expect(results.has(3)).toBe(false);
    expect(remaining.at(-1)).toBe(0);
  });

  it('reads an earlier file once another of its size is staged', async () => {
    const { check, results, hashedContents } = setup({});
    const first = entry(1, 'same');
    check.sync([first]);
    await settle();
    expect(hashedContents).toEqual([]);
    check.sync([first, entry(2, 'same')]);
    await settle();
    expect(results.get(1)?.hash).toBe(results.get(2)?.hash);
    expect(hashedContents).toHaveLength(2);
  });

  it('takes the hash of a file the server holds, and forgets removed files', async () => {
    const { check, results, hashedContents, remaining } = setup({ cat: 'file-cat' });
    check.sync([{ key: 1, size: 3, hash: 'cat' }, entry(2, 'cat')]);
    check.sync([{ key: 1, size: 3, hash: 'cat' }]);
    await settle();
    expect(results.get(1)?.match?.id).toBe('file-cat');
    expect(results.has(2)).toBe(false);
    expect(hashedContents).toEqual([]);
    expect(remaining.at(-1)).toBe(0);
  });

  it('leaves files unmarked when the server cannot be asked', async () => {
    const { check, match, results, remaining } = setup({ cat: 'file-cat' });
    match.mockRejectedValue(new Error('offline'));
    check.sync([entry(1, 'cat')]);
    await settle();
    expect(results.size).toBe(0);
    expect(remaining.at(-1) ?? 0).toBe(0);
  });
});
