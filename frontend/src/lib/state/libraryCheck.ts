import type { UploadMatchesResponse } from '$lib/api/types';
import type { HashingStrategy } from '$lib/utils/contentHash';
import { createContentHasher, type ContentHasher } from '$lib/utils/contentHasher';

/** A staged file, by a key that stays the same while other files come and go. */
export interface CheckedFile {
  key: number;
  size: number;
  /** Missing for files the server holds; those have a hash from the start. */
  file?: Blob;
  hash?: string;
}

export interface LibraryMatch {
  id: string;
  tags: string[];
}

export interface CheckResult {
  hash: string;
  match?: LibraryMatch;
}

type Match = (body: { sizes?: number[]; hashes?: string[] }) => Promise<UploadMatchesResponse>;

const maxValuesPerRequest = 5000;
const flushDelayMs = 150;
const maxHashers = 4;

function chunks<T>(values: T[], size: number): T[][] {
  const result: T[][] = [];
  for (let start = 0; start < values.length; start += size) result.push(values.slice(start, start + size));
  return result;
}

/** Asks which of these contents the library has. */
export async function lookUpHashes(match: Match, hashes: string[]): Promise<Map<string, LibraryMatch>> {
  const responses = await Promise.all(chunks([...new Set(hashes)], maxValuesPerRequest).map((batch) => match({ hashes: batch })));
  return new Map(responses.flatMap((response) => response.files.map((file) => [file.content_id, { id: file.id, tags: file.tags }] as const)));
}

/**
 * Finds out which staged files the library has already, without uploading them.
 * Only files whose size occurs in the library, or twice among the staged ones,
 * are read. Nothing waits for the check, and a failure only leaves files
 * unmarked: the upload finds duplicates too.
 */
export function createLibraryCheck(options: {
  match: Match;
  onResults: (results: Map<number, CheckResult>) => void;
  onRemaining: (count: number) => void;
  createHasher?: () => ContentHasher;
  hashers?: number;
}) {
  const { match, onResults, onRemaining, createHasher = createContentHasher } = options;
  const hashers = options.hashers ?? Math.min(maxHashers, Math.max(1, (globalThis.navigator?.hardwareConcurrency ?? 2) - 1));

  let staged = new Map<number, CheckedFile>();
  let seen = new Set<number>();
  // Files to hash or look up, until their result is in.
  const open = new Set<number>();
  let queue: CheckedFile[] = [];
  let hashed = new Map<number, string>();
  let strategy: HashingStrategy = 'partial';
  let running = 0;
  let flushTimer: ReturnType<typeof setTimeout> | undefined;

  function reportRemaining() {
    onRemaining(open.size);
  }

  async function flush() {
    clearTimeout(flushTimer);
    flushTimer = undefined;
    const batch = hashed;
    hashed = new Map();
    if (!batch.size) return;
    try {
      const matches = await lookUpHashes(match, [...batch.values()]);
      const results = new Map<number, CheckResult>();
      for (const [key, hash] of batch) {
        if (staged.has(key)) results.set(key, { hash, match: matches.get(hash) });
      }
      if (results.size) onResults(results);
    } catch {
      // Left unmarked.
    }
    for (const key of batch.keys()) open.delete(key);
    reportRemaining();
  }

  function addHash(key: number, hash: string) {
    hashed.set(key, hash);
    flushTimer ??= setTimeout(() => void flush(), flushDelayMs);
  }

  async function runHasher() {
    let hasher: ContentHasher | undefined;
    let entry: CheckedFile | undefined;
    try {
      while ((entry = queue.shift())) {
        if (!staged.has(entry.key) || !entry.file) continue;
        hasher ??= createHasher();
        const hash = await hasher.hash(entry.file, strategy);
        if (hash) addHash(entry.key, hash);
        else open.delete(entry.key);
      }
    } catch {
      if (entry) open.delete(entry.key);
    } finally {
      hasher?.close();
      running -= 1;
      if (running === 0) {
        // Whatever is left has no working hasher.
        for (const left of queue) open.delete(left.key);
        queue = [];
        if (!hashed.size) reportRemaining();
      }
    }
  }

  function enqueue(entries: CheckedFile[]) {
    for (const entry of entries) {
      if (open.has(entry.key) || !staged.has(entry.key)) continue;
      open.add(entry.key);
      if (entry.hash) addHash(entry.key, entry.hash);
      else queue.push(entry);
    }
    reportRemaining();
    while (running < hashers && running < queue.length) {
      running += 1;
      void runHasher();
    }
  }

  async function check(fresh: CheckedFile[]) {
    enqueue(fresh.filter((entry) => entry.hash));

    const freshSizes = new Set(fresh.map((entry) => entry.size));
    const bySize = new Map<number, CheckedFile[]>();
    for (const entry of staged.values()) {
      if (!freshSizes.has(entry.size)) continue;
      const group = bySize.get(entry.size);
      if (group) group.push(entry);
      else bySize.set(entry.size, [entry]);
    }
    try {
      const responses = await Promise.all(chunks([...freshSizes], maxValuesPerRequest).map((sizes) => match({ sizes })));
      strategy = responses[0]?.hashing_strategy ?? strategy;
      const known = new Set(responses.flatMap((response) => response.sizes));
      const freshKeys = new Set(fresh.map((entry) => entry.key));
      // An earlier file is read only now if a new one has the same size.
      enqueue([...bySize].flatMap(([size, group]) =>
        group.length > 1 ? group.filter((entry) => !entry.hash) : known.has(size) ? group.filter((entry) => freshKeys.has(entry.key) && !entry.hash) : []));
    } catch {
      // Left unmarked.
    }
  }

  return {
    /** Takes the files that are staged now, in the order they are listed. */
    sync(entries: CheckedFile[]) {
      staged = new Map(entries.map((entry) => [entry.key, entry]));
      const fresh = entries.filter((entry) => !seen.has(entry.key));
      seen = new Set(staged.keys());
      if (open.size) {
        queue = queue.filter((entry) => staged.has(entry.key));
        for (const key of open) if (!staged.has(key)) open.delete(key);
        reportRemaining();
      }
      if (fresh.length) void check(fresh);
    }
  };
}
