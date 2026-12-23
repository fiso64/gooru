import { describe, expect, it } from 'vitest';
import { nameAfterReplacing } from './fileContent';

describe('nameAfterReplacing', () => {
  const file = { name: 'my.cat.jpg', media_type: 'image/jpeg' };
  it('takes over the extension of another type only', () => {
    expect(nameAfterReplacing(file, { name: 'x.PNG', type: 'image/png' })).toBe('my.cat.png');
    expect(nameAfterReplacing(file, { name: 'x.jpeg', type: 'image/jpeg' })).toBe('my.cat.jpg');
    expect(nameAfterReplacing(file, { name: 'x', type: '' })).toBe('my.cat.jpg');
    expect(nameAfterReplacing({ name: 'README', media_type: 'application/octet-stream' }, { name: 'a.md', type: 'text/markdown' })).toBe('README.md');
  });
});
