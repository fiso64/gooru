<script lang="ts">
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient } from '$lib/api/client';
  import { createSmartSearchQuery, smartSearchKey } from '$lib/queries/smartSearch';
  import { authState } from '$lib/stores/auth';
  import { errorMessage, formatBytes } from '$lib/utils/format';

  const query = createSmartSearchQuery();
  const status = $derived(query.data);
  const downloading = $derived(status?.activity === 'downloading');
  const done = $derived((downloading ? status?.downloaded_bytes : status?.indexed_files) ?? 0);
  const total = $derived((downloading ? status?.download_bytes : status?.files) ?? 0);

  const queryClient = useQueryClient();
  let deleting = $state(false);
  let deleteError = $state('');

  async function deleteData() {
    deleting = true;
    deleteError = '';
    try {
      queryClient.setQueryData(smartSearchKey, await new ApiClient($authState.csrfToken).deleteSmartSearchData());
    } catch (cause) {
      deleteError = errorMessage(cause);
    } finally {
      deleting = false;
    }
  }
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
{:else if status && status.stored_bytes > 0}
  <div class="kept">
    <span role="status">The model and the index are kept and take up {formatBytes(status.stored_bytes)}.</span>
    <button class="g-btn g-btn-sm" type="button" disabled={deleting} onclick={deleteData}>{deleting ? 'Deleting…' : 'Delete them'}</button>
  </div>
  {#if deleteError}<p class="setting-error" role="alert">{deleteError}</p>{/if}
{/if}

<style>
  .kept {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 12px;
    margin-top: 8px;
    color: var(--text-2);
    font-size: 12.5px;
  }

  .progress {
    max-width: 320px;
    margin-top: 6px;
  }
</style>
