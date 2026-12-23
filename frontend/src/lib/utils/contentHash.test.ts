import { describe, expect, it } from 'vitest';
import { hashContent } from './contentHash';

// Hashes computed by internal/hashing/hashes for the same bytes.
const expected: Array<[size: number, partial: string, full: string]> = [
  [0, 'af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262', 'af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262'],
  [1000, '0d8e740acd680fa5af106d80b1766b40466747aa9f3e17a739cd64d5c7e37a65', '0d8e740acd680fa5af106d80b1766b40466747aa9f3e17a739cd64d5c7e37a65'],
  [655359, '396210d5d65ec1c91127efa0669c5c53c52ee1f5e2941e8ad2241ff9dbbffaf0', '396210d5d65ec1c91127efa0669c5c53c52ee1f5e2941e8ad2241ff9dbbffaf0'],
  [655360, '22f5bf2b557ccafdef56088eda808b3f3482e5c190cafe55f3c8df1a53403eff', '3ed3f8930aa7102287f5ec4931be2070cf3c90e7442903323b470906528be5c0'],
  [1000003, '28eee93d603d8ecaaac9adf2d77aaefd1f37f3c8d6963d580f4c782b326d12a4', '892a72d9aa16b71fca06fb50f36e54bd1d46ff59f8434a078f6c802a3c1dc82a']
];

describe('hashContent', () => {
  it.each(expected)('gives the hash of the server for %i bytes', async (size, partial, full) => {
    const content = new Blob([Uint8Array.from({ length: size }, (_, index) => (index * 31 + Math.floor(index / 251)) % 256)]);
    expect(await hashContent(content, 'partial')).toBe(partial);
    expect(await hashContent(content, 'full')).toBe(full);
  });
});
