/**
 * Blurs RGBA pixels in place: three box blurs per axis come close to a gaussian blur.
 * Done once on a tiny picture, this costs next to nothing, while a CSS filter over the
 * whole window can cost a blur per frame while a video plays.
 */
export function blurPixels(pixels: Uint8ClampedArray, width: number, height: number, radius: number): void {
  // Kept as fractions between the passes, or dark gradients would turn into bands.
  const from = Float32Array.from(pixels);
  const to = new Float32Array(from.length);
  for (let pass = 0; pass < 3; pass++) {
    blurLines(from, to, width, height, 4, width * 4, radius);
    blurLines(to, from, height, width, width * 4, 4, radius);
  }
  // The picture is stretched over the whole window, where rounding would show as streaks.
  // Uneven rounding hides them; it is the same for the channels of a pixel, so it adds no color.
  let noise = 1;
  for (let index = 0; index < from.length; index += 4) {
    noise = (noise * 16807) % 2147483647;
    const offset = noise / 2147483647;
    for (let channel = 0; channel < 4; channel++) pixels[index + channel] = Math.floor(from[index + channel] + offset);
  }
}

function blurLines(from: Float32Array, to: Float32Array, length: number, lines: number, step: number, lineStep: number, radius: number): void {
  const size = radius * 2 + 1;
  const last = length - 1;
  for (let line = 0; line < lines; line++) {
    for (let channel = 0; channel < 4; channel++) {
      const start = line * lineStep + channel;
      // Beyond the edges, the outermost pixels go on.
      const at = (index: number) => from[start + Math.max(0, Math.min(last, index)) * step];
      let sum = 0;
      for (let index = -radius; index <= radius; index++) sum += at(index);
      for (let index = 0; index < length; index++) {
        to[start + index * step] = sum / size;
        sum += at(index + radius + 1) - at(index - radius);
      }
    }
  }
}
