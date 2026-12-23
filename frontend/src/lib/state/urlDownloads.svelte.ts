import type { URLImport, URLImportProgress } from '$lib/api/urlImports';
import { errorMessage } from '$lib/utils/format';

const maxParallelDownloads = 3;

export interface URLDownload {
  key: number;
  url: string;
  name: string;
  received: number;
  total: number;
  status: 'waiting' | 'downloading' | 'downloaded' | 'error';
  error: string;
}

interface URLDownloadOptions {
  download: (url: string, onProgress: (progress: URLImportProgress) => void, signal: AbortSignal) => Promise<URLImport>;
  release: (ids: string[]) => void;
  onDownloaded: (files: URLImport[]) => void;
}

/**
 * Downloads of pasted links, until each is staged for upload.
 *
 * Files are handed over in the order the links were pasted, because the upload
 * order decides the order in the library. A failed download holds nothing up.
 */
export function createURLDownloads({ download, release, onDownloaded }: URLDownloadOptions) {
  let items = $state<URLDownload[]>([]);
  let nextKey = 0;
  const controllers = new Map<number, AbortController>();
  const files = new Map<number, URLImport>();

  function add(urls: string[]) {
    for (const url of urls) items.push({ key: nextKey++, url, name: '', received: 0, total: 0, status: 'waiting', error: '' });
    startWaiting();
  }

  function startWaiting() {
    for (const item of items) {
      if (controllers.size >= maxParallelDownloads) return;
      if (item.status === 'waiting') void run(item);
    }
  }

  async function run(item: URLDownload) {
    const controller = new AbortController();
    controllers.set(item.key, controller);
    Object.assign(item, { status: 'downloading', received: 0, total: 0, error: '' });
    try {
      const file = await download(item.url, (progress) => {
        if (progress.name) item.name = progress.name;
        if (progress.total) item.total = progress.total;
        if (progress.received) item.received = progress.received;
      }, controller.signal);
      if (controller.signal.aborted) {
        release([file.id]);
        return;
      }
      files.set(item.key, file);
      item.status = 'downloaded';
    } catch (error) {
      if (controller.signal.aborted) return;
      item.status = 'error';
      item.error = errorMessage(error);
    } finally {
      if (controllers.get(item.key) === controller) controllers.delete(item.key);
    }
    handOver();
    startWaiting();
  }

  function handOver() {
    const ready: URLImport[] = [];
    const rest: URLDownload[] = [];
    let blocked = false;
    for (const item of items) {
      const file = files.get(item.key);
      if (file && !blocked) {
        files.delete(item.key);
        ready.push(file);
        continue;
      }
      if (item.status !== 'error') blocked = true;
      rest.push(item);
    }
    if (!ready.length) return;
    items = rest;
    onDownloaded(ready);
  }

  function remove(key: number) {
    controllers.get(key)?.abort();
    controllers.delete(key);
    const file = files.get(key);
    if (file) release([file.id]);
    files.delete(key);
    items = items.filter((item) => item.key !== key);
    handOver();
    startWaiting();
  }

  function retry(key: number) {
    const item = items.find((candidate) => candidate.key === key);
    if (item?.status !== 'error') return;
    item.status = 'waiting';
    startWaiting();
  }

  function clear() {
    for (const controller of controllers.values()) controller.abort();
    controllers.clear();
    release(Array.from(files.values(), (file) => file.id));
    files.clear();
    items = [];
  }

  return {
    get items() { return items; },
    add,
    remove,
    retry,
    clear
  };
}
