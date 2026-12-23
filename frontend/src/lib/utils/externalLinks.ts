import type { FileItem } from '$lib/api/types';

/**
 * Fills a custom link with details of a file. Without a value for one of its
 * placeholders the link would lead nowhere useful, so there is none.
 */
export function fillCustomLink(template: string, file: Pick<FileItem, 'name' | 'tags'>): string | null {
  let complete = true;
  const url = template.replace(/\{([^{}]*)\}/g, (_match, placeholder: string) => {
    const value = placeholderValue(placeholder, file);
    if (!value) complete = false;
    return encodeURIComponent(value);
  });
  return complete ? url : null;
}

function placeholderValue(placeholder: string, file: Pick<FileItem, 'name' | 'tags'>): string {
  if (placeholder === 'name') return file.name.replace(/(?<=.)\.[^.]*$/, '');
  if (placeholder === 'tags') return file.tags.join(' ');
  if (!placeholder.startsWith('tag:')) return '';
  const prefix = `${placeholder.slice('tag:'.length)}:`;
  return file.tags.find((tag) => tag.startsWith(prefix))?.slice(prefix.length) ?? '';
}
