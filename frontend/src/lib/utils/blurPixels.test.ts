import { describe, expect, it } from 'vitest';
import { blurPixels } from './blurPixels';

function filled(width: number, height: number, color: (x: number, y: number) => number[]) {
  return Uint8ClampedArray.from(Array.from({ length: width * height }, (_, i) => color(i % width, Math.floor(i / width))).flat());
}

describe('blurPixels', () => {
  it('leaves a single color as it is, up to the edges', () => {
    const pixels = filled(9, 5, () => [200, 40, 10, 255]);
    const before = [...pixels];
    blurPixels(pixels, 9, 5, 3);
    expect([...pixels]).toEqual(before);
  });

  it('spreads a point evenly in both directions of a picture that is not square', () => {
    const pixels = filled(11, 7, (x, y) => [x === 5 && y === 3 ? 255 : 0, 0, 0, 255]);
    blurPixels(pixels, 11, 7, 1);
    const red = (x: number, y: number) => pixels[(y * 11 + x) * 4];
    expect(red(5, 3)).toBeLessThan(40);
    expect(red(4, 3)).toBeGreaterThan(0);
    expect(red(4, 3)).toBe(red(6, 3));
    expect(red(4, 3)).toBe(red(5, 2));
    expect(red(0, 0)).toBe(0);
  });
});
