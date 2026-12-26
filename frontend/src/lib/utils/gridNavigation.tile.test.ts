import { describe, expect, it } from 'vitest';
import type { FileItem } from '$lib/api/types';
import { virtualMediaGeometry } from '$lib/state/ui';
import { nextGridIndex } from './gridNavigation';

// Deterministic, so that a failure can be reproduced.
function randomAspects(seed: number, count: number) {
  let state = seed;
  return Array.from({ length: count }, () => {
    state = (state * 48271) % 2147483647;
    return 0.125 * 64 ** (state / 2147483647);
  });
}

describe('vertical navigation in the tile layout', () => {
  it('moves exactly one row, to a tile that overlaps horizontally unless a short last row ends before it', () => {
    let moves = 0;
    for (let seed = 1; seed <= 30; seed += 1) {
      for (const width of [390, 1000, 1600]) {
        const files = randomAspects(seed, 80).map((aspect, index) => ({
          id: String(index), metadata: { image_width: aspect * 1000, image_height: 1000 }
        }) as unknown as FileItem);
        const rects = virtualMediaGeometry(files, width, files.length, 0, 200).placements
          .map((item) => ({ left: item.x, top: item.y, width: item.width, height: item.height }));
        const tops = [...new Set(rects.map((rect) => rect.top))];
        rects.forEach((from, index) => {
          for (const [key, step] of [['ArrowDown', 1], ['ArrowUp', -1]] as const) {
            const row = tops.indexOf(from.top) + step;
            const next = nextGridIndex(rects, index, key, { wrapHorizontal: true });
            if (row < 0 || row >= tops.length) {
              expect(next).toBe(index);
              continue;
            }
            const to = rects[next];
            expect(tops.indexOf(to.top)).toBe(row);
            const rowEnd = Math.max(...rects.filter((rect) => rect.top === to.top).map((rect) => rect.left + rect.width));
            if (rowEnd <= from.left) expect(to.left + to.width).toBe(rowEnd);
            else expect(Math.min(from.left + from.width, to.left + to.width)).toBeGreaterThan(Math.max(from.left, to.left));
            moves += 1;
          }
        });
      }
    }
    expect(moves).toBeGreaterThan(10_000);
  });
});
