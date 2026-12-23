export type TextContent = { text: string; truncated: boolean };

/** Reads the first bytes of a text file. */
export async function loadText(source: string, maxBytes: number, signal?: AbortSignal): Promise<TextContent> {
  // Local files (blob URLs) are read directly; asking them for a range is not supported everywhere.
  const headers: HeadersInit = source.startsWith('blob:') ? {} : { Range: `bytes=0-${maxBytes - 1}` };
  const response = await fetch(source, { credentials: 'same-origin', headers, signal });
  if (!response.ok) throw new Error(`Unable to load text (${response.status})`);
  const bytes = new Uint8Array(await response.arrayBuffer());
  const total = Number(response.headers.get('Content-Range')?.split('/')[1]) || bytes.length;
  return { text: decodeText(bytes.subarray(0, maxBytes)), truncated: total > maxBytes };
}

/** UTF-8 or UTF-16 by its byte order mark, and Windows-1252 for anything that is not valid UTF-8. */
export function decodeText(bytes: Uint8Array): string {
  if (bytes[0] === 0xff && bytes[1] === 0xfe) return new TextDecoder('utf-16le').decode(bytes);
  if (bytes[0] === 0xfe && bytes[1] === 0xff) return new TextDecoder('utf-16be').decode(bytes);
  try {
    // Streaming leaves out a character that was cut off at the end.
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes, { stream: true });
  } catch {
    return new TextDecoder('windows-1252').decode(bytes);
  }
}
