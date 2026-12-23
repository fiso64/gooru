import { afterEach, describe, expect, it, vi } from 'vitest';
import { decodeText, loadText } from './textContent';

afterEach(() => vi.unstubAllGlobals());

describe('decodeText', () => {
  it('reads UTF-8, UTF-16 and older Western files', () => {
    expect(decodeText(new TextEncoder().encode('Grüße'))).toBe('Grüße');
    expect(decodeText(Uint8Array.of(0xef, 0xbb, 0xbf, 0x68, 0x69))).toBe('hi');
    expect(decodeText(Uint8Array.of(0xff, 0xfe, 0x68, 0, 0x69, 0))).toBe('hi');
    expect(decodeText(Uint8Array.of(0x47, 0x72, 0xfc, 0xdf, 0x65))).toBe('Grüße');
  });

  it('leaves out a character that was cut off', () => {
    expect(decodeText(new TextEncoder().encode('aü').subarray(0, 2))).toBe('a');
  });
});

describe('loadText', () => {
  it('asks for the start of the file and reports when there is more', async () => {
    const fetch = vi.fn(async () => new Response('abcd', { status: 206, headers: { 'Content-Range': 'bytes 0-3/10' } }));
    vi.stubGlobal('fetch', fetch);
    expect(await loadText('/content', 4)).toEqual({ text: 'abcd', truncated: true });
    expect(fetch).toHaveBeenCalledWith('/content', expect.objectContaining({ headers: { Range: 'bytes=0-3' } }));
  });

  it('cuts a complete response and reports failures', async () => {
    vi.stubGlobal('fetch', async () => new Response('abcdef'));
    expect(await loadText('blob:x', 4)).toEqual({ text: 'abcd', truncated: true });
    expect(await loadText('blob:x', 6)).toEqual({ text: 'abcdef', truncated: false });
    vi.stubGlobal('fetch', async () => new Response('', { status: 404 }));
    await expect(loadText('/content', 4)).rejects.toThrow('404');
  });
});
