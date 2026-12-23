import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'tester', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-test'
};

async function openUpload(page: Page, knownSize: number) {
  const tagChanges: Array<{ method: string; body: unknown }> = [];
  const uploads: string[] = [];
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], files: [], tags: [], settings: [], total_count: 0 })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({})));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill(json({ items: [{ id: 'default', name: 'Default' }] })));
  await page.route('**/api/v1/upload-matches', (route) => {
    const { sizes = [], hashes = [] } = route.request().postDataJSON() as { sizes?: number[]; hashes?: string[] };
    return route.fulfill(json({
      hashing_strategy: 'partial',
      sizes: sizes.filter((size) => size === knownSize),
      files: hashes.map((hash) => ({ content_id: hash, id: 'file-known', tags: ['artist:someone', 'cat'] }))
    }));
  });
  await page.route('**/api/v1/files/tags', (route) => {
    tagChanges.push({ method: route.request().method(), body: route.request().postDataJSON() });
    return route.fulfill(json({ affected_count: 1, files: [] }));
  });
  await page.route('**/api/v1/uploads', (route) => {
    if (route.request().headers()['x-gooru-upload-reserve']) return route.fulfill(json({ id: 'operation-1', status: 'pending' }, 202));
    uploads.push(route.request().postData() ?? '');
    return route.fulfill(json({ affected_count: 1, files: [{ id: 'file-new', name: 'new.jpg', size: 9, target_id: 'default', status: 'imported' }] }));
  });
  await page.goto('/upload');
  return { tagChanges, uploads };
}

test('staged files the library has show its tags and are not uploaded again', async ({ page }) => {
  const { tagChanges, uploads } = await openUpload(page, 5);
  await page.locator('input[type="file"]').setInputFiles([
    { name: 'known.jpg', mimeType: 'image/jpeg', buffer: Buffer.from('known') },
    { name: 'new.jpg', mimeType: 'image/jpeg', buffer: Buffer.from('brand new') }
  ]);

  const known = page.getByTestId('upload-row-0');
  await expect(known.getByRole('link', { name: 'Already in library' })).toHaveAttribute('href', '/?file=file-known');
  await expect(page.getByTestId('upload-row-1').getByText('Already in library')).toHaveCount(0);
  await known.getByRole('button', { name: 'Remove cat from known.jpg' }).click();
  await known.getByRole('combobox').or(known.getByRole('textbox')).first().fill('dog');
  await page.keyboard.press('Enter');

  await page.getByRole('button', { name: 'Upload 2 files' }).click();
  await expect.poll(() => tagChanges).toEqual([
    { method: 'POST', body: { file_ids: ['file-known'], tags: ['dog'], verbose: false } },
    { method: 'DELETE', body: { file_ids: ['file-known'], tags: ['cat'], verbose: false } }
  ]);
  await expect.poll(() => uploads.length).toBe(1);
  expect(uploads[0]).not.toContain('known.jpg');
  await expect(page.getByText('1 duplicate existing / 1 imported')).toBeVisible();
});

test('removes all duplicates from the staged files at once', async ({ page }) => {
  await openUpload(page, 5);
  await page.locator('input[type="file"]').setInputFiles([
    { name: 'known.jpg', mimeType: 'image/jpeg', buffer: Buffer.from('known') },
    { name: 'new.jpg', mimeType: 'image/jpeg', buffer: Buffer.from('brand new') }
  ]);
  await page.getByRole('button', { name: 'Remove 1 duplicate' }).click();
  await expect(page.getByTestId('staged-upload-list').getByText('new.jpg')).toBeVisible();
  await expect(page.getByTestId('staged-upload-list').getByText('known.jpg')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /^Remove \d+ dup/ })).toHaveCount(0);
});
