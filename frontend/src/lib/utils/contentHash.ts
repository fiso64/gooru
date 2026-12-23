import { blake3 } from '@noble/hashes/blake3.js';
import { bytesToHex } from '@noble/hashes/utils.js';

export type HashingStrategy = 'partial' | 'full';

// These must stay the same as in internal/hashing/hashes, or files the library
// has are not recognized.
const sampleCount = 10;
const sampleSize = 64 * 1024;
const readSize = 4 * 1024 * 1024;

/** The hash the library identifies a file by. */
export async function hashContent(file: Blob, strategy: HashingStrategy): Promise<string> {
  const { size } = file;
  const hash = blake3.create();
  if (strategy === 'partial' && size >= sampleCount * sampleSize) {
    hash.update(new TextEncoder().encode(`${size}:`));
    const last = size - sampleSize;
    const step = Math.floor(last / (sampleCount - 1));
    const samples = Array.from({ length: sampleCount }, (_, index) => {
      const start = index === sampleCount - 1 ? last : index * step;
      return file.slice(start, start + sampleSize).arrayBuffer();
    });
    for (const sample of await Promise.all(samples)) hash.update(new Uint8Array(sample));
  } else {
    for (let start = 0; start < size; start += readSize) {
      hash.update(new Uint8Array(await file.slice(start, start + readSize).arrayBuffer()));
    }
  }
  return bytesToHex(hash.digest());
}
