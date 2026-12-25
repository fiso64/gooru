import { describe, expect, it } from 'vitest';
import { copyBehind, edgeDetail, intersect, turnSides } from './pictureExtension';

const row = (...grays: number[]) => new Uint8ClampedArray(grays.flatMap((gray) => [gray, gray, gray, 255]));

describe('edgeDetail', () => {
  it('is nothing for a border, even one with compression noise', () => {
    expect(edgeDetail(row(0, 0, 0, 0))).toBe(0);
    expect(edgeDetail(row(250, 253, 251, 255))).toBe(0);
  });
  it('is full for an edge with a lot going on', () => {
    expect(edgeDetail(row(0, 200, 40, 255))).toBe(1);
  });
});

describe('turnSides', () => {
  it('moves the left side to the top with a clockwise turn', () => {
    expect(turnSides([1, 2, 3, 4], 0)).toEqual([1, 2, 3, 4]);
    expect(turnSides([1, 2, 3, 4], 1)).toEqual([4, 1, 2, 3]);
    expect(turnSides([1, 2, 3, 4], 2)).toEqual([3, 4, 1, 2]);
  });
});

describe('intersect', () => {
  it('gives the shared part, or nothing', () => {
    expect(intersect({ x: 0, y: 0, width: 10, height: 10 }, { x: 5, y: -5, width: 10, height: 10 })).toEqual({ x: 5, y: 0, width: 5, height: 5 });
    expect(intersect({ x: 0, y: 0, width: 10, height: 10 }, { x: 20, y: 0, width: 5, height: 5 }).width).toBe(0);
  });
});

describe('copyBehind', () => {
  it('stretches only towards the empty sides', () => {
    expect(copyBehind({ x: 300, y: 0, width: 400, height: 500 }, { width: 1000, height: 500 })).toEqual({ x: 0, y: 0, width: 1000, height: 500 });
  });
  it('covers a picture that is larger than the window', () => {
    expect(copyBehind({ x: -50, y: 100, width: 1200, height: 300 }, { width: 1000, height: 500 })).toEqual({ x: -50, y: 0, width: 1200, height: 500 });
  });
});
