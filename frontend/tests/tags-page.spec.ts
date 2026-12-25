import { expect, test, type Page } from '@playwright/test';
import { expectToggles } from './helpers/popover';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

async function openTags(page: Page, locked?: string) {
  const names = ['cat', 'secret'];
  const setting = { name: 'ui.hidden_tags', value: ['secret'], locked };
  const requests: unknown[] = [];
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], files: [], total_count: 0 })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({})));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill(json({ tags: names.map((name) => ({ name, value: name, count: 3 })), library_count: 3, facets: { kind: [] } })));
  await page.route('**/api/v1/settings', (route) => {
    if (route.request().method() === 'PATCH') {
      const { changes } = route.request().postDataJSON();
      requests.push(changes);
      setting.value = changes[0].value;
    }
    return route.fulfill(json({ settings: [setting] }));
  });
  await page.route('**/api/v1/tags/rename', (route) => {
    const body = route.request().postDataJSON();
    if (names.includes(body.to) && !body.merge) return route.fulfill(json({ error: { code: 'tag_exists', message: `tag '${body.to}' already exists` } }, 409));
    requests.push(body);
    names.splice(names.indexOf(body.from), 1, ...(names.includes(body.to) ? [] : [body.to]));
    return route.fulfill({ status: 204 });
  });
  await page.goto('/tags');
  await expect(tile(page, 'cat')).toBeVisible();
  return requests;
}

const tile = (page: Page, name: string) => page.locator('.tag-tile').filter({ hasText: name });
const options = (page: Page, name: string) => page.getByRole('button', { name: `Options for ${name}` });

test('renames a tag', async ({ page }) => {
  const requests = await openTags(page);
  await expectToggles(options(page, 'cat'), page.getByRole('menu'));
  // Another tag's button moves the menu there.
  await options(page, 'secret').click();
  await expect(page.getByRole('menu')).toHaveAccessibleName('Options for secret');
  await options(page, 'cat').click();
  await expect(page.getByRole('menu')).toHaveAccessibleName('Options for cat');
  await page.getByRole('menuitem', { name: 'Rename…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Rename tag' });
  await dialog.getByLabel('New name').fill('animal:cat');
  await dialog.getByLabel('New name').press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(tile(page, 'animal:cat')).toBeVisible();
  expect(requests).toEqual([{ from: 'cat', to: 'animal:cat', merge: false }]);
});

test('merges a tag into an existing one after asking', async ({ page }) => {
  const requests = await openTags(page);
  await options(page, 'cat').click();
  await page.getByRole('menuitem', { name: 'Rename…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Rename tag' });
  const name = dialog.getByRole('textbox', { name: 'New name' });
  await expect(name).toBeFocused();
  await name.fill('secret');
  await name.press('Enter');
  const merge = page.getByRole('dialog', { name: 'Merge tags?' });
  await expect(merge).toContainText('every file with “cat” gets “secret” instead');
  await expect(merge).toContainText('“secret” is hidden, so these files will be hidden too.');
  expect(requests).toEqual([]);

  await merge.getByRole('button', { name: 'Cancel' }).click();
  await expect(name).toHaveValue('secret');
  await name.press('Enter');
  await merge.getByRole('button', { name: 'Merge' }).click();
  await expect(merge).toHaveCount(0);
  await expect(tile(page, 'cat')).toHaveCount(0);
  await expect(tile(page, 'secret')).toBeVisible();
  expect(requests).toEqual([{ from: 'cat', to: 'secret', merge: true }]);
});

test('hides and shows tags', async ({ page }) => {
  const requests = await openTags(page);
  await expect(tile(page, 'secret')).toContainText('Hidden');
  await options(page, 'cat').click();
  await page.getByRole('menuitem', { name: 'Hide from library' }).click();
  await expect(tile(page, 'cat')).toContainText('Hidden');
  await options(page, 'secret').click();
  await page.getByRole('menuitem', { name: 'Show in library' }).click();
  await expect(tile(page, 'secret')).not.toContainText('Hidden');
  expect(requests).toEqual([
    [{ name: 'ui.hidden_tags', value: ['secret', 'cat'] }],
    [{ name: 'ui.hidden_tags', value: ['cat'] }]
  ]);
});

test('does not offer hiding where the config file decides', async ({ page }) => {
  await openTags(page, 'configured');
  await options(page, 'cat').click();
  await expect(page.getByRole('menuitem', { name: 'Hide from library' })).toBeDisabled();
  await expect(page.getByRole('menu')).toContainText('set in the config file');
  await expect(page.getByRole('menuitem', { name: 'Rename…' })).toBeEnabled();
});

test('shows unlisted tags when asked', async ({ page }) => {
  await openTags(page);
  await page.route('**/api/v1/tags?**', (route) => {
    const link = { name: 'url:https://a.test/1', namespace: 'url', value: 'https://a.test/1', count: 1 };
    const all = new URL(route.request().url()).searchParams.get('unlisted') === 'true';
    return route.fulfill({ contentType: 'application/json', body: JSON.stringify({
      tags: [{ name: 'cat', value: 'cat', count: 3 }, { name: 'url', value: 'url', count: 1 }, ...(all ? [link] : [])],
      total: all ? 3 : 2, library_count: 3, unlisted: [{ namespace: 'url', tags: 1 }]
    }) });
  });
  await page.reload();
  const note = page.locator('.tags-unlisted');
  await expect(note).toContainText('Not listed: 1 tag in url');
  await expect(tile(page, 'https://a.test/1')).toHaveCount(0);
  await note.getByRole('button', { name: 'Show' }).click();
  await expect(tile(page, 'https://a.test/1')).toBeVisible();
  await note.getByRole('button', { name: 'Hide' }).click();
  await expect(tile(page, 'https://a.test/1')).toHaveCount(0);
});
