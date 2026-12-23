<script lang="ts">
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient } from '$lib/api/client';
  import { runMaintenanceJob } from '$lib/api/operations';
  import { workLabel, workPercent } from '$lib/jobs';
  import { createSmartSearchQuery, smartSearchKey } from '$lib/queries/smartSearch';
  import { authState } from '$lib/stores/auth';
  import { errorMessage, formatBytes } from '$lib/utils/format';

  const query = createSmartSearchQuery();
  const status = $derived(query.data);
  const indexed = $derived(status?.indexed_files ?? 0);
  const percent = $derived(status?.work && workPercent(status.work));

  const queryClient = useQueryClient();
  let deleting = $state(false);
  let starting = $state(false);
  let actionError = $state('');

  async function start() {
    starting = true;
    actionError = '';
    try {
      await runMaintenanceJob('smart-search', $authState.csrfToken);
      await query.refetch();
    } catch (cause) {
      actionError = errorMessage(cause);
    } finally {
      starting = false;
    }
  }

  async function deleteData() {
    deleting = true;
    actionError = '';
    try {
      queryClient.setQueryData(smartSearchKey, await new ApiClient($authState.csrfToken).deleteSmartSearchData());
    } catch (cause) {
      actionError = errorMessage(cause);
    } finally {
      deleting = false;
    }
  }
</script>

{#if status?.enabled}
  {#if status.work}
    <p role="status">{workLabel(status.work)}</p>
    {#if percent !== undefined}<div class="progress"><div style:width={`${percent}%`}></div></div>{/if}
  {:else if status.stopped}
    <div class="kept">
      <span role="status">Stopped, {indexed.toLocaleString()} of {status.files.toLocaleString()} files indexed. New files wait too.</span>
      <button class="g-btn g-btn-sm" type="button" disabled={starting} onclick={start}>Continue</button>
    </div>
    {#if actionError}<p class="setting-error" role="alert">{actionError}</p>{/if}
  {:else if !status.error}
    <p role="status">Ready, {indexed.toLocaleString()} file{indexed === 1 ? '' : 's'} indexed</p>
  {/if}
  {#if status.error}<p class="setting-error" role="alert">{status.error}</p>{/if}
{:else if status && status.stored_bytes > 0}
  <div class="kept">
    <span role="status">The model and the index are kept and take up {formatBytes(status.stored_bytes)}.</span>
    <button class="g-btn g-btn-sm" type="button" disabled={deleting} onclick={deleteData}>{deleting ? 'Deleting…' : 'Delete them'}</button>
  </div>
  {#if actionError}<p class="setting-error" role="alert">{actionError}</p>{/if}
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
