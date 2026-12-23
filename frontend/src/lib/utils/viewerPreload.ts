import { viewerImageSource, type ViewerMedia } from './media';

export type PreloadableViewerMedia = ViewerMedia & { id: string };

export type ViewerPreloadResult = {
  width?: number;
  height?: number;
};

/** A picture that is decoded at the size of the screen, so that it can be drawn at once. */
export type ViewerFrame = {
  bitmap: ImageBitmap;
  /** The downloaded picture itself. Browsers do not cache every file, and none that is protected. Empty for a video. */
  url: string;
  /** Size of the picture itself. */
  width: number;
  height: number;
  /** Size of the download. */
  bytes: number;
};

export type ViewerPreloadOptions = {
  /** Also prepares a frame that fits this many device pixels. */
  frameBox?: { width: number; height: number };
  /** The source is a small still picture of the file, whatever kind the file is. */
  still?: boolean;
  /** The viewer shows this file now and loads it itself if no frame can be made. */
  current?: boolean;
};

type PreloadEntry = {
  promise: Promise<ViewerPreloadResult>;
  frame?: ViewerFrame;
  /** Settles when its frame is ready or cannot be made; undefined from then on. */
  framing?: Promise<void>;
  dispose: () => void;
};

type SlotRelease = () => void;

const preloadCache = new Map<string, PreloadEntry>();
const maxCachedPreloads = 24;
// Pictures that were seen stay for the way back, which matters most where browsers
// must not cache them. They go with the viewer.
const maxSeenFrames = 6;
const maxSeenBytes = 64 << 20;
const maxConcurrentImageDecodes = 2;
let activeImageDecodes = 0;
const imageDecodeWaiters: Array<(release: SlotRelease) => void> = [];

export function viewerPreloadSource(file: PreloadableViewerMedia): string {
  if (file.media_kind === 'video' || file.media_kind === 'audio' || file.media_type.startsWith('audio/')) {
    return file.media_urls.content;
  }
  return viewerImageSource(file, false);
}

function releaseImageDecodeSlot(): void {
  const next = imageDecodeWaiters.shift();
  if (next) {
    next(releaseImageDecodeSlot);
    return;
  }
  activeImageDecodes = Math.max(0, activeImageDecodes - 1);
}

function acquireImageDecodeSlot(): Promise<SlotRelease> {
  if (activeImageDecodes < maxConcurrentImageDecodes) {
    activeImageDecodes += 1;
    return Promise.resolve(releaseImageDecodeSlot);
  }
  return new Promise((resolve) => imageDecodeWaiters.push(resolve));
}

function remember(key: string, entry: PreloadEntry): Promise<ViewerPreloadResult> {
  preloadCache.set(key, entry);
  while (preloadCache.size > maxCachedPreloads) {
    const oldest = preloadCache.keys().next().value as string | undefined;
    if (oldest == null) break;
    const evicted = preloadCache.get(oldest);
    preloadCache.delete(oldest);
    evicted?.dispose();
  }
  return entry.promise;
}

function preloadImage(source: string): PreloadEntry {
  let image: HTMLImageElement | undefined;
  let cancelled = false;
  let settled = false;
  let releaseSlot: SlotRelease | undefined;
  let rejectPromise: ((reason?: unknown) => void) | undefined;

  const finish = (resolve?: (result: ViewerPreloadResult) => void, reject?: (reason?: unknown) => void, result?: ViewerPreloadResult, error?: unknown) => {
    if (settled) return;
    settled = true;
    if (image) {
      image.onload = null;
      image.onerror = null;
    }
    const release = releaseSlot;
    releaseSlot = undefined;
    release?.();
    if (error) reject?.(error);
    else resolve?.(result ?? {});
  };

  const promise = new Promise<ViewerPreloadResult>((resolve, reject) => {
    rejectPromise = reject;
    void acquireImageDecodeSlot().then((release) => {
      releaseSlot = release;
      if (cancelled) {
        finish(undefined, reject, undefined, new Error(`Cancelled image preload ${source}`));
        return;
      }

      image = new Image();
      image.onload = () => {
        const decoded = typeof image!.decode === 'function' ? image!.decode() : Promise.resolve();
        decoded.then(
          () => finish(resolve, reject, { width: image!.naturalWidth, height: image!.naturalHeight }),
          () => finish(resolve, reject, { width: image!.naturalWidth, height: image!.naturalHeight })
        );
      };
      image.onerror = () => finish(undefined, reject, undefined, new Error(`Unable to preload image ${source}`));
      image.src = source;
    });
  });

  return {
    promise,
    dispose: () => {
      cancelled = true;
      if (!image || settled) return;
      image.onload = null;
      image.onerror = null;
      image.src = '';
      finish(undefined, rejectPromise, undefined, new Error(`Cancelled image preload ${source}`));
    }
  };
}

async function decodeFrame(blob: Blob, box: { width: number; height: number }): Promise<ViewerFrame> {
  // Reading the size only needs the header of the picture.
  const url = URL.createObjectURL(blob);
  const probe = new Image();
  try {
    await new Promise<void>((resolve, reject) => {
      probe.onload = () => resolve();
      probe.onerror = () => reject(new Error('Unable to read the picture'));
      probe.src = url;
    });
    const width = probe.naturalWidth;
    const height = probe.naturalHeight;
    const scale = Math.min(1, box.width / width, box.height / height);
    // From a blob, browsers decode and scale outside of the main thread.
    const bitmap = await createImageBitmap(blob, {
      resizeWidth: Math.max(1, Math.round(width * scale)),
      resizeHeight: Math.max(1, Math.round(height * scale)),
      resizeQuality: 'high'
    });
    return { bitmap, url, width, height, bytes: blob.size };
  } catch (error) {
    URL.revokeObjectURL(url);
    throw error;
  }
}

function closeFrame(frame: ViewerFrame | undefined): void {
  if (!frame) return;
  frame.bitmap.close();
  if (frame.url) URL.revokeObjectURL(frame.url);
}

function preloadFrame(source: string, box: { width: number; height: number }, { still, current }: ViewerPreloadOptions): PreloadEntry {
  const controller = new AbortController();
  let fallback: PreloadEntry | undefined;
  const entry: PreloadEntry = {
    promise: Promise.resolve({}),
    dispose: () => {
      controller.abort();
      fallback?.dispose();
      closeFrame(entry.frame);
      entry.frame = undefined;
    }
  };
  const makeFrame = async () => {
    const response = await fetch(source, { signal: controller.signal });
    if (!response.ok) throw new Error(`Unable to preload image ${source}`);
    // Not as a blob right away: browsers write large ones to a file, also those of an encrypted library.
    const blob = new Blob([await response.arrayBuffer()], { type: response.headers.get('content-type') ?? '' });
    // Only decoding is limited, not downloads. Small stills must not wait behind large originals.
    const release = still ? undefined : await acquireImageDecodeSlot();
    try {
      controller.signal.throwIfAborted();
      const frame = await decodeFrame(blob, box);
      if (controller.signal.aborted) {
        closeFrame(frame);
        controller.signal.throwIfAborted();
      }
      return frame;
    } catch (error) {
      if (controller.signal.aborted || still || current) throw error;
      // Formats that only an image element can decode, such as SVG.
      return undefined;
    } finally {
      release?.();
    }
  };
  const framed = makeFrame();
  entry.framing = framed.then((frame) => { entry.frame = frame; }, () => undefined).finally(() => { entry.framing = undefined; });
  entry.promise = framed.then((frame) => {
    if (frame) return { width: frame.width, height: frame.height };
    fallback = preloadImage(source);
    return fallback.promise;
  });
  return entry;
}

function whenIdle(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof requestIdleCallback === 'function') requestIdleCallback(() => resolve(), { timeout: 200 });
    else setTimeout(resolve, 50);
  });
}

/** The first frame of a video, which it starts with when it is shown. */
async function firstFrame(video: HTMLVideoElement, box: { width: number; height: number }): Promise<ViewerFrame | undefined> {
  const width = video.videoWidth;
  const height = video.videoHeight;
  if (width <= 0 || height <= 0) return undefined;
  const scale = Math.min(1, box.width / width, box.height / height);
  const bitmap = await createImageBitmap(video, {
    resizeWidth: Math.max(1, Math.round(width * scale)),
    resizeHeight: Math.max(1, Math.round(height * scale))
  });
  return { bitmap, url: '', width, height, bytes: 0 };
}

function preloadMedia(source: string, kind: 'video' | 'audio', box?: { width: number; height: number }): PreloadEntry {
  const media = document.createElement(kind);
  let disposed = false;
  const promise = new Promise<ViewerPreloadResult>((resolve, reject) => {
    const loaded = () => {
      media.removeEventListener('loadeddata', loaded);
      media.removeEventListener('error', failed);
      if (box && media instanceof HTMLVideoElement && typeof createImageBitmap === 'function') {
        // The video on the screen has just started, and goes first.
        void whenIdle().then(() => disposed ? undefined : firstFrame(media, box)).then((frame) => {
          if (disposed) closeFrame(frame);
          else entry.frame = frame;
        }).catch(() => undefined).then(() => resolve({}));
      } else resolve({});
    };
    const failed = () => {
      media.removeEventListener('loadeddata', loaded);
      media.removeEventListener('error', failed);
      reject(new Error(`Unable to preload ${kind} ${source}`));
    };
    media.preload = 'auto';
    media.addEventListener('loadeddata', loaded, { once: true });
    media.addEventListener('error', failed, { once: true });
    media.src = source;
    media.load();
  });
  const entry: PreloadEntry = {
    promise,
    dispose: () => {
      disposed = true;
      closeFrame(entry.frame);
      entry.frame = undefined;
      media.removeAttribute('src');
      media.load();
    }
  };
  return entry;
}

function preloadKey(fileID: string, source: string): string {
  return `${fileID}|${source}`;
}

export type ViewerPreloadTarget = { fileID: string; source: string };

// Latest-wins cancellation that keeps the work that is still useful. Disposing an
// in-flight preload for the file that just became the requested target aborts
// its download only for the viewer's <img> to start it again from scratch (and,
// under protected-mode no-store responses, a completed one cannot be reused
// from the HTTP cache once its last reference is gone).
export function retainViewerPreloads(keep: ViewerPreloadTarget[]): void {
  const kept = new Set(keep.filter((target) => target.source).map((target) => preloadKey(target.fileID, target.source)));
  let seenFrames = 0;
  let seenBytes = 0;
  for (const [key, entry] of [...preloadCache].reverse()) {
    if (kept.has(key)) continue;
    if (entry.frame?.url && seenFrames < maxSeenFrames && seenBytes + entry.frame.bytes <= maxSeenBytes) {
      seenFrames += 1;
      seenBytes += entry.frame.bytes;
      continue;
    }
    preloadCache.delete(key);
    entry.dispose();
  }
}

/** The frame prepared for this source, if it is ready. It stays owned by the preloader. */
export function preparedViewerFrame(fileID: string, source: string): ViewerFrame | undefined {
  return source ? preloadCache.get(preloadKey(fileID, source))?.frame : undefined;
}

/** Settles once the frame that is being made for this source is there or cannot be made. */
export function pendingViewerFrame(fileID: string, source: string): Promise<void> | undefined {
  return source ? preloadCache.get(preloadKey(fileID, source))?.framing : undefined;
}

export function preloadViewerMediaSource(file: PreloadableViewerMedia, source: string, options: ViewerPreloadOptions = {}): Promise<ViewerPreloadResult> {
  if (typeof window === 'undefined' || !source) return Promise.resolve({});
  const key = preloadKey(file.id, source);
  const cached = preloadCache.get(key);
  if (cached) {
    // The latest ones are the last to go.
    preloadCache.delete(key);
    preloadCache.set(key, cached);
    return cached.promise;
  }

  const kind = options.still ? 'image' : file.media_kind === 'video'
    ? 'video'
    : (file.media_kind === 'audio' || file.media_type.startsWith('audio/') ? 'audio' : 'image');
  const entry = kind !== 'image'
    ? preloadMedia(source, kind, options.frameBox)
    : options.frameBox && typeof createImageBitmap === 'function'
      ? preloadFrame(source, options.frameBox, options)
      : preloadImage(source);
  entry.promise = entry.promise.catch((error) => {
    const current = preloadCache.get(key);
    if (current === entry) preloadCache.delete(key);
    entry.dispose();
    throw error;
  });
  return remember(key, entry);
}

export function preloadViewerMedia(file: PreloadableViewerMedia): Promise<ViewerPreloadResult> {
  return preloadViewerMediaSource(file, viewerPreloadSource(file));
}

export function clearViewerPreloadCache(): void {
  for (const entry of preloadCache.values()) entry.dispose();
  preloadCache.clear();
}
