import type { FileItem } from '$lib/api/types';

// Unsaved edits whose editor went away without asking, as with the browser's
// Back button. They last until the page is closed.
const drafts = new Map<string, string>();

function key(file: FileItem) {
  return `${file.id}:${file.content_id}`;
}

export function readTextDraft(file: FileItem): string | undefined {
  return drafts.get(key(file));
}

export function keepTextDraft(file: FileItem, text: string | undefined) {
  if (text === undefined) drafts.delete(key(file));
  else drafts.set(key(file), text);
}
