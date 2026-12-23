export interface TagLineSizes {
  tags: number[];
  /** The button that stands for the tags left out. */
  more: number;
  /** What follows the last tag. */
  input: number;
  gap: number;
  available: number;
}

function lineCount(widths: number[], gap: number, available: number): number {
  let lines = 1;
  let used = 0;
  for (const width of widths) {
    if (used > 0 && used + gap + width > available) {
      lines += 1;
      used = width;
    } else {
      used += (used > 0 ? gap : 0) + width;
    }
  }
  return lines;
}

/**
 * Which tags to show so that everything stays within the lines: some from the
 * start, then the button, then up to `trailing` from the end. The ones from
 * the end come first when room is short. Without tags left out there is no
 * button, and all count as leading.
 */
export function tagsWithin(maxLines: number, trailing: number, { tags, more, input, gap, available }: TagLineSizes): { leading: number; trailing: number } {
  const all = { leading: tags.length, trailing: 0 };
  if (!tags.length || available <= 0 || lineCount([...tags, input], gap, available) <= maxLines) return all;
  const fits = (start: number, end: number) =>
    lineCount([...tags.slice(0, start), more, ...tags.slice(tags.length - end), input], gap, available) <= maxLines;
  let end = Math.min(trailing, tags.length - 1);
  while (end > 0 && !fits(0, end)) end -= 1;
  let start = tags.length - end - 1;
  while (start > 0 && !fits(start, end)) start -= 1;
  return { leading: start, trailing: end };
}
