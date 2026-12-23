import { hashContent, type HashingStrategy } from './contentHash';

self.onmessage = async (event: MessageEvent<{ file: Blob; strategy: HashingStrategy }>) => {
  try {
    self.postMessage(await hashContent(event.data.file, event.data.strategy));
  } catch {
    // The file is gone or cannot be read; the upload will say so.
    self.postMessage('');
  }
};
