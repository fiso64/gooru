import { describe, expect, it } from 'vitest';
import { parseURLs, pastedURLs } from './pastedURLs';

describe('pasted links', () => {
  it('accepts text made only of web links', () => {
    expect(pastedURLs(' https://a.test/1.jpg\nhttp://b.test/2.png\r\nhttps://a.test/1.jpg')).toEqual(['https://a.test/1.jpg', 'http://b.test/2.png']);
  });

  it('leaves other text alone', () => {
    for (const text of ['', null, 'cat', 'see https://a.test/1.jpg', 'a.test/1.jpg', 'file:///a.jpg', 'javascript:alert(1)', 'https://']) {
      expect(pastedURLs(text)).toEqual([]);
    }
  });

  it('names what is not a link', () => {
    expect(parseURLs('https://a.test/1.jpg a.test/2.jpg')).toEqual({ urls: ['https://a.test/1.jpg'], invalid: ['a.test/2.jpg'] });
  });
});
