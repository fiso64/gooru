import { expect, test } from '@playwright/test';

test('p opens the settings, but not while typing or in a dialog', async ({ page }) => {
  await page.route('**/api/v1/**', (route) => route.fulfill({ json: { items: [], files: [], tags: [], settings: [], policy: 'prefer_ui', total_count: 0 } }));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill({ json: { capabilities: [] } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: 'usr_test', username: 'mac', role: 'admin' }, capabilities: { upload: true, tag: true, delete: true, admin: true }, csrf_token: 'csrf-one'
  } }));
  await page.goto('/');
  const input = page.getByLabel('Search library');
  await input.click();
  await page.keyboard.type('p');
  await expect(input).toHaveValue('p');
  await input.press('Escape');

  await page.keyboard.press('?');
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByText('Open settings')).toBeVisible();
  await page.keyboard.press('p');
  await expect(page).not.toHaveURL(/settings/);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);

  await page.keyboard.press('p');
  await expect(page).toHaveURL(/\/settings/);
});
