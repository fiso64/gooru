import { ApiError } from '$lib/api/client';
import type { FileItem } from '$lib/api/types';
import { errorMessage } from './format';

export function isDuplicateContent(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'duplicate_content';
}

export function contentErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === 'content_changed') return 'This file was changed elsewhere since you opened it. Open it again to see the current version.';
    if (error.code === 'name_conflict') return 'Another file already has the new name.';
    if (error.code === 'duplicate_content') return `${error.message.charAt(0).toUpperCase()}${error.message.slice(1)}.`;
    if (error.code === 'upload_too_large') return 'The file is larger than the upload limit.';
  }
  return errorMessage(error);
}

/** The server decides; this tells what to expect. A file takes over the extension of another type. */
export function nameAfterReplacing(file: Pick<FileItem, 'name' | 'media_type'>, chosen: Pick<File, 'name' | 'type'>): string {
  const extension = /[^.](\.[^.]+)$/;
  const next = chosen.name.match(extension)?.[1].toLowerCase();
  const current = file.name.match(extension)?.[1] ?? '';
  const sameType = Boolean(chosen.type) && chosen.type === file.media_type.split(';')[0].trim();
  if (!next || next === current.toLowerCase() || sameType) return file.name;
  return file.name.slice(0, file.name.length - current.length) + next;
}
