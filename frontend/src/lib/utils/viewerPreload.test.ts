import { afterEach, describe, expect, it, vi } from 'vitest';
import { clearViewerPreloadCache, pendingViewerFrame, preloadViewerMediaSource, preparedViewerFrame, retainViewerPreloads, viewerPreloadSource, type PreloadableViewerMedia } from './viewerPreload';

function media(overrides: Partial<PreloadableViewerMedia> = {}): PreloadableViewerMedia {
  return {
    id: 'file-1',
    media_kind: 'image',
    media_type: 'image/jpeg',
    media_urls: { content: '/content/file-1', preview: '/preview/file-1' },
    ...overrides
  };
}

describe('viewer preload source policy', () => {
  afterEach(() => {
    clearViewerPreloadCache();
    vi.unstubAllGlobals();
  });

  it('preloads the same derived source normal images show by default', () => {
    expect(viewerPreloadSource(media())).toBe('/preview/file-1');
  });

  it('preloads original GIF bytes so animation is decoded before navigation', () => {
    expect(viewerPreloadSource(media({ media_type: 'image/gif' }))).toBe('/content/file-1');
  });

  it('preloads playable content for video and audio', () => {
    expect(viewerPreloadSource(media({ media_kind: 'video', media_type: 'video/mp4' }))).toBe('/content/file-1');
    expect(viewerPreloadSource(media({ media_kind: 'audio', media_type: 'audio/mpeg' }))).toBe('/content/file-1');
  });

  it('keeps at most two image decodes in flight and continues queued work as slots free', async () => {
    const started: string[] = [];
    const pending = new Map<string, () => void>();

    class FakeImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 100;
      naturalHeight = 80;
      private source = '';

      set src(value: string) {
        this.source = value;
        if (!value) return;
        queueMicrotask(() => this.onload?.());
      }

      get src() {
        return this.source;
      }

      decode() {
        started.push(this.source);
        return new Promise<void>((resolve) => pending.set(this.source, resolve));
      }
    }

    vi.stubGlobal('window', {});
    vi.stubGlobal('Image', FakeImage);

    const first = preloadViewerMediaSource(media({ id: '1' }), '/image/1');
    const second = preloadViewerMediaSource(media({ id: '2' }), '/image/2');
    const third = preloadViewerMediaSource(media({ id: '3' }), '/image/3');
    const fourth = preloadViewerMediaSource(media({ id: '4' }), '/image/4');

    await vi.waitFor(() => expect(started).toEqual(['/image/1', '/image/2']));

    pending.get('/image/1')?.();
    await first;
    await vi.waitFor(() => expect(started).toEqual(['/image/1', '/image/2', '/image/3']));
    expect(started).not.toContain('/image/4');

    pending.get('/image/2')?.();
    await second;
    await vi.waitFor(() => expect(started).toEqual(['/image/1', '/image/2', '/image/3', '/image/4']));

    pending.get('/image/3')?.();
    pending.get('/image/4')?.();
    await Promise.all([third, fourth]);
  });

  it('keeps retained in-flight preloads alive and aborts only the rest', async () => {
    const assigned: string[] = [];
    class NeverLoadingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      set src(value: string) { assigned.push(value); }
      get src() { return assigned[assigned.length - 1] ?? ''; }
    }
    vi.stubGlobal('window', {});
    vi.stubGlobal('Image', NeverLoadingImage);

    const next = preloadViewerMediaSource(media({ id: 'next' }), '/image/next');
    const stale = preloadViewerMediaSource(media({ id: 'stale' }), '/image/stale');
    stale.catch(() => undefined);
    await vi.waitFor(() => expect(assigned).toEqual(['/image/next', '/image/stale']));

    // Navigating onto "next": its download must not be restarted.
    retainViewerPreloads([{ fileID: 'next', source: '/image/next' }]);
    await expect(stale).rejects.toThrow(/Cancelled/);
    expect(assigned).toEqual(['/image/next', '/image/stale', '']);
    // Same promise, no new request for the retained target.
    expect(preloadViewerMediaSource(media({ id: 'next' }), '/image/next')).toBe(next);
    expect(assigned).toHaveLength(3);
    next.catch(() => undefined);
  });

  function stubFrames(size: { width: number; height: number }) {
    const bitmap = { close: vi.fn() };
    const createImageBitmap = vi.fn(async () => bitmap);
    class DecodedImage {
      onload: (() => void) | null = null;
      naturalWidth = size.width;
      naturalHeight = size.height;
      set src(_value: string) { queueMicrotask(() => this.onload?.()); }
    }
    vi.stubGlobal('window', {});
    vi.stubGlobal('Image', DecodedImage);
    vi.stubGlobal('createImageBitmap', createImageBitmap);
    return { bitmap, createImageBitmap };
  }

  it('prepares a frame that fits the screen and gives it up with the preload', async () => {
    const { bitmap, createImageBitmap } = stubFrames({ width: 6000, height: 3000 });
    const fetched = vi.fn(async () => new Response('bytes'));
    vi.stubGlobal('fetch', fetched);
    const revoke = vi.spyOn(URL, 'revokeObjectURL');

    const loading = preloadViewerMediaSource(media({ id: 'big' }), '/big', { frameBox: { width: 1000, height: 1000 } });
    expect(pendingViewerFrame('big', '/big')).toBeDefined();
    expect(preparedViewerFrame('big', '/big')).toBeUndefined();
    await loading;

    expect(createImageBitmap).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ resizeWidth: 1000, resizeHeight: 500 }));
    const frame = preparedViewerFrame('big', '/big');
    expect(frame).toMatchObject({ width: 6000, height: 3000 });
    expect(pendingViewerFrame('big', '/big')).toBeUndefined();
    expect(fetched).toHaveBeenCalledTimes(1);

    clearViewerPreloadCache();
    expect(bitmap.close).toHaveBeenCalledTimes(1);
    expect(revoke).toHaveBeenCalledWith(frame!.url);
    revoke.mockRestore();
  });

  it('does not enlarge small pictures', async () => {
    const { createImageBitmap } = stubFrames({ width: 300, height: 200 });
    vi.stubGlobal('fetch', vi.fn(async () => new Response('bytes')));
    await preloadViewerMediaSource(media({ id: 'small' }), '/small', { frameBox: { width: 1000, height: 1000 } });
    expect(createImageBitmap).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ resizeWidth: 300, resizeHeight: 200 }));
  });

  it('keeps the pictures seen last for the way back, up to a limit', async () => {
    stubFrames({ width: 300, height: 200 });
    const fetched = vi.fn(async (_source: string) => new Response('bytes'));
    vi.stubGlobal('fetch', fetched);
    const box = { frameBox: { width: 1000, height: 1000 } };
    for (let index = 0; index < 9; index++) {
      const id = `page-${index}`;
      await preloadViewerMediaSource(media({ id }), `/${id}`, box);
      retainViewerPreloads([{ fileID: id, source: `/${id}` }]);
    }
    const kept = Array.from({ length: 9 }, (_, index) => Boolean(preparedViewerFrame(`page-${index}`, `/page-${index}`)));
    // The current one and the six before it.
    expect(kept).toEqual([false, false, true, true, true, true, true, true, true]);
    await preloadViewerMediaSource(media({ id: 'page-5' }), '/page-5', box);
    expect(fetched).toHaveBeenCalledTimes(9);
  });
});
