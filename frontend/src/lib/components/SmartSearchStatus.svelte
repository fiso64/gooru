<script lang="ts">
  import { createSmartSearchQuery } from '$lib/queries/smartSearch';
  import { formatBytes } from '$lib/utils/format';

  const query = createSmartSearchQuery();
  const status = $derived(query.data);
  const downloading = $derived(status?.activity === 'downloading');
  const done = $derived((downloading ? status?.downloaded_bytes : status?.indexed_files) ?? 0);
  const total = $derived((downloading ? status?.download_bytes : status?.files) ?? 0);
</script>

{#if status?.enabled}
  {#if downloading}
    <p role="status">{#if !total}Starting the download{:else}Downloading the model, {formatBytes(done)} of {formatBytes(total)}{/if}</p>
  {:else if status.activity}
    <p role="status">Looking at files, {done.toLocaleString()} of {total.toLocaleString()}</p>
  {:else if !status.error}
    <p role="status">Ready, {done.toLocaleString()} file{done === 1 ? '' : 's'} indexed</p>
  {/if}
  {#if status.activity && total > 0}<div class="progress"><div style:width={`${(done / total) * 100}%`}></div></div>{/if}
  {#if status.error}<p class="setting-error" role="alert">{status.error}</p>{/if}
{/if}

<style>
  .progress {
    max-width: 320px;
    margin-top: 6px;
  }
</style>
