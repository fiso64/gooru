<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import ViewerSurroundings from './ViewerSurroundings.svelte';
  import { continuesPicture, immersiveView, lookIn } from '$lib/stores/immersiveView';
  import { claimFocus } from '$lib/utils/focus';
  import { matchesShortcut } from '$lib/utils/keyboard';
  import type { ViewerStageMedia } from '$lib/utils/media';
  import type { ShownPicture } from '$lib/utils/pictureExtension';

  /** What the shell needs a ViewerStage inside of it to do. */
  type StageProps = { backdrop?: Snippet; onPictureChange?: () => void };

  // What every viewer has around its sidebar and stage: the dialog itself, the
  // immersive background and the rail with the fullscreen button.
  let { titleID, file, backgroundSource, fullscreen, picture, onClose, children, rail } = $props<{
    /** The element that names the dialog. */
    titleID: string;
    file?: ViewerStageMedia;
    /** A small picture of the file for the blurred background. */
    backgroundSource: string;
    fullscreen: boolean;
    picture: () => ShownPicture | null | undefined;
    onClose: () => void;
    children: Snippet<[StageProps]>;
    /** Buttons below the fullscreen button. */
    rail: Snippet;
  }>();

  let dialogElement = $state<HTMLDivElement | undefined>();
  let extensionShown = $state(false);
  let pictureVersion = $state(0);
  const look = $derived(lookIn($immersiveView, fullscreen));
  const immersive = $derived(look !== 'off');
  const extendable = $derived(continuesPicture(look));

  onMount(() => claimFocus(dialogElement, document.activeElement instanceof HTMLElement ? document.activeElement : undefined));

  function toggleFullscreen() {
    // Reuse ViewerStage's existing fullscreen button so the rail action follows the same
    // enter/exit behavior and fullscreen-by-default close guard as the F shortcut/control.
    dialogElement
      ?.querySelector<HTMLButtonElement>('.viewer-stage .viewer-mode-button[aria-label="Toggle fullscreen"]')
      ?.click();
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.target !== event.currentTarget || !matchesShortcut(event, 'Escape')) return;
    event.preventDefault();
    event.stopPropagation();
    onClose();
  }
</script>

<div
  bind:this={dialogElement}
  class="lightbox"
  class:immersive
  class:extendable
  class:extended={extendable && extensionShown}
  role="dialog"
  aria-modal="true"
  aria-labelledby={titleID}
  tabindex="-1"
  onclick={(event) => { if (event.target === event.currentTarget) onClose(); }}
  onkeydown={handleKeydown}
>
  {#snippet surroundings(inStage: boolean)}
    <ViewerSurroundings {file} source={backgroundSource} {look} {inStage} {fullscreen} {picture} {pictureVersion} bind:extended={extensionShown} />
  {/snippet}
  {#snippet backdrop()}{@render surroundings(true)}{/snippet}
  {#if $immersiveView.look !== 'off'}{@render surroundings(false)}{/if}

  {@render children({
    backdrop: immersive ? backdrop : undefined,
    onPictureChange: extendable ? () => (pictureVersion += 1) : undefined
  })}

  <aside class="lightbox-rail">
    <button class="g-btn g-btn-ghost" type="button" title="Fullscreen (F)" aria-label="Toggle fullscreen" onclick={toggleFullscreen}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M8 3H3v5M16 3h5v5M8 21H3v-5M16 21h5v-5" />
      </svg>
    </button>
    {@render rail()}
  </aside>
</div>
