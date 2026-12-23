export const maxEditableBytes = 1024 * 1024;

export type EditableText = {
  /** With \n line endings, like the value of a text area. */
  text: string;
  lineEnding: '\n' | '\r\n' | '\r';
  byteOrderMark: boolean;
};

/** Text that can be written back without changing the rest of the file, or undefined if it is not UTF-8. */
export function parseEditableText(bytes: Uint8Array): EditableText | undefined {
  let decoded: string;
  try {
    decoded = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch {
    return undefined;
  }
  if (decoded.includes('\0')) return undefined;
  const byteOrderMark = decoded.startsWith('\ufeff');
  if (byteOrderMark) decoded = decoded.slice(1);

  // A file that mixes line endings gets the most common one.
  const counts = { '\n': 0, '\r\n': 0, '\r': 0 };
  for (const [ending] of decoded.matchAll(/\r\n|\r|\n/g)) counts[ending as EditableText['lineEnding']] += 1;
  const lineEnding = counts['\r\n'] > counts['\n'] && counts['\r\n'] >= counts['\r'] ? '\r\n' : counts['\r'] > counts['\n'] ? '\r' : '\n';
  return { text: decoded.replace(/\r\n?/g, '\n'), lineEnding, byteOrderMark };
}

export function formatEditableText(text: string, original: EditableText): string {
  return (original.byteOrderMark ? '\ufeff' : '') + text.replaceAll('\n', original.lineEnding);
}
