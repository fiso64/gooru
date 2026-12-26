export type GridDirection = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown';

export type GridRect = {
  left: number;
  top: number;
  width: number;
  height: number;
};

export interface GridNavigationOptions {
  wrapHorizontal?: boolean;
}

export function nextGridIndex(
  rects: GridRect[],
  currentIndex: number,
  direction: GridDirection,
  options: GridNavigationOptions = {}
): number {
  const current = rects[currentIndex];
  if (!current) return currentIndex;
  if (direction === 'ArrowUp' || direction === 'ArrowDown') return adjacentRowIndex(rects, currentIndex, direction);

  const currentX = current.left + current.width / 2;
  const currentY = current.top + current.height / 2;
  let bestIndex = currentIndex;
  let bestScore = Number.POSITIVE_INFINITY;

  for (let index = 0; index < rects.length; index += 1) {
    if (index === currentIndex) continue;
    const rect = rects[index];
    const x = rect.left + rect.width / 2;
    const y = rect.top + rect.height / 2;
    const dx = x - currentX;
    const dy = y - currentY;

    if (options.wrapHorizontal && !sharesRow(current, rect)) continue;

    let major = 0;
    let minor = 0;
    if (direction === 'ArrowLeft' && dx < -1) {
      major = -dx;
      minor = Math.abs(dy);
    } else if (direction === 'ArrowRight' && dx > 1) {
      major = dx;
      minor = Math.abs(dy);
    } else {
      continue;
    }

    // Prefer staying in the same visual row, then the nearest item in that direction.
    const score = major + minor * 4;
    if (score < bestScore) {
      bestScore = score;
      bestIndex = index;
    }
  }

  if (bestIndex !== currentIndex) return bestIndex;

  if (options.wrapHorizontal) {
    if (direction === 'ArrowRight' && currentIndex + 1 < rects.length) return currentIndex + 1;
    if (direction === 'ArrowLeft' && currentIndex > 0) return currentIndex - 1;
  }

  return currentIndex;
}

function sharesRow(a: GridRect, b: GridRect) {
  return Math.min(a.top + a.height, b.top + b.height) - Math.max(a.top, b.top) > 1;
}

// Choose the row first and the item within it second. Scoring both together lets a
// well-aligned item two rows away beat the adjacent row when widths vary.
function adjacentRowIndex(rects: GridRect[], currentIndex: number, direction: 'ArrowUp' | 'ArrowDown') {
  const current = rects[currentIndex];
  const gap = (rect: GridRect) => direction === 'ArrowDown'
    ? rect.top - (current.top + current.height)
    : current.top - (rect.top + rect.height);
  let nearest: GridRect | undefined;
  for (const rect of rects) {
    if (rect !== current && gap(rect) >= -1 && (!nearest || gap(rect) < gap(nearest))) nearest = rect;
  }
  if (!nearest) return currentIndex;

  const currentX = current.left + current.width / 2;
  let bestIndex = currentIndex;
  let bestDistance = Number.POSITIVE_INFINITY;
  rects.forEach((rect, index) => {
    if (gap(rect) < -1 || !sharesRow(nearest, rect)) return;
    // Zero when the item lies directly above or below the current center.
    const distance = Math.max(0, rect.left - currentX, currentX - (rect.left + rect.width));
    if (distance < bestDistance) {
      bestDistance = distance;
      bestIndex = index;
    }
  });
  return bestIndex;
}

export function isGridDirection(key: string): key is GridDirection {
  return key === 'ArrowLeft' || key === 'ArrowRight' || key === 'ArrowUp' || key === 'ArrowDown';
}
