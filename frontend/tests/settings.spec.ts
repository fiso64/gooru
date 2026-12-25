import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

function setting(name: string, group: string, type: string, value: unknown, extra: Record<string, unknown> = {}) {
  return {
    name, label: name, description: `About ${name}`, group, type, value, fallback: value,
    source: 'default', in_file: false, stored: false, restart_required: false, ...extra
  };
}

/** A small server: it stores changes and refuses thumbnail sizes under 50. */
async function mockSettings(page: Page, folderOptions: Record<string, unknown> = {}) {
  const settings = [
    setting('ui.theme', 'Appearance', 'choice', 'default', { choices: ['default', 'booru-light', 'booru-dark'] }),
    setting('ui.grid_size', 'Library', 'int', 150, { unit: 'px', min: 50, max: 1000, in_file: true, source: 'file' }),
    setting('ui.hover_play_gifs', 'Library', 'bool', false),
    setting('ui.hidden_tags', 'Library', 'tags', []),
    setting('ui.unlisted_namespaces', 'Library', 'namespaces', ['url']),
    setting('uploads.targets', 'Uploads', 'upload_targets', [{ id: 'main', name: 'Main', path: '/srv/main', added_at_strategy: 'queue', default_tags: null }], folderOptions),
    setting('server.listen', 'Server', 'string', '127.0.0.1:5678', { locked: 'file_only' })
  ];
  const patches: Array<Array<{ name: string; value?: unknown; unset?: boolean }>> = [];
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], targets: [], total: 0 })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({
    ui_theme: settings[0].value, accent_color: '', font_style: 'comic', font_style_configured: false, grid_size: 200,
    grid_type: 'square', pagination_mode: 'infinite', capabilities: []
  })));
  await page.route('**/api/v1/settings', async (route) => {
    if (route.request().method() === 'PATCH') {
      expect(route.request().headers()['x-gooru-csrf']).toBe('csrf-one');
      const { changes } = route.request().postDataJSON();
      patches.push(changes);
      for (const change of changes) {
        const target = settings.find((item) => item.name === change.name)!;
        if (change.name === 'ui.grid_size' && change.value < 50) {
          return route.fulfill(json({ error: { code: 'invalid_setting', message: 'ui.grid_size must be between 50 and 1000' } }, 400));
        }
        Object.assign(target, change.unset
          ? { value: target.fallback, stored: false, source: target.in_file ? 'file' : 'default' }
          : { value: change.value, stored: true, source: 'stored', restart_required: change.name === 'uploads.targets' });
      }
    }
    return route.fulfill(json({ policy: 'prefer_ui', restart_required: settings.some((item) => item.restart_required), settings }));
  });
  await page.goto('/settings');
  await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible();
  return patches;
}

const row = (page: Page, name: string) => page.locator(`[data-setting="${name}"]`);

test('stores, refuses and resets a setting', async ({ page }) => {
  const patches = await mockSettings(page);
  const grid = row(page, 'ui.grid_size');
  const input = grid.getByRole('textbox');

  await input.fill('10');
  await input.press('Enter');
  await expect(grid.getByRole('alert')).toContainText('between 50 and 1000');
  await expect(input).toHaveValue('10');

  await input.fill('300');
  await input.press('Enter');
  await expect(grid.getByRole('alert')).toHaveCount(0);
  await grid.getByRole('button', { name: 'Reset to 150 px' }).click();
  await expect(input).toHaveValue('150');
  await expect(grid.getByRole('button')).toHaveCount(0);

  await grid.getByRole('slider').fill('420');
  await expect(input).toHaveValue('420');
  expect(patches).toEqual([
    [{ name: 'ui.grid_size', value: 10 }],
    [{ name: 'ui.grid_size', value: 300 }],
    [{ name: 'ui.grid_size', unset: true }],
    [{ name: 'ui.grid_size', value: 420 }]
  ]);
});

test('edits switches and lists, and lists config file options read-only', async ({ page }) => {
  const patches = await mockSettings(page);
  const toggle = row(page, 'ui.hover_play_gifs').getByRole('switch');
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-checked', 'true');

  const tags = row(page, 'ui.hidden_tags');
  await tags.getByRole('textbox').fill('private rating:explicit');
  await tags.getByRole('textbox').press('Enter');
  await tags.getByRole('button', { name: 'Remove private' }).click();
  await expect(tags.getByRole('button', { name: 'Remove private' })).toHaveCount(0);
  expect(patches.slice(1)).toEqual([
    [{ name: 'ui.hidden_tags', value: ['private', 'rating:explicit'] }],
    [{ name: 'ui.hidden_tags', value: ['rating:explicit'] }]
  ]);

  const listen = page.getByRole('region', { name: 'Config file' }).locator('[data-setting="server.listen"]');
  await expect(listen).toContainText('127.0.0.1:5678');
  await expect(listen.locator('input, button')).toHaveCount(0);
});

test('adds, edits and removes upload folders', async ({ page }) => {
  const patches = await mockSettings(page);
  const folders = row(page, 'uploads.targets');
  const ids = (index: number) => (patches[index][0].value as Array<{ id: string; path: string }>).map((folder) => `${folder.id} ${folder.path}`);

  await folders.getByRole('button', { name: 'Add folder' }).click();
  await folders.getByLabel('Name').fill('Main');
  await folders.getByLabel('Folder', { exact: true }).fill('/srv/other');
  await folders.getByRole('button', { name: 'Add folder' }).click();
  await expect(folders.getByRole('status')).toContainText('Restart Gooru');
  expect(ids(0)).toEqual(['main /srv/main', 'main-2 /srv/other']);

  await folders.getByRole('button', { name: 'Edit Main' }).first().click();
  await folders.getByLabel('Folder', { exact: true }).fill('/srv/moved');
  await expect(folders).toContainText('Move the files yourself');
  await folders.getByRole('button', { name: 'Save' }).click();
  await expect(folders).toContainText('/srv/moved');
  expect(ids(1)).toEqual(['main /srv/moved', 'main-2 /srv/other']);

  await folders.getByRole('button', { name: 'Edit Main' }).first().click();
  await folders.getByRole('button', { name: 'Remove…' }).click();
  await folders.getByRole('button', { name: 'Remove folder' }).click();
  await expect(folders).not.toContainText('/srv/moved');
  expect(ids(2)).toEqual(['main-2 /srv/other']);
});

test('with encryption on, changes the details of upload folders but not the folders', async ({ page }) => {
  const patches = await mockSettings(page, { folders_locked: true });
  const folders = row(page, 'uploads.targets');
  await expect(folders).toContainText('only the config file can add, move or remove folders');
  await expect(folders.getByRole('button', { name: 'Add folder' })).toHaveCount(0);

  await folders.getByRole('button', { name: 'Edit Main' }).click();
  await expect(folders).toContainText('/srv/main');
  await expect(folders.getByLabel('Folder', { exact: true })).toHaveCount(0);
  await expect(folders.getByRole('button', { name: 'Remove…' })).toHaveCount(0);
  await folders.getByLabel('Name').fill('Inbox');
  await folders.getByRole('button', { name: 'File modified' }).click();
  await folders.getByRole('button', { name: 'Save' }).click();
  await expect(folders.getByRole('button', { name: 'Edit Inbox' })).toBeVisible();
  expect(patches[0][0].value).toEqual([{ id: 'main', name: 'Inbox', path: '/srv/main', added_at_strategy: 'modtime', default_tags: [] }]);
  await folders.getByRole('button', { name: 'Reset' }).click();
  await expect(folders.getByRole('button', { name: 'Edit Main' })).toBeVisible();
});

test('with encryption on, a reset that would change the folders is not offered', async ({ page }) => {
  await mockSettings(page, { folders_locked: true, stored: true, fallback: [] });
  const folders = row(page, 'uploads.targets');
  await expect(folders.getByRole('button', { name: 'Edit Main' })).toBeVisible();
  await expect(folders.getByRole('button', { name: 'Reset' })).toHaveCount(0);
});

test('keeps focus when the theme changes the layout', async ({ page }) => {
  await mockSettings(page);
  await page.getByRole('button', { name: 'Booru dark' }).click();
  await expect(page.locator('.gooru-theme-booru-style')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Booru dark' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Booru dark' })).toBeFocused();
});

test('tag fields complete tags', async ({ page }) => {
  const patches = await mockSettings(page);
  await page.route('**/api/v1/search/suggestions?**', (route) => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify({ items: [{ name: 'artist:alice', namespace: 'artist', value: 'alice', count: 3 }] })
  }));

  const hidden = page.getByLabel('Add to ui.hidden_tags', { exact: true });
  await hidden.fill('alice');
  await page.getByRole('option', { name: /artist:alice/ }).click();
  await expect(row(page, 'ui.hidden_tags').getByRole('button', { name: 'Remove artist:alice' })).toBeVisible();
  expect(patches.at(-1)).toEqual([{ name: 'ui.hidden_tags', value: ['artist:alice'] }]);

  const unlisted = page.getByLabel('Add to ui.unlisted_namespaces', { exact: true });
  await unlisted.fill('art');
  await expect(page.getByRole('option')).toHaveCount(1);
  await unlisted.press('Enter');
  await expect.poll(() => patches.at(-1)).toEqual([{ name: 'ui.unlisted_namespaces', value: ['url', 'artist'] }]);
  await unlisted.fill('pool:');
  await unlisted.press('Enter');
  await expect.poll(() => patches.at(-1)).toEqual([{ name: 'ui.unlisted_namespaces', value: ['url', 'artist', 'pool'] }]);

  await page.getByRole('button', { name: 'Edit Main' }).click();
  await page.getByLabel('Add default tag', { exact: true }).fill('alice');
  await expect(page.getByRole('option', { name: /artist:alice/ })).toBeVisible();
  await page.keyboard.press('Enter');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect.poll(() => patches.at(-1)?.[0]).toMatchObject({ name: 'uploads.targets', value: [{ default_tags: ['artist:alice'] }] });
});
