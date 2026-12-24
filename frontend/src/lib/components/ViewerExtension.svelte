<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { createPictureExtension, type PictureExtension, type ShownPicture } from '$lib/utils/pictureExtension';

  let { picture, version, look, black = false, shown = $bindable(false) } = $props<{
    /** The picture on the screen: null without any to extend, undefined while the last one stays for the next. */
    picture: () => ShownPicture | null | undefined;
    /** Changes whenever the picture or its place may have changed. */
    version: number;
    look: 'extend' | 'blur';
    /** Fades into black instead of the color of the theme. */
    black?: boolean;
    shown?: boolean;
  }>();

  let canvas: HTMLCanvasElement;
  let extension: PictureExtension | undefined;
  let fadeTo: [number, number, number] = [0, 0, 0];

  onMount(() => {
    const background = black ? '#000' : getComputedStyle(canvas).getPropertyValue('--bg').trim();
    fadeTo = rgb(background);
    extension = createPictureExtension(canvas, background);
    // Browsers take the context away when the graphics driver restarts, and only give it back if asked to.
    const lost = (event: Event) => {
      event.preventDefault();
      extension = undefined;
      shown = false;
    };
    const restored = () => {
      extension = createPictureExtension(canvas, background);
      update();
    };
    canvas.addEventListener('webglcontextlost', lost);
    canvas.addEventListener('webglcontextrestored', restored);
    return () => {
      canvas.removeEventListener('webglcontextlost', lost);
      canvas.removeEventListener('webglcontextrestored', restored);
      extension?.dispose();
    };
  });

  // Right away and without a transition: the picture changes at once, and for as long as
  // its surroundings belong to another one, it does not look like they are one picture.
  $effect(() => {
    void [version, look];
    untrack(update);
  });

  function rgb(color: string): [number, number, number] {
    const context = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d');
    if (!context) return [0, 0, 0];
    context.fillStyle = color;
    context.fillRect(0, 0, 1, 1);
    const [red, green, blue] = context.getImageData(0, 0, 1, 1).data;
    return [red / 255, green / 255, blue / 255];
  }

  function update() {
    const next = picture();
    if (next === undefined) return;
    if (!extension || next === null) {
      shown = false;
      return;
    }
    const { x, y, width, height } = canvas.getBoundingClientRect();
    if (extension.draw(next, { canvas: { x, y, width, height }, fadeTo, fade: 0.55, style: look })) shown = true;
  }
</script>

<canvas bind:this={canvas} class="viewer-extension" class:shown aria-hidden="true"></canvas>

<style>
  .viewer-extension {
    position: absolute;
    inset: 0;
    z-index: -1;
    width: 100%;
    height: 100%;
    visibility: hidden;
  }

  .viewer-extension.shown {
    visibility: visible;
  }
</style>
