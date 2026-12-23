import { uploadItemTagSyncDelta, type UploadItem, type UploadItemTagSyncDelta } from './uploadItems';

export interface UploadTagSyncGroup {
  delta: UploadItemTagSyncDelta;
  items: UploadItem[];
}

/** Collects items whose tags change in the same way, to change them with one request. */
export function groupPendingTagSyncs(items: UploadItem[], maxItems = 1000): UploadTagSyncGroup[] {
  const groups: UploadTagSyncGroup[] = [];
  const open = new Map<string, UploadTagSyncGroup>();
  for (const item of items) {
    if (!item.tagSyncPending || !item.remoteFileID || item.tagSyncError) continue;
    const delta = uploadItemTagSyncDelta(item);
    const key = JSON.stringify([[...delta.add].sort(), [...delta.remove].sort()]);
    let group = open.get(key);
    if (!group || group.items.length >= maxItems) {
      group = { delta, items: [] };
      open.set(key, group);
      groups.push(group);
    }
    group.items.push(item);
  }
  return groups;
}

export type UploadTagReconciliationStep = () => Promise<boolean>;

export function createUploadTagReconciliationWave(onSettled: () => Promise<void> | void) {
  const runs = new Map<object, Promise<void>>();
  let generation = 0;
  let refreshedGeneration = 0;
  let refreshRun: Promise<void> | null = null;

  async function refreshWhenIdle() {
    if (refreshRun) return refreshRun;

    const run = (async () => {
      while (runs.size === 0 && refreshedGeneration < generation) {
        const targetGeneration = generation;
        try {
          await onSettled();
        } finally {
          refreshedGeneration = targetGeneration;
        }
      }
    })();
    refreshRun = run;
    try {
      await run;
    } finally {
      if (refreshRun === run) refreshRun = null;
      if (runs.size === 0 && refreshedGeneration < generation) void refreshWhenIdle();
    }
  }

  function run(key: object, step: UploadTagReconciliationStep) {
    const existing = runs.get(key);
    if (existing) return existing;

    generation += 1;
    const task = (async () => {
      try {
        while (await step()) {
          // Keep one row inside the same wave while edits arrive during an in-flight mutation.
        }
      } finally {
        runs.delete(key);
        if (runs.size === 0) await refreshWhenIdle();
      }
    })();
    runs.set(key, task);
    return task;
  }

  return {
    run,
    isRunning: (key: object) => runs.has(key)
  };
}
