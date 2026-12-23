import { describe, expect, it } from 'vitest';
import { tagsWithin } from './tagLines';

const sizes = { more: 40, input: 60, gap: 10, available: 200 };

describe('tags within a number of lines', () => {
  it('shows all only when they fit with the input', () => {
    expect(tagsWithin(1, 0, { ...sizes, tags: [60, 60] })).toEqual({ leading: 2, trailing: 0 });
    expect(tagsWithin(4, 1, { ...sizes, tags: Array(6).fill(95) })).toEqual({ leading: 6, trailing: 0 });
    // 95 95 | 95 95 | 40 60
    expect(tagsWithin(3, 0, { ...sizes, tags: Array(6).fill(95) })).toEqual({ leading: 4, trailing: 0 });
  });

  it('keeps tags from the end, the newest first', () => {
    // 95 95 | 95 95 | 40 60 60
    expect(tagsWithin(3, 1, { ...sizes, tags: [...Array(9).fill(95), 60] })).toEqual({ leading: 4, trailing: 1 });
    // 40 95 | 95 95 | 95 60
    expect(tagsWithin(3, 9, { ...sizes, tags: Array(10).fill(95) })).toEqual({ leading: 0, trailing: 4 });
  });

  it('copes with too little room', () => {
    expect(tagsWithin(1, 1, { ...sizes, tags: [300, 300, 300] })).toEqual({ leading: 0, trailing: 0 });
    expect(tagsWithin(3, 0, { ...sizes, available: 0, tags: [50, 50] })).toEqual({ leading: 2, trailing: 0 });
  });
});
