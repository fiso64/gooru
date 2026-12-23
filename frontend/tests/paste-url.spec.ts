import { expect, test, type Page } from '@playwright/test';
import { mockUploadMatches } from './helpers/mockUploadMatches';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};
const picture = '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64"><rect width="96" height="64" fill="teal"/></svg>';

async function openApp(page: Page, path = '/') {
  const downloads: string[] = [];
  const released: string[] = [];
  const uploads: string[] = [];
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], files: [], tags: [], settings: [], total_count: 0 })));
  await mockUploadMatches(page);
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({})));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill(json({ items: [{ id: 'default', name: 'Default', added_at_strategy: 'queue', default_tags: [] }] })));
  await page.route('**/api/v1/url-imports/*/content', (route) => route.fulfill({ contentType: 'image/svg+xml', body: picture }));
  await page.route('**/api/v1/url-imports', (route) => {
    const body = route.request().postDataJSON();
    if (route.request().method() === 'DELETE') {
      released.push(...body.ids);
      return route.fulfill({ status: 204 });
    }
    const name = new URL(body.url).pathname.slice(1);
    downloads.push(name);
    if (name === 'page' && downloads.filter((item) => item === name).length === 1) {
      return route.fulfill(json({ error: { code: 'not_media', message: 'the link does not lead to an image' } }, 422));
    }
    return route.fulfill({ contentType: 'application/x-ndjson', body: `${JSON.stringify({ name, total: 2048 })}\n${JSON.stringify({ file: { id: `id-${name}`, name, size: 2048, type: 'image/png', tags: name === '12' ? ['artist:some_one', 'car'] : name === '40' ? Array.from({ length: 40 }, (_, index) => `some_tag_${index}`) : undefined } })}\n` });
  });
  await page.route('**/api/v1/uploads', (route) => {
    if (route.request().headers()['x-gooru-upload-reserve']) return route.fulfill(json({ id: 'operation-1', status: 'pending' }, 202));
    uploads.push(route.request().postDataBuffer()?.toString() ?? '');
    return route.fulfill(json({ affected_count: 1, files: [{ id: 'file-one', name: 'one.png', size: 2048, target_id: 'default', status: 'imported' }] }));
  });
  await page.goto(path);
  await expect(page.locator('.app-shell, .main').first()).toBeVisible();
  return { downloads, released, uploads };
}

function paste(page: Page, text: string) {
  return page.evaluate((value) => {
    const clipboardData = new DataTransfer();
    clipboardData.setData('text/plain', value);
    const event = new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true });
    (document.activeElement ?? document.body).dispatchEvent(event);
    return event.defaultPrevented;
  }, text);
}

test('links pasted anywhere are downloaded, can be viewed, and are uploaded by reference', async ({ page }) => {
  const { downloads, released, uploads } = await openApp(page);
  expect(await paste(page, 'just text')).toBe(false);
  await page.getByLabel('Search library').focus();
  expect(await paste(page, 'https://a.test/one.png')).toBe(false);
  await page.getByLabel('Search library').blur();

  expect(await paste(page, 'https://a.test/one.png\nhttps://a.test/two.png')).toBe(true);
  await expect(page).toHaveURL(/\/upload/);
  const rows = page.getByTestId('staged-upload-list').locator('.upload-row');
  await expect(rows).toHaveCount(2);
  expect(downloads).toEqual(['one.png', 'two.png']);
  await expect(page.getByText('Staged · 2 files · 4.0 KB')).toBeVisible();
  // Previews load once their row is near the visible part of the page.
  await rows.first().scrollIntoViewIfNeeded();
  await expect.poll(() => rows.first().locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(96);

  await page.getByRole('button', { name: 'Preview one.png' }).click();
  await expect(page.getByRole('dialog', { name: 'one.png' }).locator('img').first()).toHaveAttribute('src', /url-imports\/id-one\.png\/content/);
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: 'Remove two.png from staging' }).click();
  await expect.poll(() => released).toEqual(['id-two.png']);

  await page.getByRole('button', { name: 'Upload 1 file' }).click();
  await expect.poll(() => uploads.length).toBe(1);
  expect(uploads[0]).toContain('application/vnd.gooru.url-import');
  expect(uploads[0]).toContain('id-one.png');
  await expect.poll(() => released).toEqual(['id-two.png', 'id-one.png']);
  await expect(page.getByTestId('upload-queue-list').locator('img')).toHaveAttribute('src', '/api/v1/files/file-one/thumbnail');
});

test('the Paste URL dialog checks links, and failed downloads can be retried', async ({ page }) => {
  await openApp(page, '/upload');
  await page.getByRole('button', { name: 'Paste URL' }).click();
  const dialog = page.getByRole('dialog', { name: 'Paste URLs' });
  await dialog.getByLabel('Links').fill('a.test/page');
  await dialog.getByRole('button', { name: 'Download' }).click();
  await expect(dialog).toContainText('Not a web link: a.test/page');
  await dialog.getByLabel('Links').fill('https://a.test/page');
  await dialog.getByLabel('Links').press('Control+Enter');
  await expect(dialog).toHaveCount(0);
  const downloads = page.getByRole('region', { name: 'Downloads' });
  await expect(downloads).toContainText('the link does not lead to an image');
  await downloads.getByRole('button', { name: 'Retry' }).click();
  await expect(downloads).toHaveCount(0);
  await expect(page.getByTestId('staged-upload-list').locator('.upload-row')).toHaveCount(1);
});

test('leaving the page releases downloads', async ({ page }) => {
  const { released } = await openApp(page, '/upload');
  await paste(page, 'https://a.test/one.png');
  await expect(page.getByTestId('staged-upload-list')).toBeVisible();
  // A request sent while the page really closes is not always seen by the mock.
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: false })));
  await expect.poll(() => released).toEqual(['id-one.png']);
});

test('a link to a post brings its tags, which can be changed before the upload', async ({ page }) => {
  const { uploads } = await openApp(page, '/upload');
  expect(await paste(page, 'https://danbooru.test/12')).toBe(true);
  const row = page.locator('.upload-row').filter({ hasText: 'artist:some_one' });
  await expect(row).toContainText('car');
  await page.getByRole('button', { name: 'Upload 1 file' }).click();
  await expect.poll(() => uploads.length).toBe(1);
  expect(uploads[0]).toContain('artist:some_one');
});

test('many tags take three lines until they are expanded', async ({ page }) => {
  await openApp(page, '/upload');
  await paste(page, 'https://danbooru.test/40');
  const tags = page.getByLabel('Tags for 40', { exact: true });
  const height = () => tags.evaluate((element) => element.getBoundingClientRect().height);
  const shown = () => tags.locator('.g-tag:visible').count();
  const more = tags.getByRole('button', { name: /more tags of/ });
  await expect(more).toBeVisible();
  const collapsed = await height();
  expect(collapsed).toBeLessThan(90);
  const count = await shown();
  expect(count).toBeGreaterThan(5);
  await expect(more).toHaveText(`+${40 - count} more`);

  // What was imported last is not special: the button comes right before the input.
  await expect(tags.locator('.g-tag:visible').last()).toContainText(`some_tag_${count - 1}`);
  const input = tags.getByLabel('Add tag to 40');
  await input.press('Backspace');
  await expect.poll(shown).toBe(40);
  await tags.getByRole('button', { name: /fewer tags of/ }).click();

  // Tags added by hand stay in view, next to where they were typed.
  for (const tag of ['fresh', 'newer']) {
    await input.fill(tag);
    await input.press('Enter');
    await expect(tags.locator('.g-tag:visible').last()).toContainText(tag);
  }
  await expect(tags.locator('.g-tag:visible').filter({ hasText: 'fresh' })).toHaveCount(1);
  expect(await height()).toBe(collapsed);
  await input.press('Backspace');
  await expect(tags.locator('.g-tag:visible').last()).toContainText('fresh');

  await more.click();
  await expect.poll(shown).toBe(41);
  await tags.getByRole('button', { name: /fewer tags of/ }).click();
  await expect.poll(height).toBe(collapsed);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(shown).toBeLessThan(count);
  expect(await height()).toBeLessThan(90);
});
