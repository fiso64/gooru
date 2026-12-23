import { describe, expect, it } from 'vitest';
import { fillCustomLink } from './externalLinks';

const file = { name: 'great wave.v2.jpg', tags: ['japan', 'artist:hokusai', 'artist:other', 'source:a:b&c'] };

describe('custom links', () => {
  it('fills in details of the file', () => {
    expect(fillCustomLink('https://a.test/{tag:artist}?q={name}&t={tag:source}', file)).toBe('https://a.test/hokusai?q=great%20wave.v2&t=a%3Ab%26c');
    expect(fillCustomLink('https://a.test/?q={tags}', { ...file, tags: ['a', 'b'] })).toBe('https://a.test/?q=a%20b');
    expect(fillCustomLink('https://a.test/', file)).toBe('https://a.test/');
  });

  it('gives no link when a detail is missing', () => {
    expect(fillCustomLink('https://a.test/{tag:series}', file)).toBeNull();
    expect(fillCustomLink('https://a.test/{tags}', { ...file, tags: [] })).toBeNull();
  });
});
