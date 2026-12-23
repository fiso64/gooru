import { expect, test, type Page } from '@playwright/test';
import { expectToggles } from './helpers/popover';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

const file = {
  id: 'one', content_id: 'hash-one', name: 'one.png', safe_display_path: 'uploads/one.png', size: 10,
  added_at: '2026-09-09T08:00:00Z', modified_time: '2026-09-09T08:00:00Z', media_type: 'image/png', media_kind: 'photo',
  metadata: { width: 640, height: 480 }, tags: [], can_delete: false,
  media_urls: { thumbnail: '/api/v1/files/one/thumbnail', preview: '/api/v1/files/one/preview', content: '/api/v1/files/one/content', download: '/api/v1/files/one/download' }
};

async function openLibrary(page: Page, locked: Record<string, string> = {}) {
  const defaults: Record<string, unknown> = {
    'ui.grid_type': 'square', 'ui.grid_size': 200, 'ui.pagination_mode': 'infinite', 'ui.items_per_page': 60,
    'ui.hover_play_gifs': true, 'ui.hover_play_videos': false
  };
  const patches: unknown[] = [];
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], tags: [], total: 0, total_count: 0 })));
  await page.route('**/api/v1/files?**', (route) => route.fulfill(json({ files: [file], total_count: 1, library_count: 1, facets: { kind: [] } })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({
    ui_theme: 'default', font_style: 'comic', capabilities: [],
    ...Object.fromEntries(Object.entries(defaults).map(([name, value]) => [name.slice(3), value]))
  })));
  await page.route('**/api/v1/settings', (route) => {
    if (route.request().method() === 'PATCH') {
      const { changes } = route.request().postDataJSON();
      patches.push(changes);
      for (const change of changes) defaults[change.name] = change.value;
    }
    return route.fulfill(json({ policy: 'prefer_ui', restart_required: false, settings: Object.entries(defaults).map(([name, value]) => ({ name, value, locked: locked[name] })) }));
  });
  await page.goto('/');
  await expect(grid(page)).toHaveAttribute('data-grid-type', 'square');
  await page.getByRole('button', { name: 'View', exact: true }).click();
  return patches;
}

const grid = (page: Page) => page.getByTestId('virtual-media-grid');
const view = (page: Page) => page.getByRole('dialog', { name: 'View' });

test('changes the grid for the session and resets it', async ({ page }) => {
  const patches = await openLibrary(page);
  const reset = view(page).getByRole('button', { name: 'Reset to default' });
  await expect(reset).toBeDisabled();
  await view(page).getByRole('button', { name: 'Fit' }).click();
  await view(page).getByRole('slider').fill('300');
  await expect(grid(page)).toHaveAttribute('data-grid-type', 'fit');
  await expect(view(page).getByRole('textbox', { name: 'Thumbnail size' })).toHaveValue('300');

  await page.reload();
  await expect(grid(page)).toHaveAttribute('data-grid-type', 'fit');
  await page.getByRole('button', { name: 'View', exact: true }).click();
  await reset.click();
  await expect(grid(page)).toHaveAttribute('data-grid-type', 'square');
  await expect(view(page).getByRole('textbox', { name: 'Thumbnail size' })).toHaveValue('200');
  await expect(reset).toBeDisabled();
  expect(patches).toEqual([]);

  await page.keyboard.press('Escape');
  await expect(view(page)).toBeHidden();
});

test('the View button opens and closes the popover', async ({ page }) => {
  await openLibrary(page);
  await view(page).page().keyboard.press('Escape');
  await expectToggles(page.getByRole('button', { name: 'View', exact: true }), view(page));
});

test('sets only the changed options as default', async ({ page }) => {
  const patches = await openLibrary(page);
  const setDefault = view(page).getByRole('button', { name: 'Set as default' });
  await expect(setDefault).toBeDisabled();
  await view(page).getByRole('button', { name: 'Paged' }).click();
  const perPage = view(page).getByRole('textbox', { name: 'Files per page' });
  await perPage.fill('999');
  await perPage.press('Enter');
  await expect(perPage).toHaveValue('60');
  await perPage.fill('24');
  await perPage.press('Enter');
  await setDefault.click();
  await expect(setDefault).toBeDisabled();
  await expect(view(page).getByRole('button', { name: 'Reset to default' })).toBeDisabled();
  expect(patches).toEqual([[{ name: 'ui.pagination_mode', value: 'paged' }, { name: 'ui.items_per_page', value: 24 }]]);
});

test('offers no default where the config file decides', async ({ page }) => {
  const names = ['grid_type', 'grid_size', 'pagination_mode', 'items_per_page', 'hover_play_gifs', 'hover_play_videos'];
  await openLibrary(page, Object.fromEntries(names.map((name) => [`ui.${name}`, 'policy'])));
  await expect(view(page)).toContainText('Changes last for this session.');
  await expect(view(page).getByRole('button', { name: 'Set as default' })).toHaveCount(0);
  await view(page).getByRole('button', { name: 'Tile' }).click();
  await expect(view(page).getByRole('button', { name: 'Reset to default' })).toBeEnabled();
});
