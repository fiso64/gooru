export type ViewerConfiguredFitMode = 'fit_window' | 'fit_down_only' | 'original_size_if_fit' | 'actual';
export type ViewerFitMode = ViewerConfiguredFitMode;

export type ViewerGeometryInput = {
  intrinsicWidth: number;
  intrinsicHeight: number;
  viewportWidth: number;
  viewportHeight: number;
  rotation: number;
  fitMode: ViewerFitMode;
  boundActualSizeToFit?: boolean;
  inset?: number;
  maxScale?: number;
};

export type ViewerGeometry = {
  width: number;
  height: number;
  rotation: number;
  scale: number;
};

export function normalizeViewerRotation(rotation: number): number {
  const normalized = ((rotation % 360) + 360) % 360;
  return normalized === 360 ? 0 : normalized;
}

export function rotateViewer(rotation: number, direction: 'left' | 'right'): number {
  // Keep the visual angle continuous so CSS transitions always take the requested
  // quarter-turn direction across 0/360. Geometry normalizes separately for sizing.
  return rotation + (direction === 'left' ? -90 : 90);
}

/**
 * Where a point on the screen is on an element turned by `rotation`, as seen by
 * the element: 0 to 1 along its own width and height.
 */
export function pointOnRotated(rect: Pick<DOMRect, 'left' | 'top' | 'width' | 'height'>, x: number, y: number, rotation: number): { x: number; y: number } {
  const across = (x - rect.left) / rect.width;
  const down = (y - rect.top) / rect.height;
  switch (normalizeViewerRotation(rotation)) {
    case 90: return { x: down, y: 1 - across };
    case 180: return { x: 1 - across, y: 1 - down };
    case 270: return { x: 1 - down, y: across };
    default: return { x: across, y: down };
  }
}

export function viewerGeometry(input: ViewerGeometryInput): ViewerGeometry {
  const intrinsicWidth = Math.max(0, input.intrinsicWidth);
  const intrinsicHeight = Math.max(0, input.intrinsicHeight);
  const viewportWidth = Math.max(0, input.viewportWidth - 2 * Math.max(0, input.inset ?? 0));
  const viewportHeight = Math.max(0, input.viewportHeight - 2 * Math.max(0, input.inset ?? 0));
  const normalizedRotation = normalizeViewerRotation(input.rotation);

  if (!intrinsicWidth || !intrinsicHeight || !viewportWidth || !viewportHeight) {
    return { width: intrinsicWidth, height: intrinsicHeight, rotation: input.rotation, scale: 1 };
  }

  const quarterTurn = normalizedRotation === 90 || normalizedRotation === 270;
  const rotatedWidth = quarterTurn ? intrinsicHeight : intrinsicWidth;
  const rotatedHeight = quarterTurn ? intrinsicWidth : intrinsicHeight;
  const maxScale = input.maxScale ?? Number.POSITIVE_INFINITY;
  const fitScale = Math.min(viewportWidth / rotatedWidth, viewportHeight / rotatedHeight, maxScale);

  if (input.fitMode === 'actual') {
    const scale = (input.boundActualSizeToFit ?? true) ? Math.min(1, fitScale) : 1;
    return { width: intrinsicWidth * scale, height: intrinsicHeight * scale, rotation: input.rotation, scale };
  }
  // Both non-upscaling policies are intentionally distinct public modes even though
  // contain geometry makes them equivalent today: if the original fits, keep 1:1;
  // otherwise scale down to fit. Keeping both names preserves the requested contract
  // and leaves room for future fit policies without a config migration.
  const scale = input.fitMode === 'fit_window' ? fitScale : Math.min(1, fitScale);

  return {
    width: intrinsicWidth * scale,
    height: intrinsicHeight * scale,
    rotation: input.rotation,
    scale
  };
}

export type ViewerMediaTransform = {
  zoom?: number;
  panX?: number;
  panY?: number;
};

export function viewerMediaStyle(geometry: ViewerGeometry, transform: ViewerMediaTransform = {}): string {
  const zoom = Math.max(0, transform.zoom ?? 1);
  const panX = Number.isFinite(transform.panX) ? (transform.panX ?? 0) : 0;
  const panY = Number.isFinite(transform.panY) ? (transform.panY ?? 0) : 0;
  return [
    'position:absolute',
    'left:50%',
    'top:50%',
    `width:${geometry.width}px`,
    `height:${geometry.height}px`,
    'max-width:none',
    'max-height:none',
    `transform:translate(calc(-50% + ${panX}px), calc(-50% + ${panY}px)) rotate(${geometry.rotation}deg) scale(${zoom})`,
    'transform-origin:center center'
  ].join(';');
}

/**
 * The size to lay a file out with while only a small still of it is there. The still tells
 * the shape: stored sizes can miss that a photo or a video is turned.
 */
export function stillGeometry(stored: { width: number; height: number }, still: { width: number; height: number }): { width: number; height: number } {
  if (still.width <= 0 || still.height <= 0) return stored;
  if (stored.width <= 0 || stored.height <= 0) return still;
  const matches = (width: number, height: number) => Math.abs(Math.log((width / height) / (still.width / still.height))) < 0.04;
  if (matches(stored.width, stored.height)) return stored;
  if (matches(stored.height, stored.width)) return { width: stored.height, height: stored.width };
  return { width: stored.width, height: Math.max(1, Math.round(stored.width * still.height / still.width)) };
}
