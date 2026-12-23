import { describe, expect, it } from 'vitest';
import { groupTags, tagWithoutNamespace } from './format';

describe('groupTags', () => {
  it('keeps namespaced groups ahead of non-namespaced tags regardless of insertion order', () => {
    expect(groupTags(['key1:value1', 'tag', 'key2:value2'])).toEqual([
      { namespace: 'key1', tags: ['key1:value1'] },
      { namespace: 'key2', tags: ['key2:value2'] },
      { namespace: '', tags: ['tag'] }
    ]);
  });

  it('keeps a single non-namespaced group when no namespaces exist', () => {
    expect(groupTags(['one', 'two'])).toEqual([
      { namespace: '', tags: ['one', 'two'] }
    ]);
  });
});

describe('tags below a namespace header', () => {
  it('drops only that namespace', () => {
    expect(tagWithoutNamespace('artist:hokusai', 'artist')).toBe('hokusai');
    expect(tagWithoutNamespace('copyright:speed:_underground', 'copyright')).toBe('speed:_underground');
    expect(tagWithoutNamespace('japan', '')).toBe('japan');
    expect(tagWithoutNamespace('artist:', 'artist')).toBe('artist:');
  });
});
