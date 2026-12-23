import { describe, expect, it } from 'vitest';
import { formatEditableText, parseEditableText } from './editableText';

const bytes = (text: string) => new TextEncoder().encode(text);

describe('editable text', () => {
  it.each(['a\nb\n', 'a\r\nb\r\n', 'a\rb\r', '\ufeffa\r\nb', 'Grüße 🎉', ''])('writes %j back unchanged', (content) => {
    const parsed = parseEditableText(bytes(content))!;
    expect(parsed.text).not.toMatch(/\r|\ufeff/);
    expect(formatEditableText(parsed.text, parsed)).toBe(content);
  });

  it('uses the most common line ending of a mixed file', () => {
    expect(parseEditableText(bytes('a\r\nb\r\nc\n'))).toEqual({ text: 'a\nb\nc\n', lineEnding: '\r\n', byteOrderMark: false });
  });

  it('refuses what is not UTF-8 text', () => {
    expect(parseEditableText(Uint8Array.of(0x47, 0x72, 0xfc, 0xdf))).toBeUndefined();
    expect(parseEditableText(Uint8Array.of(0xff, 0xfe, 0x68, 0))).toBeUndefined();
    expect(parseEditableText(bytes('a\0b'))).toBeUndefined();
  });
});
