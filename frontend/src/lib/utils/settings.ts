import type { CustomLink, Setting, UploadFolder } from '$lib/api/types';

const mebibyte = 1024 * 1024;
const acronyms: Record<string, string> = { ui: 'UI', jpeg: 'JPEG', png: 'PNG', saucenao: 'SauceNAO', iqdb: 'IQDB', google_lens: 'Google Lens', source: 'Post link' };

/** "fit_window" as "Fit window". */
export function choiceLabel(value: string): string {
  if (acronyms[value]) return acronyms[value];
  const text = value.split(/[_-]/).map((word) => acronyms[word] ?? word).join(' ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export function bytesToMebibytes(bytes: number): string {
  return String(Number((bytes / mebibyte).toFixed(3)));
}

export function mebibytesToBytes(text: string): number | null {
  const value = Number(text.trim().replace(',', '.'));
  return text.trim() !== '' && Number.isFinite(value) ? Math.round(value * mebibyte) : null;
}

export function parseInteger(text: string): number | null {
  return /^-?\d+$/.test(text.trim()) ? Number(text.trim()) : null;
}

/** A value as one line of text, for locked settings and the config file's value. */
export function readableSetting(setting: Pick<Setting, 'type' | 'unit'>, value: unknown): string {
  if (Array.isArray(value)) {
    if (!value.length) return 'None';
    if (setting.type === 'upload_targets') return (value as UploadFolder[]).map((folder) => `${folder.name} (${folder.path})`).join(', ');
    if (setting.type === 'links') return (value as CustomLink[]).map((link) => link.name).join(', ');
    if (setting.type === 'choices') return value.map(choiceLabel).join(', ');
    return value.join(', ') + (setting.unit ? ` ${setting.unit}` : '');
  }
  if (typeof value === 'boolean') return value ? 'On' : 'Off';
  if (setting.type === 'bytes') return value ? `${bytesToMebibytes(Number(value))} MiB` : 'No limit';
  if (value === '' || value === null || value === undefined) return setting.type === 'choice' ? 'Theme default' : 'Not set';
  if (setting.type === 'choice') return choiceLabel(String(value));
  return `${value}${setting.unit ? ` ${setting.unit}` : ''}`;
}

/** A value as the config file would have it. */
export function configValue(setting: Pick<Setting, 'type'>, value: unknown): string {
  if (Array.isArray(value)) return value.length ? value.join(', ') : 'none';
  if (setting.type === 'bytes') return value ? String(value) : 'no limit';
  return String(value ?? '') || 'not set';
}

/** Whether both have the same folders on disk, whatever their other details are. */
export function sameFolders(left: UploadFolder[], right: UploadFolder[]): boolean {
  return left.length === right.length && left.every((folder) => right.some((other) => other.id === folder.id && other.path === folder.path));
}

/** An unused ID for a new folder, made from its name. */
export function uploadFolderID(name: string, taken: string[]): string {
  const base = name.toLowerCase().normalize('NFKD').replace(/\p{M}/gu, '').replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '') || 'folder';
  let id = base;
  for (let next = 2; taken.includes(id); next += 1) id = `${base}-${next}`;
  return id;
}
