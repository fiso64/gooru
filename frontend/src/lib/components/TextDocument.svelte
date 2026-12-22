<script lang="ts">
  import { onMount } from 'svelte';
  import { isMarkdown, type ViewerStageMedia } from '$lib/utils/media';
  import { loadText } from '$lib/utils/textContent';

  const maxBytes = 1024 * 1024;

  let { file, onReady, onError } = $props<{
    file: ViewerStageMedia;
    onReady: () => void;
    onError: () => void;
  }>();

  let scroller: HTMLDivElement;
  let text = $state<string | undefined>();
  let formatted = $state<DocumentFragment | undefined>();
  let truncated = $state(false);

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
      formatted = markdown?.renderMarkdown(content.text);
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
      {#if formatted}
        <div class="markdown" {@attach (node) => node.replaceChildren(formatted!)}></div>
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

  .markdown :global(> :first-child) { margin-top: 0; }
  .markdown :global(> :last-child) { margin-bottom: 0; }
  .markdown :global(:is(p, ul, ol, dl, blockquote, pre, table, details)) { margin: 0 0 16px; }
  .markdown :global(:is(h1, h2, h3, h4, h5, h6)) { margin: 32px 0 12px; font-weight: 600; line-height: 1.25; }
  .markdown :global(h1) { font-size: 28px; }
  .markdown :global(h2) { font-size: 21px; }
  .markdown :global(h3) { font-size: 17px; }
  .markdown :global(:is(h4, h5, h6)) { font-size: 15px; }
  .markdown :global(:is(ul, ol)) { padding-left: 24px; }
  .markdown :global(li > :is(ul, ol)) { margin-bottom: 0; }
  .markdown :global(li + li) { margin-top: 4px; }
  .markdown :global(a) { color: var(--accent); text-underline-offset: 2px; }
  .markdown :global(hr) { height: 1px; margin: 28px 0; border: 0; background: var(--border); }
  .markdown :global(blockquote) { padding-left: 16px; border-left: 3px solid var(--border-strong); color: var(--text-2); }
  .markdown :global(:is(code, kbd)) { padding: 2px 5px; border-radius: 4px; background: color-mix(in oklab, var(--text) 8%, transparent); font: 0.88em var(--font-mono); }
  .markdown :global(pre) { padding: 14px 16px; border-radius: var(--r-2); background: color-mix(in oklab, var(--text) 8%, transparent); overflow-x: auto; font: 13px/1.55 var(--font-mono); overflow-wrap: normal; }
  .markdown :global(pre code) { padding: 0; background: none; font-size: inherit; }
  .markdown :global(table) { display: block; max-width: 100%; overflow-x: auto; border-collapse: collapse; overflow-wrap: normal; }
  .markdown :global(:is(th, td)) { padding: 7px 12px; border: 1px solid var(--border); text-align: left; vertical-align: top; }
  .markdown :global(th) { font-weight: 600; background: color-mix(in oklab, var(--text) 8%, transparent); }

  @media (max-width: 800px) {
    .text-scroller { padding: 12px; }
    .text-page { padding: 20px 18px; }
  }
</style>
