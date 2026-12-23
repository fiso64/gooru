import { expect, test } from '@playwright/test';

test('a large tags page adds tiles as it is scrolled and filters all tags', async ({ page }) => {
  const tags = Array.from({ length: 5000 }, (_, index) => ({ name: `tag${index}`, value: `tag${index}`, namespace: '', count: 5000 - index }));
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/auth/me')) {
      return route.fulfill(json({
        user: { id: 'usr_test', username: 'mac', role: 'admin' },
        capabilities: { upload: true, tag: true, delete: true, admin: true },
        csrf_token: 'csrf-one'
      }));
    }
    if (path.endsWith('/tags')) return route.fulfill(json({ tags, total: tags.length, library_count: 5000 }));
    if (path.endsWith('/files')) return route.fulfill(json({ files: [], total_count: 0, library_count: 0, facets: { kind: [] } }));
    if (path.endsWith('/settings')) return route.fulfill(json({ settings: [] }));
    return route.fulfill(json({ items: [] }));
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Tags 5,000' }).click();
  await expect(page.getByRole('heading', { name: '5,000 tags across 5,000 files' })).toBeVisible();

  const tiles = page.locator('.tagscloud-item:not(.skeleton)');
  await expect(page.getByText('5,000 tags', { exact: true })).toBeVisible();
  const before = await tiles.count();
  expect(before).toBeLessThan(3000);
  await tiles.last().scrollIntoViewIfNeeded();
  await expect.poll(() => tiles.count()).toBeGreaterThan(before);

  await page.getByLabel('Filter tags').fill('tag4999');
  await expect(tiles).toHaveCount(1);
  await expect(tiles).toContainText('tag4999');
});
