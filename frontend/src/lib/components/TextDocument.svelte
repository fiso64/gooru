<script lang="ts">
  import { onMount } from 'svelte';
  import MarkdownContent from './MarkdownContent.svelte';
  import { isMarkdown, type ViewerStageMedia } from '$lib/utils/media';
  import { loadText } from '$lib/utils/textContent';

  const maxBytes = 1024 * 1024;
  // Formatting more than this would hold up the viewer for seconds.
  const maxFormatted = 200_000;

  let { file, onReady, onError } = $props<{
    file: ViewerStageMedia;
    onReady: () => void;
    onError: () => void;
  }>();

  let scroller: HTMLDivElement;
  let text = $state<string | undefined>();
  let formatted = $state<DocumentFragment | undefined>();
  let truncated = $state(false);
  let plainForSize = $state(false);

  onMount(() => {
    const request = new AbortController();
    void load(request.signal);
    return () => request.abort();
  });

  async function load(signal: AbortSignal) {
    try {
      const [content, markdown] = await Promise.all([
        loadText(file.media_urls.content, maxBytes, signal),
        isMarkdown(file) ? import('$lib/utils/markdown') : undefined
      ]);
      if (signal.aborted) return;
      plainForSize = Boolean(markdown) && content.text.length > maxFormatted;
      formatted = plainForSize ? undefined : markdown?.renderMarkdown(content.text);
      truncated = content.truncated;
      text = content.text;
      onReady();
    } catch {
      if (!signal.aborted) onError();
    }
  }

  /** Scrolls like a page would for this key. Returns whether it did. */
  export function scrollByKey(event: KeyboardEvent): boolean {
    const page = scroller.clientHeight * 0.9;
    const distance = {
      ArrowDown: 60, ArrowUp: -60, PageDown: page, PageUp: -page, ' ': page,
      Home: -scroller.scrollHeight, End: scroller.scrollHeight
    }[event.key];
    if (distance === undefined) return false;
    scroller.scrollBy({ top: distance });
    return true;
  }
</script>

<div bind:this={scroller} class="text-scroller">
  {#if text !== undefined}
    <article class="text-page" class:plain={!formatted} aria-label={file.name}>
      {#if plainForSize}<p class="text-note first">This file is too long to format, so its text is shown as it is.</p>{/if}
      {#if formatted}
        <MarkdownContent content={formatted} />
      {:else if text === ''}
        <p class="text-note">This file is empty.</p>
      {:else}
        <pre>{text}</pre>
      {/if}
      {#if truncated}<p class="text-note">Only the first megabyte is shown. Open the original to see all of it.</p>{/if}
    </article>
  {/if}
</div>

<style>
  .text-scroller {
    position: absolute;
    inset: 0;
    z-index: 2;
    overflow: auto;
    overscroll-behavior: contain;
    scrollbar-color: var(--border-strong) transparent;
    /* Clear of the arrows at the sides. */
    padding: 36px 72px;
  }

  .text-page {
    box-sizing: border-box;
    max-width: 800px;
    min-height: 100%;
    margin: 0 auto;
    padding: 40px 48px;
    border: 1px solid var(--border);
    border-radius: var(--r-2);
    background: var(--bg);
    color: var(--text);
    font: 400 15px/1.65 var(--font-ui);
    overflow-wrap: anywhere;
    -webkit-user-select: text;
    user-select: text;
  }

  .text-page.plain {
    max-width: 920px;
  }

  pre {
    margin: 0;
    font: 400 13px/1.6 var(--font-mono);
    white-space: pre-wrap;
    tab-size: 4;
  }

  .text-note {
    margin: 24px 0 0;
    color: var(--text-2);
    font-size: 13px;
  }

  .text-note:first-child { margin-top: 0; }
  .text-note.first { margin-bottom: 24px; }

  @media (max-width: 800px) {
    /* The buttons are above the page. */
    .text-scroller { padding: 52px 12px 12px; }
    .text-page { padding: 20px 18px; }
  }
</style>
