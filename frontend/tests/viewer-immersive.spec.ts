import { mockFileAround } from './helpers/mockFileAround';
import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

const files = ['one', 'two'].map((id) => ({
  id, content_id: 'hash-' + id, name: id + '.jpg', safe_display_path: 'library/' + id + '.jpg',
  size: 2048, modified_time: '2026-05-20T00:00:00Z', media_type: 'image/jpeg',
  media_kind: 'photo', metadata: { image_width: 800, image_height: 600 }, tags: [], can_delete: true,
  media_urls: Object.fromEntries(['thumbnail', 'preview', 'content', 'download'].map((type) =>
    [type, '/api/v1/files/' + id + '/' + type]))
}));

async function mockApp(page: Page, immersive: boolean, fullscreen = true) {
  await page.route('**/api/v1/ui-config', (route) =>
    route.fulfill({ json: { immersive_viewer: immersive, immersive_fullscreen: fullscreen } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: session }));
  await page.route('**/api/v1/saved-searches', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill({ json: { tags: [] } }));
  await page.route('**/api/v1/search/suggestions?**', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/files?**', (route) => route.fulfill({
    json: { files, total_count: 2, library_count: 2, facets: { kind: [] } }
  }));
  await page.route(/\/api\/v1\/files\/(one|two)\/(thumbnail|preview|content)(\?.*)?$/, (route) =>
    route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64"><rect width="96" height="64" fill="red"/></svg>' }));
  await mockFileAround(page, () => files);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Library' })).toBeVisible();
  await page.getByRole('button', { name: 'Preview one.jpg' }).click();
  await expect(page.getByRole('dialog', { name: 'one.jpg' })).toBeVisible();
}

test('immersive viewer fills the window with the blurred file, also in fullscreen', async ({ page }) => {
  await mockApp(page, true);
  // The color in the middle of the canvas on top.
  const color = (root: string) => page.evaluate((selector) => {
    const canvas = [...document.querySelectorAll<HTMLCanvasElement>(`${selector} > .viewer-backdrop canvas`)].find((candidate) => candidate.style.zIndex === '1');
    return canvas ? [...canvas.getContext('2d')!.getImageData(canvas.width / 2, canvas.height / 2, 1, 1).data] : [];
  }, root);
  await expect.poll(() => color('.lightbox')).toEqual([255, 0, 0, 255]);
  await expect(page.locator('.viewer-stage > .viewer-backdrop')).toHaveCount(0);

  await page.keyboard.press('f');
  await expect.poll(() => color('.viewer-stage:fullscreen')).toEqual([255, 0, 0, 255]);
  await page.keyboard.press('f');
  await expect(page.locator('.viewer-stage > .viewer-backdrop')).toHaveCount(0);

  // The gap around the panels does not close the viewer.
  await page.mouse.click(4, 400);
  await expect(page.getByRole('dialog', { name: 'one.jpg' })).toBeVisible();
});

test('the viewer has no blurred background unless it is turned on', async ({ page }) => {
  await mockApp(page, false);
  await expect(page.locator('.viewer-backdrop')).toHaveCount(0);
  await expect(page.locator('.lightbox.immersive')).toHaveCount(0);
});

test('the arrows stay above the picture that is held while another one loads', async ({ page }) => {
  await mockApp(page, true);
  const layer = (selector: string) => page.locator(selector).evaluate((element) => Number(getComputedStyle(element).zIndex));
  const held = await layer('.viewer-image-freeze');
  expect(await layer('.lightbox-nav-arrow.prev')).toBeGreaterThan(held);
  expect(await layer('.lightbox-nav-arrow.next')).toBeGreaterThan(held);
});

test('each arrow shows only while the pointer is close to its side', async ({ page }) => {
  await mockApp(page, false);
  const previous = page.locator('.lightbox-nav-arrow.prev');
  const next = page.locator('.lightbox-nav-arrow.next');
  const box = (await page.locator('.viewer-stage').boundingBox())!;
  const middle = box.x + box.width / 2;

  await page.mouse.move(middle, box.y + 100);
  await expect(previous).toHaveCSS('opacity', '0');
  await expect(next).toHaveCSS('opacity', '0');
  // Anywhere along the side, not only next to the arrow.
  await page.mouse.move(box.x + 40, box.y + 40);
  await expect(previous).toHaveCSS('opacity', '1');
  await expect(next).toHaveCSS('opacity', '0');
  await page.mouse.move(box.x + box.width - 40, box.y + box.height - 40);
  await expect(previous).toHaveCSS('opacity', '0');
  await expect(next).toHaveCSS('opacity', '1');
  // Out of the stage, over the information panel.
  await page.mouse.move(box.x - 60, box.y + 100);
  await expect(next).toHaveCSS('opacity', '0');
});

test('fullscreen can stay black while the viewer is immersive', async ({ page }) => {
  await mockApp(page, true, false);
  await expect(page.locator('.lightbox.immersive > .viewer-backdrop')).toHaveCount(1);
  await page.keyboard.press('f');
  const stage = page.locator('.viewer-stage:fullscreen');
  await expect(stage).toHaveCSS('background-color', 'rgb(0, 0, 0)');
  await expect(stage.locator('.viewer-backdrop')).toHaveCount(0);
  await expect(page.locator('.lightbox.immersive')).toHaveCount(0);
  await page.keyboard.press('f');
  await expect(page.locator('.lightbox.immersive > .viewer-backdrop')).toHaveCount(1);
});
