import type { Job, UploadImportResponse } from '$lib/api/types';
import { urlImportUploadFile, type URLImport } from '$lib/api/urlImports';
import { isTerminalJob } from '$lib/utils/format';
import type { CheckResult, LibraryMatch } from './libraryCheck';

export type UploadItemStatus =
  | 'staged'
  | 'waiting'
  | 'uploading'
  | 'queued'
  | 'importing'
  | 'imported'
  | 'uploaded'
  | 'duplicate_existing'
  | 'duplicate_in_batch'
  | 'skipped'
  | 'error'
  | 'canceled';

export type UploadAddedAtStrategy = 'queue' | 'reverse_queue' | 'modtime';
export type UploadItemTagSyncOperation = 'add' | 'remove';

export interface UploadItemTagSyncDelta {
  add: string[];
  remove: string[];
}

export interface UploadItem {
  name: string;
  size: number;
  type: string;
  previewFile?: File;
  /** The download on the server this item came from, if it was a pasted link. */
  urlImportID?: string;
  batchID?: number;
  tags?: string[];
  tagSyncBaseTags?: string[];
  tagSyncPending?: boolean;
  tagSyncError?: string;
  targetID?: string;
  queueTimeMs?: number;
  remoteFileID?: string;
  /** Tells staged items apart while others come and go. */
  stagedKey?: number;
  /** Known for a staged item once it was compared with the library. */
  contentHash?: string;
  /** The library's file with the same content as this staged item. */
  existing?: LibraryMatch;
  /** An earlier staged item has the same content. */
  stagedTwice?: boolean;
  status: UploadItemStatus;
  progress: number;
  error?: string;
}

export type UploadTargetOption = { id: string; name: string; added_at_strategy?: UploadAddedAtStrategy; default_tags?: string[] };
export type UploadStatusCounts = Partial<Record<UploadItemStatus, number>>;

export function effectiveUploadTargetID(targetID: string, targets: UploadTargetOption[]): string {
  if (targetID && targets.some((target) => target.id === targetID)) return targetID;
  return targets[0]?.id ?? '';
}

export function normalizeUploadItemTags(tags: string[]): string[] {
  const result: string[] = [];
  const seen = new Set<string>();
  for (const value of tags) {
    const tag = value.trim();
    if (!tag || seen.has(tag)) continue;
    seen.add(tag);
    result.push(tag);
  }
  return result;
}

export function uploadItemTagSyncDelta(item: Pick<UploadItem, 'tags' | 'tagSyncBaseTags'>): UploadItemTagSyncDelta {
  const desired = normalizeUploadItemTags(item.tags ?? []);
  const base = normalizeUploadItemTags(item.tagSyncBaseTags ?? []);
  const desiredSet = new Set(desired);
  const baseSet = new Set(base);
  return {
    add: desired.filter((tag) => !baseSet.has(tag)),
    remove: base.filter((tag) => !desiredSet.has(tag))
  };
}

function hasUploadItemTagSyncDelta(item: UploadItem): boolean {
  const delta = uploadItemTagSyncDelta(item);
  return delta.add.length > 0 || delta.remove.length > 0;
}

let nextStagedKey = 0;

export function stagedUploadItems(files: File[], targetID = '', queueTimeMs = Date.now(), tags: string[] = []): UploadItem[] {
  const initialTags = normalizeUploadItemTags(tags);
  return files.map((file) => ({
    name: file.name,
    size: file.size,
    type: file.type,
    previewFile: file,
    tags: [...initialTags],
    targetID,
    queueTimeMs,
    stagedKey: nextStagedKey++,
    status: 'staged',
    progress: 0
  }));
}

export function stagedURLImportItems(imports: URLImport[], targetID = '', queueTimeMs = Date.now(), tags: string[] = []): UploadItem[] {
  return stagedUploadItems(imports.map(urlImportUploadFile), targetID, queueTimeMs, tags).map((item, index) => ({
    ...item,
    tags: normalizeUploadItemTags([...tags, ...(imports[index].tags ?? [])]),
    size: imports[index].size,
    type: imports[index].type,
    previewFile: undefined,
    urlImportID: imports[index].id,
    contentHash: imports[index].content_id
  }));
}

/** Once an item is in the library, its media comes from there. */
export function heldURLImportID(item: UploadItem): string | undefined {
  return item.remoteFileID ? undefined : item.urlImportID;
}

export function retargetStagedUploadItems(items: UploadItem[], targetID: string): UploadItem[] {
  return items.map((item) => item.status === 'staged' ? { ...item, targetID } : item);
}

export function setUploadItemTagsInPlace(items: UploadItem[], index: number, tags: string[]): void {
  const current = items[index];
  if (!current) return;
  if (current.status !== 'staged' && current.tagSyncBaseTags === undefined) {
    current.tagSyncBaseTags = normalizeUploadItemTags(current.tags ?? []);
  }
  current.tags = normalizeUploadItemTags(tags);
  current.tagSyncError = '';
  current.tagSyncPending = current.status !== 'staged' && hasUploadItemTagSyncDelta(current);
}

export function markUploadItemTagSyncAppliedInPlace(
  items: UploadItem[],
  index: number,
  operation: UploadItemTagSyncOperation,
  tags: string[]
): void {
  const current = items[index];
  if (!current) return;
  const applied = normalizeUploadItemTags(tags);
  let base = normalizeUploadItemTags(current.tagSyncBaseTags ?? []);
  if (operation === 'add') {
    const baseSet = new Set(base);
    for (const tag of applied) {
      if (!baseSet.has(tag)) {
        base.push(tag);
        baseSet.add(tag);
      }
    }
  } else {
    const removed = new Set(applied);
    base = base.filter((tag) => !removed.has(tag));
  }
  current.tagSyncBaseTags = base;
  current.tagSyncPending = hasUploadItemTagSyncDelta(current);
  current.tagSyncError = '';
}

function uploadItemTagSyncBaseMatches(current: string[] | undefined, expected: string[] | undefined): boolean {
  if (current === undefined || expected === undefined) return current === expected;
  const normalizedCurrent = normalizeUploadItemTags(current);
  const normalizedExpected = normalizeUploadItemTags(expected);
  return normalizedCurrent.length === normalizedExpected.length
    && normalizedCurrent.every((tag, index) => tag === normalizedExpected[index]);
}

/** Applies what was changed since the base to the tags the library has now. */
function rebaseTags(desired: string[], base: string[], remote: string[]): string[] {
  const delta = uploadItemTagSyncDelta({ tags: desired, tagSyncBaseTags: base });
  const removed = new Set(delta.remove);
  return normalizeUploadItemTags([...remote, ...delta.add]).filter((tag) => !removed.has(tag));
}

/**
 * Notes what the library has for a staged item. Its tags become those of the
 * library's file, plus the ones added and minus the ones removed while staged.
 */
export function setLibraryMatchInPlace(item: UploadItem, { hash, match }: CheckResult): void {
  item.contentHash = hash;
  if (match) item.tags = rebaseTags(item.tags ?? [], item.existing?.tags ?? [], match.tags);
  item.existing = match;
}

/** Marks the second and further staged items with the same content. */
export function markStagedTwiceInPlace(items: UploadItem[]): void {
  const seen = new Set<string>();
  for (const item of items) {
    if (item.status !== 'staged') continue;
    const hash = item.contentHash;
    const stagedTwice = Boolean(hash && seen.has(hash));
    if (Boolean(item.stagedTwice) !== stagedTwice) item.stagedTwice = stagedTwice;
    if (hash) seen.add(hash);
  }
}

/** A staged item whose content is in the library needs no upload, only its tags. */
export function itemInLibrary(item: UploadItem, existing: LibraryMatch, batchID: number): UploadItem {
  const next: UploadItem = {
    ...item,
    batchID,
    remoteFileID: existing.id,
    tagSyncBaseTags: [...existing.tags],
    tagSyncError: '',
    existing: undefined,
    stagedTwice: undefined,
    status: 'duplicate_existing',
    progress: 100,
    error: ''
  };
  next.tagSyncPending = hasUploadItemTagSyncDelta(next);
  return next;
}

export function rebaseUploadItemTagsFromRemoteInPlace(
  items: UploadItem[],
  index: number,
  remoteTags: string[],
  expectedBaseTags: string[] | undefined
): boolean {
  const current = items[index];
  if (!current || !uploadItemTagSyncBaseMatches(current.tagSyncBaseTags, expectedBaseTags)) return false;
  current.tags = rebaseTags(current.tags ?? [], current.tagSyncBaseTags ?? [], remoteTags);
  current.tagSyncBaseTags = normalizeUploadItemTags(remoteTags);
  const pending = hasUploadItemTagSyncDelta(current);
  if (!pending) current.tagSyncError = '';
  current.tagSyncPending = pending && !current.tagSyncError;
  return true;
}

export function markUploadItemTagSyncErrorInPlace(items: UploadItem[], index: number, message: string): void {
  const current = items[index];
  if (!current) return;
  current.tagSyncPending = false;
  current.tagSyncError = message;
}

export function waitingUploadItems(items: UploadItem[]): UploadItem[] {
  return items.map((item) => ({ ...item, status: 'waiting', progress: 0, error: '' }));
}

export function uploadingItem(items: UploadItem[], index: number): UploadItem[] {
  return updateUploadItem(items, index, (item) => ({ ...item, status: 'uploading', progress: 0, error: '' }));
}

export function uploadProgressItem(items: UploadItem[], index: number, progress: number): UploadItem[] {
  const safeProgress = Math.max(0, Math.min(100, Math.round(progress)));
  return updateUploadItem(items, index, (item) => ({ ...item, status: 'uploading', progress: safeProgress }));
}

export function queuedItem(items: UploadItem[], index: number): UploadItem[] {
  return updateUploadItem(items, index, (item) => ({ ...item, status: 'queued', progress: 100 }));
}

export function itemFromJob(items: UploadItem[], index: number, job: Job): UploadItem[] {
  const current = items[index];
  if (!current) return items;
  const next = itemsFromJob([current], job)[0];
  return next ? updateUploadItem(items, index, () => next) : items;
}

export function itemFromResult(items: UploadItem[], index: number, response: UploadImportResponse): UploadItem[] {
  const current = items[index];
  if (!current) return items;
  const next = itemsFromResult(response, [current])[0];
  return next ? updateUploadItem(items, index, () => next) : items;
}

export function itemsFromJob(items: UploadItem[], job: Job): UploadItem[] {
  const terminal = isTerminalJob(job);
  const completedPrefix = Math.max(0, Math.min(items.length, Math.trunc(job.progress_completed_prefix ?? 0)));
  const status: UploadItemStatus =
    job.status === 'completed' ? 'imported' :
    job.status === 'canceled' ? 'canceled' :
    job.status === 'failed' ? 'error' :
    job.status === 'pending' ? 'queued' : 'importing';
  if (job.status === 'completed' && isUploadImportResponse(job.result)) {
    return itemsFromResult(job.result, items);
  }
  return items.map((item, index) => {
    const progress = terminal || index < completedPrefix ? 100 : item.progress;
    const error = job.status === 'failed' ? job.error ?? 'Import failed' : item.error;
    // Most of a long upload is the same in each of its many updates.
    if (item.status === status && item.progress === progress && item.error === error) return item;
    return { ...item, status, progress, error };
  });
}

export function itemsFromResult(response: UploadImportResponse, previous: UploadItem[] = []): UploadItem[] {
  const previousIndicesByName = new Map<string, number[]>();
  for (let index = 0; index < previous.length; index += 1) {
    const item = previous[index];
    if (!item) continue;
    const matches = previousIndicesByName.get(item.name);
    if (matches) matches.push(index);
    else previousIndicesByName.set(item.name, [index]);
  }
  const previousNameCursor = new Map<string, number>();
  const consumedPrevious = new Set<number>();
  let fallbackCursor = 0;

  const consumePrevious = (name: string, responseIndex: number): UploadItem | undefined => {
    const matches = previousIndicesByName.get(name) ?? [];
    let cursor = previousNameCursor.get(name) ?? 0;
    while (cursor < matches.length && consumedPrevious.has(matches[cursor]!)) cursor += 1;
    previousNameCursor.set(name, cursor + 1);
    const namedIndex = matches[cursor];
    if (namedIndex !== undefined) {
      consumedPrevious.add(namedIndex);
      return previous[namedIndex];
    }

    if (previous[responseIndex] && !consumedPrevious.has(responseIndex)) {
      consumedPrevious.add(responseIndex);
      return previous[responseIndex];
    }
    while (fallbackCursor < previous.length && consumedPrevious.has(fallbackCursor)) fallbackCursor += 1;
    if (fallbackCursor >= previous.length) return undefined;
    const fallbackIndex = fallbackCursor;
    fallbackCursor += 1;
    consumedPrevious.add(fallbackIndex);
    return previous[fallbackIndex];
  };

  return response.files.map((file, index) => {
    const prior = consumePrevious(file.name, index);
    const item: UploadItem = {
      name: file.name,
      size: file.size,
      type: prior?.type ?? '',
      previewFile: prior?.previewFile,
      urlImportID: prior?.urlImportID,
      batchID: prior?.batchID,
      tags: prior?.tags ? [...prior.tags] : [],
      tagSyncBaseTags: prior?.tagSyncBaseTags ? [...prior.tagSyncBaseTags] : undefined,
      tagSyncPending: prior?.tagSyncPending,
      tagSyncError: prior?.tagSyncError,
      targetID: file.target_id,
      queueTimeMs: prior?.queueTimeMs,
      remoteFileID: file.id ?? prior?.remoteFileID,
      status: file.status,
      progress: 100,
      error: file.error
    };
    if (file.tags) {
      item.tags = rebaseTags(item.tags ?? [], item.tagSyncBaseTags ?? item.tags ?? [], file.tags);
      item.tagSyncBaseTags = [...file.tags];
      item.tagSyncPending = hasUploadItemTagSyncDelta(item);
    }
    return item;
  });
}

export function countUploadStatuses(items: UploadItem[]): UploadStatusCounts {
  const counts: UploadStatusCounts = {};
  for (const item of items) counts[item.status] = (counts[item.status] ?? 0) + 1;
  return counts;
}

export function transitionUploadStatus(counts: UploadStatusCounts, previous: UploadItemStatus, next: UploadItemStatus): void {
  if (previous === next) return;
  const previousCount = counts[previous] ?? 0;
  if (previousCount <= 1) delete counts[previous];
  else counts[previous] = previousCount - 1;
  counts[next] = (counts[next] ?? 0) + 1;
}

export function replaceUploadItemInPlace(
  items: UploadItem[],
  index: number,
  next: UploadItem | undefined,
  counts: UploadStatusCounts
): void {
  const current = items[index];
  if (!current || !next) return;
  const previousStatus = current.status;
  Object.assign(current, next);
  transitionUploadStatus(counts, previousStatus, next.status);
}

export function uploadSummaryFromCounts(counts: UploadStatusCounts): string {
  return Object.entries(counts)
    .filter(([, count]) => Boolean(count))
    .map(([status, count]) => `${count} ${status.replace(/_/g, ' ')}`)
    .join(' / ');
}

export function uploadSummary(items: UploadItem[]): string {
  if (!items.length) return '';
  return uploadSummaryFromCounts(countUploadStatuses(items));
}

function updateUploadItem(items: UploadItem[], index: number, update: (item: UploadItem) => UploadItem): UploadItem[] {
  return items.map((item, itemIndex) => (itemIndex === index ? update(item) : item));
}

function isUploadImportResponse(value: unknown): value is UploadImportResponse {
  return Boolean(value && typeof value === 'object' && Array.isArray((value as UploadImportResponse).files));
}