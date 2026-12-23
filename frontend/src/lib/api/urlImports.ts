import { ApiError } from './client';
import type { ApiErrorResponse } from './types';

/** A file the server downloaded from a pasted link and keeps until it is released. */
export interface URLImport {
  id: string;
  name: string;
  size: number;
  type: string;
  modified_ms?: number;
  /** Tags of the post the link led to. */
  tags?: string[];
  content_id?: string;
}

export interface URLImportProgress {
  name?: string;
  received?: number;
  total?: number;
}

type URLImportEvent = URLImportProgress & { file?: URLImport; error?: { code: string; message: string } };

const endpoint = '/api/v1/url-imports';
const partType = 'application/vnd.gooru.url-import';

export function urlImportContentURL(id: string): string {
  return `${endpoint}/${encodeURIComponent(id)}/content`;
}

/** Stands in for a downloaded file in an upload; the server swaps in the real content. */
export function urlImportUploadFile(item: URLImport): File {
  return new File([item.id], item.name, { type: partType, lastModified: item.modified_ms ?? Date.now() });
}

export async function downloadURL(
  csrfToken: string,
  url: string,
  onProgress: (progress: URLImportProgress) => void,
  signal: AbortSignal
): Promise<URLImport> {
  const response = await fetch(endpoint, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-Gooru-CSRF': csrfToken },
    body: JSON.stringify({ url }),
    signal
  });
  if (!response.ok || !response.body) {
    const payload = await response.json().catch(() => undefined) as ApiErrorResponse | undefined;
    throw new ApiError(response.status, payload?.error.code ?? 'http_error', payload?.error.message ?? `Request failed with HTTP ${response.status}`);
  }

  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffered = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    const lines = (buffered + value).split('\n');
    buffered = lines.pop() ?? '';
    for (const line of lines) {
      if (!line) continue;
      const event = JSON.parse(line) as URLImportEvent;
      if (event.error) throw new ApiError(response.status, event.error.code, event.error.message);
      if (event.file) return event.file;
      onProgress(event);
    }
  }
  throw new ApiError(0, 'network_error', 'the connection to Gooru was lost');
}

/** Best effort: the server also drops downloads on its own after a while. */
export function releaseURLImports(csrfToken: string, ids: string[]): void {
  if (!ids.length) return;
  void fetch(endpoint, {
    method: 'DELETE',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-Gooru-CSRF': csrfToken },
    body: JSON.stringify({ ids }),
    // Lets the request finish while the page closes.
    keepalive: true
  }).catch(() => undefined);
}
