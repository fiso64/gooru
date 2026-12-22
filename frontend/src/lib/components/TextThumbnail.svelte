<script lang="ts">
  import { onMount } from 'svelte';
  import { loadText } from '$lib/utils/textContent';

  let { source } = $props<{ source: string }>();
  let text = $state('');

  onMount(() => {
    const request = new AbortController();
    loadText(source, 1024, request.signal).then((content) => { text = content.text.trimStart(); }, () => {});
    return () => request.abort();
  });
</script>

<!-- The button around it already names the file. -->
<span class="text-thumbnail" aria-hidden="true">{text}</span>

<style>
  .text-thumbnail {
    position: absolute;
    inset: 0;
    padding: 12px 12px 0;
    overflow: hidden;
    background: var(--bg-2);
    color: var(--text-2);
    font: 400 10px/1.5 var(--font-mono);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
