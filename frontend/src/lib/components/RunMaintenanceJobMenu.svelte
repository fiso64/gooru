<script lang="ts">
  import { listMaintenanceJobs, runMaintenanceJob, type MaintenanceJob } from '$lib/api/operations';
  import type { Job } from '$lib/api/types';
  import { authState } from '$lib/stores/auth';
  import { errorMessage } from '$lib/utils/format';
  import PopupMenu from './PopupMenu.svelte';

  let {
    jobs,
    authScope,
    onStarted
  } = $props<{
    jobs: Job[];
    authScope: number;
    onStarted: () => Promise<void> | void;
  }>();

  let maintenanceJobs = $state<MaintenanceJob[]>([]);
  let loading = $state(false);
  let menu: PopupMenu | undefined;
  let menuOpen = $state(false);
  let startingIDs = $state<string[]>([]);
  let error = $state('');
  let refreshSequence = 0;

  // The catalog includes running state, so refresh it whenever the surrounding
  // Jobs view receives a new auth scope or durable-operation snapshot.
  $effect(() => refreshForJobsSnapshot(authScope, jobs));

  function refreshForJobsSnapshot(_scope: number, _jobs: Job[]) {
    if (!$authState.user) {
      refreshSequence += 1;
      maintenanceJobs = [];
      loading = false;
      menu?.hide();
      startingIDs = [];
      error = '';
      return;
    }
    void refreshCatalog();
  }

  async function refreshCatalog() {
    const sequence = ++refreshSequence;
    loading = true;
    error = '';
    try {
      const result = await listMaintenanceJobs();
      if (sequence === refreshSequence) maintenanceJobs = result.items;
    } catch (cause) {
      if (sequence === refreshSequence) {
        maintenanceJobs = [];
        error = errorMessage(cause);
      }
    } finally {
      if (sequence === refreshSequence) loading = false;
    }
  }

  function jobBusy(job: MaintenanceJob) {
    return job.running || startingIDs.includes(job.id);
  }

  async function start(job: MaintenanceJob) {
    if (jobBusy(job)) return;
    menu?.hide();
    error = '';
    startingIDs = [...startingIDs, job.id];
    try {
      const result = await runMaintenanceJob(job.id, $authState.csrfToken);
      maintenanceJobs = maintenanceJobs.map((item) => item.id === result.job.id ? result.job : item);
      await onStarted();
      await refreshCatalog();
    } catch (cause) {
      error = errorMessage(cause);
    } finally {
      startingIDs = startingIDs.filter((id) => id !== job.id);
    }
  }
</script>

<div class="maintenance-control">
  <button class="g-btn g-btn-sm maintenance-menu-button" type="button" aria-haspopup="menu" aria-expanded={menuOpen} onclick={(event) => menu?.toggle(event.currentTarget)}>Run job</button>
  <PopupMenu bind:this={menu} bind:open={menuOpen} label="Runnable maintenance jobs" width={250}>
    {#each maintenanceJobs as job (job.id)}
      <button type="button" role="menuitem" disabled={jobBusy(job)} title={job.description} onclick={() => start(job)}>
        <span class="maintenance-menu-item">{job.name}{#if jobBusy(job)}<span>Running</span>{:else if job.stopped}<span>Stopped</span>{/if}</span>
      </button>
    {:else}
      <p>{loading ? 'Loading…' : 'No runnable jobs'}</p>
    {/each}
  </PopupMenu>
  {#if error}
    <div class="maintenance-error" role="alert">{error}</div>
  {/if}
</div>

<style>
  .maintenance-control {
    position: relative;
  }

  .maintenance-menu-button::after {
    content: '▾';
    margin-left: 6px;
    font-size: 9px;
  }

  .maintenance-menu-item {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 16px;
  }

  .maintenance-menu-item span {
    color: var(--text-3);
    font-size: 12px;
  }

  .maintenance-error {
    position: absolute;
    top: 100%;
    right: 0;
    margin-top: 8px;
    color: var(--danger);
    font-size: 11px;
    text-align: right;
    white-space: nowrap;
  }

  @media (max-width: 760px) {
    .maintenance-error {
      right: auto;
      left: 0;
      text-align: left;
    }
  }
</style>
