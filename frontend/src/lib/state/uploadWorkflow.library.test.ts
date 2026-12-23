import { describe, expect, it, vi } from 'vitest';

vi.mock('svelte', async () => {
  const actual = await vi.importActual<typeof import('svelte')>('svelte');
  return { ...actual, untrack: (value: unknown) => typeof value === 'function' ? (value as () => unknown)() : value };
});

import type { CheckedFile, LibraryMatch } from './libraryCheck';
import { groupPendingTagSyncs } from './uploadTagReconciliation';
import { createUploadWorkflow } from './uploadWorkflow.svelte';

const file = (name: string) => ({ name, size: 10, type: 'image/jpeg', lastModified: 0 } as File);

function stagedWorkflow(names: string[], tags = 'new') {
  let staged: CheckedFile[] = [];
  const workflow = createUploadWorkflow({ onStagedChange: (entries) => { staged = entries; } });
  workflow.tags = tags;
  workflow.select(names.map(file));
  const found = (hashes: string[], matches: Record<string, LibraryMatch>) =>
    workflow.applyLibraryCheck(new Map(staged.map((entry, index) => [entry.key, { hash: hashes[index], match: matches[hashes[index]] }])));
  return { workflow, found, staged: () => staged };
}

const imported = async (variables: { files: File[]; itemTags?: string[][] }) => ({
  affected_count: 1,
  files: variables.files.map(({ name }) => ({ id: `new-${name}`, name, size: 10, target_id: '', status: 'imported' }))
} as never);

describe('staged files that are in the library', () => {
  it('shows the tags of the library, and applies edits without an upload', async () => {
    const { workflow, found } = stagedWorkflow(['a', 'b']);
    found(['hash-a', 'hash-b'], { 'hash-a': { id: 'file-a', tags: ['cat', 'dog'] } });
    expect(workflow.items.map((item) => item.tags)).toEqual([['cat', 'dog', 'new'], ['new']]);

    workflow.setItemTags(0, ['cat', 'new']);
    const upload = vi.fn(imported);
    const onFound = vi.fn();
    // Tagged elsewhere since.
    const lookUp = async () => new Map([['hash-a', { id: 'file-a', tags: ['cat', 'dog', 'late'] }]]);
    await workflow.submit(upload, { lookUp, onFound });

    expect(upload.mock.calls[0][0].files.map(({ name }) => name)).toEqual(['b']);
    expect(onFound).toHaveBeenCalledOnce();
    expect(workflow.items[0]).toMatchObject({ status: 'duplicate_existing', remoteFileID: 'file-a', tags: ['cat', 'late', 'new'], tagSyncPending: true });
    expect(workflow.itemTagSyncDelta(0)).toEqual({ add: ['new'], remove: ['dog'] });
    expect(workflow.items[1]).toMatchObject({ status: 'imported', remoteFileID: 'new-b' });
    expect(workflow.status).toBe('1 duplicate existing / 1 imported');
  });

  it('uploads a file that left the library, or that nobody can confirm', async () => {
    for (const lookUp of [async () => new Map(), async () => { throw new Error('offline'); }]) {
      const { workflow, found } = stagedWorkflow(['a']);
      found(['hash-a'], { 'hash-a': { id: 'file-a', tags: ['cat'] } });
      const upload = vi.fn(imported);
      await workflow.submit(upload, { lookUp, onFound: () => undefined });
      expect(upload).toHaveBeenCalledOnce();
      expect(upload.mock.calls[0][0].itemTags).toEqual([['cat', 'new']]);
      expect(workflow.items[0].status).toBe('imported');
    }
  });

  it('marks files staged twice and removes all duplicates at once', () => {
    const { workflow, found, staged } = stagedWorkflow(['a', 'b', 'c', 'd']);
    found(['x', 'y', 'x', 'z'], { z: { id: 'file-z', tags: [] } });
    expect(workflow.items.map((item) => Boolean(item.stagedTwice))).toEqual([false, false, true, false]);
    workflow.removeStagedDuplicates();
    expect(workflow.items.map((item) => item.name)).toEqual(['a', 'b']);
    expect(workflow.files.map(({ name }) => name)).toEqual(['a', 'b']);
    expect(staged()).toHaveLength(2);
  });

  it('shows all tags of a duplicate that only the upload found', async () => {
    const { workflow } = stagedWorkflow(['a']);
    await workflow.submit(async () => ({
      affected_count: 0,
      files: [{ id: 'file-a', name: 'a', size: 10, target_id: '', status: 'duplicate_existing', tags: ['cat', 'new'] }]
    } as never));
    expect(workflow.items[0]).toMatchObject({ tags: ['cat', 'new'], tagSyncPending: false });
  });

  it('groups equal tag changes into few requests', () => {
    const pending = (tags: string[], id: string) => ({ name: id, size: 1, type: '', status: 'duplicate_existing' as const, progress: 100, tags, tagSyncBaseTags: ['old'], tagSyncPending: true, remoteFileID: id });
    const groups = groupPendingTagSyncs([pending(['old', 'a'], '1'), pending(['a', 'old'], '2'), pending([], '3'), pending(['old', 'a'], '4')], 2);
    expect(groups.map((group) => group.items.map((item) => item.name))).toEqual([['1', '2'], ['3'], ['4']]);
  });
});
