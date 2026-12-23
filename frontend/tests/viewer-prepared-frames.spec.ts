import { deflateSync } from 'node:zlib';
import { mockFileAround } from './helpers/mockFileAround';
import { expect, test, type Page } from '@playwright/test';

const colors = { a: [255, 40, 0], b: [0, 170, 60], c: [100, 60, 255] } as const;
type ID = keyof typeof colors;

function crc(data: Buffer) {
  let value = ~0;
  for (const byte of data) {
    value ^= byte;
    for (let bit = 0; bit < 8; bit++) value = (value >>> 1) ^ (value & 1 ? 0xedb88320 : 0);
  }
  return ~value >>> 0;
}

function png(width: number, height: number, color: readonly number[]) {
  const chunk = (type: string, body: Buffer) => {
    const head = Buffer.alloc(4);
    head.writeUInt32BE(body.length);
    const data = Buffer.concat([Buffer.from(type), body]);
    const tail = Buffer.alloc(4);
    tail.writeUInt32BE(crc(data));
    return Buffer.concat([head, data, tail]);
  };
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header.set([8, 2, 0, 0, 0], 8);
  const row = Buffer.concat([Buffer.from([0]), Buffer.concat(Array.from({ length: width }, () => Buffer.from(color)))]);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', header), chunk('IDAT', deflateSync(Buffer.concat(Array.from({ length: height }, () => row)))), chunk('IEND', Buffer.alloc(0))]);
}

async function openLibrary(page: Page) {
  const files = (Object.keys(colors) as ID[]).map((id) => ({
    id, content_id: `hash-${id}`, name: `${id}.png`, safe_display_path: `library/${id}.png`, size: 4096,
    added_at: '2026-05-20T00:00:00Z', modified_time: '2026-05-20T00:00:00Z', media_type: 'image/png', media_kind: 'photo',
    viewer_support: 'supported', metadata: { image_width: 600, image_height: 400 }, tags: [],
    media_urls: Object.fromEntries(['thumbnail', 'preview', 'content', 'download'].map((kind) => [kind, `/api/v1/files/${id}/${kind}`]))
  }));
  const downloads: string[] = [];
  const open = new Map<string, () => void>();
  const gates = new Map((['b', 'c'] as const).map((id) => [id as string, new Promise<void>((resolve) => open.set(id, resolve))]));
  const session = { user: { id: 'u', username: 'mac', role: 'admin' }, capabilities: { upload: true, tag: true, delete: true, admin: true }, csrf_token: 'x' };
  await page.route('**/api/v1/ui-config', (route) => route.fulfill({ json: { load_full_media_by_default: true, capabilities: ['preview_images'] } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: session }));
  await page.route('**/api/v1/saved-searches', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill({ json: { tags: [] } }));
  await mockFileAround(page, () => files);
  await page.route('**/api/v1/files?**', (route) => route.fulfill({ json: { files, total_count: files.length, library_count: files.length, facets: { kind: [] } } }));
  await page.route('**/api/v1/files/*/thumbnail*', (route) => {
    const id = route.request().url().match(/files\/([^/]+)/)![1] as ID;
    return route.fulfill({ contentType: 'image/png', body: png(60, 40, colors[id]) });
  });
  await page.route('**/api/v1/files/*/content', async (route) => {
    const id = route.request().url().match(/files\/([^/]+)/)![1] as ID;
    downloads.push(id);
    await gates.get(id);
    // Protected libraries allow no caching at all.
    await route.fulfill({ contentType: 'image/png', headers: { 'Cache-Control': 'private, no-store' }, body: png(600, 400, colors[id]) }).catch(() => undefined);
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Preview a.png' }).click();
  await expect.poll(() => page.locator('.viewer-visual-media').evaluate((node) => (node as HTMLImageElement).naturalWidth)).toBe(600);
  return { downloads, release: (id: 'b' | 'c') => open.get(id)!() };
}

const middle = (page: Page) => page.locator('.viewer-image-freeze').evaluate((node) => {
  const canvas = node as HTMLCanvasElement;
  return Array.from(canvas.getContext('2d')!.getImageData(canvas.width / 2, canvas.height / 2, 1, 1).data.slice(0, 3));
});

test('a file that is still loading shows its own thumbnail, and downloads once', async ({ page }) => {
  const app = await openLibrary(page);
  const frame = page.locator('.viewer-image-freeze');
  const image = page.locator('.viewer-visual-media');
  await expect.poll(() => app.downloads.includes('b')).toBe(true);

  await page.keyboard.press('ArrowRight');
  await expect(frame).toHaveAttribute('data-shows', 'placeholder');
  await expect(frame).toBeVisible();
  expect(await middle(page)).toEqual([...colors.b]);
  await expect(image).toHaveCSS('visibility', 'hidden');

  app.release('b');
  await expect(frame).toBeHidden();
  await expect(image).toHaveAttribute('data-source', '/api/v1/files/b/content');
  expect(await image.evaluate((node) => (node as HTMLImageElement).naturalWidth)).toBe(600);
  expect(app.downloads.filter((id) => id === 'b')).toHaveLength(1);
});

test('a file that was prepared shows at once in full quality', async ({ page }) => {
  const app = await openLibrary(page);
  app.release('b');
  // The file after the next one is only asked for once the next one is ready.
  await expect.poll(() => app.downloads.includes('c')).toBe(true);
  await page.evaluate(() => {
    const seen: string[] = [];
    (window as Window & { __seen?: string[] }).__seen = seen;
    const canvas = document.querySelector<HTMLCanvasElement>('.viewer-image-freeze')!;
    new MutationObserver(() => { if (canvas.classList.contains('visible')) seen.push(canvas.dataset.shows ?? ''); }).observe(canvas, { attributes: true });
  });
  await page.keyboard.press('ArrowRight');
  await expect(page.getByRole('dialog', { name: 'b.png' })).toBeVisible();
  await expect(page.locator('.viewer-image-freeze')).toBeHidden();
  const seen = await page.evaluate(() => (window as Window & { __seen?: string[] }).__seen!);
  expect(new Set(seen)).toEqual(new Set(['requested']));
  expect(app.downloads.filter((id) => id === 'b')).toHaveLength(1);
});

test('going back does not download a file again', async ({ page }) => {
  const app = await openLibrary(page);
  app.release('b');
  app.release('c');
  const shows = (id: string) => expect(page.locator('.viewer-visual-media')).toHaveAttribute('data-source', `/api/v1/files/${id}/content`);
  for (const id of ['b', 'c']) {
    await page.keyboard.press('ArrowRight');
    await shows(id);
  }
  for (const id of ['b', 'a']) {
    await page.keyboard.press('ArrowLeft');
    await shows(id);
  }
  await expect(page.locator('.viewer-image-freeze')).toBeHidden();
  expect([...app.downloads].sort()).toEqual(['a', 'b', 'c']);
});
