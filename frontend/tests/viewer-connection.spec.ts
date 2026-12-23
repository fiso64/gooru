import { mockFileAround } from './helpers/mockFileAround';
import { expect, test, type Page } from '@playwright/test';

const svg = (color: string, width: number, height: number) => `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><rect width="${width}" height="${height}" fill="${color}"/></svg>`;

async function openLibrary(page: Page, kind: 'photo' | 'video' = 'photo') {
  const state = { online: true };
  // Stored on its side, as phones do.
  const files = ['a', 'b'].map((id) => ({
    id, content_id: `hash-${id}`, name: `${id}.${kind === 'video' ? 'mp4' : 'jpg'}`, safe_display_path: `library/${id}`, size: 4096,
    added_at: '2026-05-20T00:00:00Z', modified_time: '2026-05-20T00:00:00Z', media_type: kind === 'video' ? 'video/mp4' : 'image/jpeg', media_kind: kind,
    viewer_support: 'supported', metadata: kind === 'video' ? { video_width: 1200, video_height: 600 } : { image_width: 1200, image_height: 600 }, tags: [],
    media_urls: Object.fromEntries(['thumbnail', 'preview', 'content', 'download'].map((kind) => [kind, `/api/v1/files/${id}/${kind}`]))
  }));
  const session = { user: { id: 'u', username: 'mac', role: 'admin' }, capabilities: { upload: true, tag: true, delete: true, admin: true }, csrf_token: 'x' };
  await page.route('**/api/v1/ui-config', (route) => route.fulfill({ json: { load_full_media_by_default: true, capabilities: ['preview_images'] } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: session }));
  await page.route('**/api/v1/saved-searches', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill({ json: { tags: [] } }));
  await mockFileAround(page, () => files);
  await page.route('**/api/v1/files?**', (route) => route.fulfill({ json: { files, total_count: files.length, library_count: files.length, facets: { kind: [] } } }));
  await page.route('**/api/v1/files/*/thumbnail*', (route) => route.fulfill({ contentType: 'image/svg+xml', body: svg('#00aa33', 100, 200) }));
  await page.route('**/api/v1/files/*/content', (route) => state.online ? route.fulfill({ contentType: 'image/svg+xml', body: svg('#0055ff', 600, 1200) }) : route.abort('internetdisconnected'));
  await page.goto('/');
  await expect.poll(() => page.locator('.thumb-open img').first().evaluate((node) => (node as HTMLImageElement).naturalWidth)).toBe(100);
  return state;
}

test('without a connection the thumbnail stays, and the file loads once there is one', async ({ page }) => {
  const state = await openLibrary(page);
  state.online = false;
  await page.getByRole('button', { name: 'Preview a.jpg' }).click();

  const notice = page.getByRole('alert').filter({ hasText: 'No connection to the server' });
  await expect(notice).toBeVisible();
  await expect(page.getByText('It may be missing from disk')).toHaveCount(0);
  const still = page.locator('.viewer-image-freeze');
  await expect(still).toBeVisible();
  await expect(still).toHaveAttribute('data-shows', 'placeholder');
  const before = (await still.boundingBox())!;
  expect(before.height / before.width).toBeCloseTo(2, 1);

  state.online = true;
  await notice.getByRole('button', { name: 'Try now' }).click();
  await expect(still).toBeHidden();
  await expect(notice).toHaveCount(0);
  // The file takes exactly the place of its thumbnail.
  const after = (await page.locator('.viewer-visual-media').boundingBox())!;
  for (const side of ['x', 'y', 'width', 'height'] as const) expect(Math.abs(after[side] - before[side])).toBeLessThan(1);
});

test('the viewer tries again by itself', async ({ page }) => {
  const state = await openLibrary(page);
  state.online = false;
  await page.getByRole('button', { name: 'Preview a.jpg' }).click();
  await expect(page.getByText('No connection to the server')).toBeVisible();
  state.online = true;
  await expect(page.locator('.viewer-image-freeze')).toBeHidden({ timeout: 6000 });
  await expect(page.getByText('No connection to the server')).toHaveCount(0);
});

test('the still of a video, which is from later in it, shows only when the video takes long', async ({ page }) => {
  await openLibrary(page, 'video');
  await page.route('**/api/v1/files/*/preview*', (route) => route.fulfill({ status: 404, body: '' }));
  // The video never arrives.
  await page.route('**/api/v1/files/*/content', () => undefined);
  await page.evaluate(() => {
    const times = window as unknown as { opened: number; still: number };
    addEventListener('click', () => {
      times.opened = performance.now();
      const watch = () => {
        if (document.querySelector('.viewer-image-freeze.visible')) times.still = performance.now();
        else requestAnimationFrame(watch);
      };
      watch();
    }, { capture: true, once: true });
  });
  await page.getByRole('button', { name: 'Preview a.mp4' }).click();
  await expect(page.locator('.viewer-image-freeze')).toHaveAttribute('data-shows', 'placeholder');
  await expect(page.locator('.viewer-image-freeze')).toBeVisible();
  const waited = await page.evaluate(() => {
    const times = window as unknown as { opened: number; still: number };
    return times.still - times.opened;
  });
  expect(waited).toBeGreaterThan(200);
});
