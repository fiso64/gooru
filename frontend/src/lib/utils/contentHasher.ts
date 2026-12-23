import type { HashingStrategy } from './contentHash';

export interface ContentHasher {
  /** Resolves to an empty string if the file cannot be read. One file at a time. */
  hash(file: Blob, strategy: HashingStrategy): Promise<string>;
  close(): void;
}

/** Hashes files in a worker, so that the page stays responsive. */
export function createContentHasher(): ContentHasher {
  const worker = new Worker(new URL('./contentHash.worker.ts', import.meta.url), { type: 'module' });
  return {
    hash: (file, strategy) => new Promise((resolve, reject) => {
      worker.onmessage = (event: MessageEvent<string>) => resolve(event.data);
      worker.onerror = () => reject(new Error('the hashing worker failed'));
      worker.postMessage({ file, strategy });
    }),
    close: () => worker.terminate()
  };
}
