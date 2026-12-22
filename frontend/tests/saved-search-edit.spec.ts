import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

async function openApp(page: Page) {
  const items = [
    { id: 'one', name: 'Favorites', query: 'rating:5', sort: 'name', order: 'asc' },
    { id: 'two', name: 'Cats', query: 'cat', sort: 'added', order: 'desc' }
  ];
  const requests: Array<{ method: string; body: Record<string, string> }> = [];
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/upload-targets', (route) => route.fulfill(json({ items: [] })));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill(json({ tags: [] })));
  await page.route('**/api/v1/search/suggestions?**', (route) => route.fulfill(json({ items: [{ name: 'dog', count: 3 }], meta_tags: [] })));
  await page.route('**/api/v1/files?**', (route) => route.fulfill(json({ files: [], total_count: 0, library_count: 0, facets: { kind: [] } })));
  await page.route(/\/api\/v1\/saved-searches(\/\w+)?$/, async (route) => {
    const method = route.request().method();
    if (method === 'GET') return route.fulfill(json({ items }));
    const body = route.request().postDataJSON();
    requests.push({ method, body });
    if (method === 'POST') items.push({ id: 'three', ...body });
    else Object.assign(items.find((item) => route.request().url().endsWith(`/${item.id}`))!, body);
    return route.fulfill(json(items.at(-1)));
  });
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Favorites', exact: true })).toBeVisible();
  return requests;
}

async function edit(page: Page, name: string) {
  await page.getByRole('group', { name: `Saved search ${name}` }).hover();
  await page.getByRole('button', { name: `Edit ${name}` }).click();
  return page.getByRole('dialog', { name: 'Edit saved search' });
}

test('renaming a saved search keeps its search whatever is shown', async ({ page }) => {
  const requests = await openApp(page);
  await page.getByRole('button', { name: 'Cats', exact: true }).click();
  const dialog = await edit(page, 'Favorites');
  await expect(dialog.getByRole('button', { name: 'Remove rating:5' })).toBeVisible();

  await dialog.getByLabel('Name').fill('cats');
  await dialog.getByLabel('Name').press('Enter');
  await expect(dialog.getByText('There is already a saved search named “cats”.')).toBeVisible();

  await dialog.getByLabel('Name').fill('Best');
  await dialog.getByLabel('Name').press('Enter');
  await expect(dialog).toBeHidden();
  expect(requests).toEqual([{ method: 'PUT', body: { name: 'Best', query: 'rating:5', sort: 'name', order: 'asc' } }]);
  await expect(page.getByRole('button', { name: 'Best', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove cat' })).toBeVisible();
});

test('the search can be edited, or taken from the library', async ({ page }) => {
  const requests = await openApp(page);
  await page.getByRole('button', { name: 'Cats', exact: true }).click();
  let dialog = await edit(page, 'Cats');
  // It is already the current search.
  await expect(dialog.getByRole('button', { name: 'Use current search' })).toHaveCount(0);
  const search = dialog.getByLabel('Search', { exact: true });
  await search.fill('-do');
  await expect(dialog.getByRole('option', { name: 'dog' })).toBeVisible();
  // Escape closes the completions, not the dialog.
  await search.press('Escape');
  await expect(dialog.getByRole('option')).toHaveCount(0);
  await search.fill('-do');
  await dialog.getByRole('option', { name: 'dog' }).click();
  await expect(dialog.getByRole('button', { name: 'Remove -dog' })).toBeVisible();
  await search.press('Enter');
  await expect(dialog).toBeHidden();
  // The library showed the search that was edited, so it follows.
  await expect(page.getByRole('button', { name: 'Remove -dog' })).toBeVisible();

  dialog = await edit(page, 'Favorites');
  await dialog.getByRole('button', { name: 'Use current search' }).click();
  await expect(dialog.getByRole('button', { name: 'Remove -dog' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  expect(requests.map(({ body }) => [body.name, body.query])).toEqual([['Cats', 'cat -dog'], ['Favorites', 'cat -dog']]);
});

test('a search can be typed when saving a new one', async ({ page }) => {
  const requests = await openApp(page);
  await page.getByRole('button', { name: 'Save current search' }).click();
  const dialog = page.getByRole('dialog', { name: 'Save search' });
  await dialog.getByLabel('Name').fill('Birds');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog.getByText('Enter a search.')).toBeVisible();
  // What is typed counts without pressing Enter first.
  await dialog.getByLabel('Search', { exact: true }).fill('bird');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  expect(requests).toEqual([{ method: 'POST', body: { name: 'Birds', query: 'bird', sort: 'added', order: 'desc' } }]);
});

test('opening a saved search applies its sort order, which can be edited', async ({ page }) => {
  const requests = await openApp(page);
  const files = page.waitForRequest((request) => request.url().includes('/files?') && request.url().includes('sort=name') && request.url().includes('order=asc'));
  await page.getByRole('button', { name: 'Favorites', exact: true }).click();
  await files;
  const sorting = page.getByRole('button', { name: 'A to Z' });
  await expect(sorting).toBeVisible();

  const dialog = await edit(page, 'Favorites');
  await dialog.getByRole('button', { name: 'Size' }).click();
  await dialog.getByRole('button', { name: 'Smallest' }).click();
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  expect(requests).toEqual([{ method: 'PUT', body: { name: 'Favorites', query: 'rating:5', sort: 'size', order: 'desc' } }]);
  await expect(page.getByRole('button', { name: 'Largest' })).toBeVisible();
});
