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
  media_kind: 'photo', viewer_support: 'supported', metadata: { image_width: 800, image_height: 600 }, tags: [], can_delete: true,
  media_urls: Object.fromEntries(['thumbnail', 'preview', 'content', 'download'].map((type) =>
    [type, '/api/v1/files/' + id + '/' + type]))
}));

async function mockApp(page: Page, immersive: boolean, fullscreen = true, background = 'blur_more', second: object = {}) {
  const items = [files[0], { ...files[1], ...second }];
  await page.route('**/api/v1/ui-config', (route) =>
    route.fulfill({ json: { immersive_viewer: immersive, immersive_fullscreen: fullscreen, immersive_background: background } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: session }));
  await page.route('**/api/v1/saved-searches', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill({ json: { tags: [] } }));
  await page.route('**/api/v1/search/suggestions?**', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/files?**', (route) => route.fulfill({
    json: { files: items, total_count: 2, library_count: 2, facets: { kind: [] } }
  }));
  await page.route(/\/api\/v1\/files\/(one|two)\/(thumbnail|preview|content)(\?.*)?$/, (route) =>
    route.fulfill({ contentType: 'image/svg+xml', body: `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64"><rect width="96" height="64" fill="${route.request().url().includes('/two/') ? 'blue' : 'red'}"/></svg>` }));
  await mockFileAround(page, () => items);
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

for (const background of ['extend', 'blur']) {
  test(`the ${background} background follows the picture, also in fullscreen`, async ({ page }) => {
    await mockApp(page, true, true, background);
    await expect(page.locator('.lightbox.extended > .viewer-backdrop')).toHaveCount(1);
    await expect(page.locator('.viewer-extension.shown')).toHaveCount(1);
    await page.keyboard.press('f');
    await expect(page.locator('.viewer-stage:fullscreen .viewer-extension.shown')).toHaveCount(1);
    await page.keyboard.press('f');
    await expect(page.locator('.viewer-stage .viewer-extension')).toHaveCount(0);
    await expect(page.locator('.viewer-extension.shown')).toHaveCount(1);
  });
}

test('the heavily blurred background does not follow the picture', async ({ page }) => {
  await mockApp(page, true);
  await expect(page.locator('.viewer-backdrop')).toHaveCount(1);
  await expect(page.locator('.viewer-extension')).toHaveCount(0);
});

for (const background of ['extend', 'blur']) {
  test(`the ${background} background changes in the same frame as the picture`, async ({ page }) => {
    await page.addInitScript(() => {
      // Lets the test read the canvas after it was drawn.
      const getContext = HTMLCanvasElement.prototype.getContext as (...args: unknown[]) => unknown;
      HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, type: string, options?: object) {
        return getContext.call(this, type, type === 'webgl2' ? { ...options, preserveDrawingBuffer: true } : options);
      } as typeof HTMLCanvasElement.prototype.getContext;
    });
    await mockApp(page, true, true, background);
    await expect(page.locator('.viewer-extension.shown')).toHaveCount(1);
    const seen = await page.evaluate(async () => {
      const probe = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d', { willReadFrequently: true })!;
      const color = (source: HTMLCanvasElement | HTMLImageElement, x: number, y: number) => {
        probe.clearRect(0, 0, 1, 1);
        probe.drawImage(source, x, y, 1, 1, 0, 0, 1, 1);
        const [red, , blue] = probe.getImageData(0, 0, 1, 1).data;
        return red > blue ? 'red' : 'blue';
      };
      const pairs = new Set<string>();
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
      for (let end = performance.now() + 1500; performance.now() < end;) {
        await new Promise(requestAnimationFrame);
        // After the other callbacks of this frame, which may still change the page.
        await new Promise<void>((resolve) => { const channel = new MessageChannel(); channel.port1.onmessage = () => resolve(); channel.port2.postMessage(0); });
        const held = document.querySelector<HTMLCanvasElement>('.viewer-image-freeze.visible');
        const picture = held ?? document.querySelector<HTMLImageElement>('img.viewer-visual-media')!;
        const extension = document.querySelector<HTMLCanvasElement>('.viewer-extension')!;
        const box = picture.getBoundingClientRect();
        pairs.add(`${color(picture, 5, 5)} in ${color(extension, box.x - 8, box.y + box.height / 2)}`);
      }
      return [...pairs];
    });
    expect(seen).toContain('blue in blue');
    expect(seen).not.toContain('blue in red');
    expect(seen).not.toContain('red in blue');
  });
}

for (const [name, second] of Object.entries({
  video: { media_kind: 'video', media_type: 'video/mp4' },
  'animated GIF': { media_kind: 'gif', media_type: 'image/gif' }
})) {
  test(`${name}: gets the blurred background, and the picture after it is extended again`, async ({ page }) => {
    await mockApp(page, true, true, 'extend', second);
    await expect(page.locator('.lightbox.extended .viewer-extension.shown')).toHaveCount(1);
    await page.keyboard.press('ArrowRight');
    await expect(page.locator('.viewer-extension.shown')).toHaveCount(0);
    await expect(page.locator('.lightbox.immersive:not(.extended) > .viewer-backdrop')).toHaveCount(1);
    await page.keyboard.press('ArrowLeft');
    await expect(page.locator('.lightbox.extended .viewer-extension.shown')).toHaveCount(1);
  });
}

test('the extended background comes back after the graphics driver restarts', async ({ page }) => {
  await mockApp(page, true, true, 'extend');
  await expect(page.locator('.viewer-extension.shown')).toHaveCount(1);
  await page.evaluate(() => {
    const canvas = document.querySelector<HTMLCanvasElement>('.viewer-extension')!;
    const context = canvas.getContext('webgl2')!.getExtension('WEBGL_lose_context')!;
    canvas.addEventListener('webglcontextlost', () => setTimeout(() => context.restoreContext(), 300));
    context.loseContext();
  });
  await expect(page.locator('.viewer-extension.shown')).toHaveCount(0);
  await expect(page.locator('.viewer-extension.shown')).toHaveCount(1);
});

test('i goes through the immersive backgrounds and keeps the last one', async ({ page }) => {
  await mockApp(page, false);
  const immersive = page.locator('.lightbox.immersive');
  // The message disappears by itself, on a slow computer before it can be looked for.
  await page.evaluate(() => {
    new MutationObserver(() => {
      const text = document.querySelector('.viewer-mode-feedback')?.textContent;
      if (text) document.body.dataset.lastFeedback = text;
    }).observe(document.body, { childList: true, characterData: true, subtree: true });
  });
  const body = page.locator('body');
  for (const [name, extensions] of [['Extend', 1], ['Blur', 1], ['Blur more', 0]] as const) {
    await page.keyboard.press('i');
    await expect(body).toHaveAttribute('data-last-feedback', `Immersive: ${name}`);
    await expect(immersive).toHaveCount(1);
    await expect(page.locator('.viewer-extension.shown')).toHaveCount(extensions);
  }
  await page.keyboard.press('i');
  await expect(body).toHaveAttribute('data-last-feedback', 'Immersive: Off');
  await expect(immersive).toHaveCount(0);

  await page.keyboard.press('i');
  await expect(immersive).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'one.jpg' })).toHaveCount(0);
  await page.goto('/');
  await page.getByRole('button', { name: 'Preview one.jpg' }).click();
  await expect(page.locator('.lightbox.extended .viewer-extension.shown')).toHaveCount(1);
});

test('i turns the immersive background on in fullscreen that stays black', async ({ page }) => {
  await mockApp(page, true, false, 'extend');
  await page.keyboard.press('f');
  const stage = page.locator('.viewer-stage:fullscreen');
  await expect(stage).toHaveCSS('background-color', 'rgb(0, 0, 0)');
  await expect(stage.locator('.viewer-backdrop')).toHaveCount(0);
  await page.keyboard.press('i');
  await expect(stage.locator('.viewer-extension.shown')).toHaveCount(1);
});
