<script lang="ts">
  import { onMount } from 'svelte';
  import type { FileItem } from '$lib/api/types';
  import { isMarkdown } from '$lib/utils/media';
  import { loadText } from '$lib/utils/textContent';
  import MarkdownContent from './MarkdownContent.svelte';

  let { file } = $props<{ file: FileItem }>();
  let text = $state('');
  let formatted = $state.raw<DocumentFragment | undefined>();

  onMount(() => {
    const request = new AbortController();
    void load(request.signal).catch(() => {});
    return () => request.abort();
  });

  async function load(signal: AbortSignal) {
    // Only as much as fits. Markdown has addresses that are not shown.
    const [content, markdown] = await Promise.all([
      loadText(file.media_urls.content, isMarkdown(file) ? 2048 : 1024, signal),
      isMarkdown(file) ? import('$lib/utils/markdown') : undefined
    ]);
    if (signal.aborted) return;
    if (markdown) formatted = markdown.renderMarkdown(content.text);
    else text = content.text.trimStart();
  }
</script>

<!-- The button around it already names the file, and its links must not be reachable. -->
<span class="text-thumbnail" class:formatted aria-hidden="true" inert>
  {#if formatted}<MarkdownContent content={formatted} />{:else}{text}{/if}
</span>

<style>
  .text-thumbnail {
    position: absolute;
    inset: 0;
    padding: 12px 12px 0;
    overflow: hidden;
    background: var(--bg-2);
    color: var(--text-2);
    font: 400 10px/1.5 var(--font-mono);
    text-align: left;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* A small version of the page in the viewer. */
  .text-thumbnail.formatted {
    zoom: 0.64;
    padding: 20px 20px 0;
    color: var(--text);
    font: 400 15px/1.5 var(--font-ui);
    white-space: normal;
  }
</style>
