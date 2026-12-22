import { expect, test, type Page } from '@playwright/test';
import { expectToggles } from './helpers/popover';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};
const picture = '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64"><rect width="96" height="64" fill="teal"/></svg>';
const file = {
  id: 'file-one', path: 'great wave.png', name: 'great wave.png', size: 2048, media_kind: 'photo', media_type: 'image/png', tags: ['japan', 'artist:hokusai'],
  added_at: '2026-01-01T00:00:00Z', modified_time: '2026-01-01T00:00:00Z', can_delete: true, metadata: { image_width: 96, image_height: 64 },
  media_urls: { thumbnail: '/api/v1/files/file-one/thumbnail', preview: '/api/v1/files/file-one/preview', content: '/api/v1/files/file-one/content', download: '/api/v1/files/file-one/download' }
};

async function openApp(page: Page, path: string, links: unknown) {
  const changes: Array<{ name: string; value: unknown }> = [];
  const settings = [
    { name: 'ui.search_engines', label: 'Reverse image search', description: '', group: 'Viewer', type: 'choices', choices: ['saucenao', 'iqdb'], value: [] as unknown, fallback: [], stored: false },
    { name: 'ui.custom_links', label: 'Custom links', description: '', group: 'Viewer', type: 'links', value: [] as unknown, fallback: [], stored: false }
  ];
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], files: [], tags: [], total_count: 0 })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({})));
  await page.route('**/api/v1/files?**', (route) => route.fulfill(json({ files: [file], total_count: 1 })));
  await page.route('**/api/v1/files/file-one', (route) => route.fulfill(json(file)));
  await page.route('**/api/v1/files/file-one/{thumbnail,preview,content}*', (route) => route.fulfill({ contentType: 'image/svg+xml', body: picture }));
  await page.route('**/api/v1/external-links', (route) => route.fulfill(json(links)));
  await page.route('**/api/v1/settings', (route) => {
    if (route.request().method() === 'PATCH') {
      for (const change of route.request().postDataJSON().changes) {
        changes.push(change);
        const setting = settings.find((item) => item.name === change.name);
        if (setting) setting.value = change.value;
      }
    }
    return route.fulfill(json({ policy: 'prefer_ui', settings }));
  });
  await page.goto(path);
  return changes;
}

test.setTimeout(15_000);

test('the viewer offers searches and the links this file has the details for', async ({ page, context }) => {
  await openApp(page, '/', {
    search_engines: [{ id: 'saucenao', name: 'SauceNAO' }],
    custom_links: [{ name: 'Artist', url: 'https://a.test/{tag:artist}?q={name}' }, { name: 'Series', url: 'https://a.test/{tag:series}' }]
  });
  await page.getByRole('button', { name: 'Preview great wave.png' }).click();
  const button = page.getByRole('button', { name: 'Search elsewhere' });
  const menu = page.getByRole('menu', { name: 'Search elsewhere' });
  await expectToggles(button, menu);
  await button.click();
  await expect(menu.getByRole('menuitem')).toHaveText(['SauceNAO', 'Artist']);
  await expect(menu.getByRole('menuitem', { name: 'Artist' })).toHaveAttribute('href', 'https://a.test/hokusai?q=great%20wave');

  // Escape and arrow keys belong to the menu, not to the viewer behind it.
  await page.keyboard.press('ArrowDown');
  await expect(menu.getByRole('menuitem', { name: 'Artist' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(button).toBeVisible();

  await context.route('**/api/v1/files/file-one/search/saucenao', (route) => route.fulfill({ contentType: 'text/html', body: 'handed over' }));
  await button.click();
  const [tab] = await Promise.all([context.waitForEvent('page'), menu.getByRole('menuitem', { name: 'SauceNAO' }).click()]);
  await expect(tab.getByText('handed over')).toBeVisible();
  await expect(menu).toBeHidden();
});

test('without searches or links the viewer has no such menu', async ({ page }) => {
  await openApp(page, '/', { search_engines: [], custom_links: [] });
  await page.getByRole('button', { name: 'Preview great wave.png' }).click();
  await expect(page.locator('.lightbox-rail')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Search elsewhere' })).toHaveCount(0);
});

test('searches and links are set up in the settings', async ({ page }) => {
  const changes = await openApp(page, '/settings', { search_engines: [], custom_links: [] });
  await page.getByRole('button', { name: 'IQDB' }).click();
  await expect(page.getByRole('button', { name: 'IQDB' })).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'SauceNAO' }).click();
  await expect(page.getByRole('button', { name: 'SauceNAO' })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('button', { name: 'Add link' }).click();
  await page.getByLabel('Name').fill('Artist');
  await page.getByLabel('Address').fill('https://a.test/{tag:artist}');
  await page.getByRole('button', { name: 'Add link' }).click();
  await page.getByRole('button', { name: 'Edit Artist' }).click();
  await page.getByRole('button', { name: 'Remove' }).click();
  await expect(page.getByRole('button', { name: 'Edit Artist' })).toHaveCount(0);
  expect(changes).toEqual([
    { name: 'ui.search_engines', value: ['iqdb'] },
    { name: 'ui.search_engines', value: ['saucenao', 'iqdb'] },
    { name: 'ui.custom_links', value: [{ name: 'Artist', url: 'https://a.test/{tag:artist}' }] },
    { name: 'ui.custom_links', value: [] }
  ]);
});
