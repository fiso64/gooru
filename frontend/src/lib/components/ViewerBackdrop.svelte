<script lang="ts">
  import { untrack } from 'svelte';
  import { blurPixels } from '$lib/utils/blurPixels';
  import { gridThumbnail } from '$lib/utils/gridThumbnails';
  import type { ViewerStageMedia } from '$lib/utils/media';
  import { preloadViewerMediaSource, preparedViewerFrame } from '$lib/utils/viewerPreload';

  let { file, source } = $props<{
    file?: ViewerStageMedia;
    /** A small picture of the file. Without one, the background is plain. */
    source: string;
  }>();

  // The next picture fades in on top of the previous one, so that the background never flashes.
  const canvases = $state<HTMLCanvasElement[]>([]);
  let front = 0;
  let painted = false;

  const longestSide = 320;
  const blurRadius = 20;

  $effect(() => {
    const target = file;
    const address = source;
    let current = true;
    untrack(() => {
      if (!target || !address) {
        paint();
        return;
      }
      const ready = preparedViewerFrame(target.id, address)?.bitmap ?? gridThumbnail(target.id);
      if (ready) {
        paint(ready);
        return;
      }
      void load(target, address).then((picture) => { if (current) paint(picture); }, () => { if (current) paint(); });
    });
    return () => { current = false; };
  });

  async function load(target: ViewerStageMedia, address: string): Promise<ImageBitmap | HTMLImageElement | undefined> {
    if (!address.startsWith('blob:')) {
      // The stage uses the same small picture until the file is ready.
      await preloadViewerMediaSource(target, address, { still: true, frameBox: { width: 1024, height: 1024 } });
      return preparedViewerFrame(target.id, address)?.bitmap;
    }
    const image = new Image();
    image.src = address;
    await image.decode();
    return image;
  }

  function paint(picture?: ImageBitmap | HTMLImageElement) {
    const next = canvases[1 - front];
    const context = next?.getContext('2d', { willReadFrequently: true });
    if (!context) return;
    const width = (picture instanceof HTMLImageElement ? picture.naturalWidth : picture?.width) || 16;
    const height = (picture instanceof HTMLImageElement ? picture.naturalHeight : picture?.height) || 10;
    const scale = longestSide / Math.max(width, height);
    next.width = Math.max(1, Math.round(width * scale));
    next.height = Math.max(1, Math.round(height * scale));
    // Transparent pictures must not let the previous one through.
    context.fillStyle = getComputedStyle(next).backgroundColor;
    context.fillRect(0, 0, next.width, next.height);
    if (picture) context.drawImage(picture, 0, 0, next.width, next.height);
    else paintGlow(context, getComputedStyle(next));
    const pixels = context.getImageData(0, 0, next.width, next.height);
    blurPixels(pixels.data, next.width, next.height, blurRadius);
    context.putImageData(pixels, 0, 0);
    canvases[front].style.zIndex = '0';
    next.style.zIndex = '1';
    front = 1 - front;
    if (painted && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      next.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 350, easing: 'ease-out' });
    }
    painted = true;
  }

  /** For files that have no picture: glass needs something behind it to look like glass. */
  function paintGlow(context: CanvasRenderingContext2D, style: CSSStyleDeclaration) {
    const { width, height } = context.canvas;
    const spots: Array<[number, number, number, string, number]> = [
      [0.12, 0.1, 0.6, style.getPropertyValue('--accent'), 0.38],
      [0.92, 0.95, 0.65, style.getPropertyValue('--accent'), 0.24],
      [0.6, 0.35, 0.5, style.getPropertyValue('--text'), 0.1]
    ];
    for (const [x, y, size, color, strength] of spots) {
      const glow = context.createRadialGradient(x * width, y * height, 0, x * width, y * height, size * width);
      glow.addColorStop(0, color);
      glow.addColorStop(1, 'transparent');
      context.globalAlpha = strength;
      context.fillStyle = glow;
      context.fillRect(0, 0, width, height);
    }
    context.globalAlpha = 1;
  }
</script>

<div class="viewer-backdrop" aria-hidden="true">
  <canvas bind:this={canvases[0]} width="1" height="1"></canvas>
  <canvas bind:this={canvases[1]} width="1" height="1"></canvas>
</div>

<style>
  .viewer-backdrop {
    position: absolute;
    inset: 0;
    z-index: -1;
    overflow: hidden;
    background: var(--bg);
  }

  canvas {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    /* Blurring mixes colors into greys. */
    filter: saturate(1.6);
    background: var(--bg);
  }

  /* Text and controls stay readable on any picture. */
  .viewer-backdrop::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 2;
    background: color-mix(in srgb, var(--bg) 53%, transparent);
  }

  :global(.viewer-stage:fullscreen) > .viewer-backdrop::after {
    background: rgb(0 0 0 / 0.5);
  }
</style>
