import { mockFileAround } from './helpers/mockFileAround';
import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

const markdown = [
  '# Trip notes', '', 'Some **bold** text and a [link](https://example.com/page).', '',
  '3. third', '', '- [x] packed', '- [ ] booked', '', '| Day | Place |', '| --- | --- |', '| 1 | Oslo |', '',
  '![The harbour](https://tracker.example/harbour.png)', '',
  '[![Build passing](https://tracker.example/badge.svg)](https://example.com/build)', '',
  '<img src="https://tracker.example/raw.png" onerror="window.hacked = true">',
  '<script>window.hacked = true</script>', '<a href="javascript:window.hacked = true">bad</a>', '',
  ...Array.from({ length: 80 }, (_, index) => `Paragraph ${index}\n`)
].join('\n');

function textFile(id: string, name: string, type: string) {
  return {
    id, content_id: `hash-${id}`, name, safe_display_path: `library/${name}`, size: 4096,
    modified_time: '2026-05-20T00:00:00Z', media_type: type, media_kind: 'text', viewer_support: 'supported',
    metadata: {}, tags: [], media_urls: {
      thumbnail: `/api/v1/files/${id}/thumbnail`, preview: `/api/v1/files/${id}/preview`,
      content: `/api/v1/files/${id}/content`, download: `/api/v1/files/${id}/download`
    }
  };
}

async function openLibrary(page: Page) {
  const files = [textFile('one', 'notes.md', 'text/markdown; charset=utf-8'), textFile('two', 'plain.txt', 'text/plain; charset=utf-8')];
  const facets = { kind: [{ value: 'text', count: 2 }] };
  let loggedIn = false;
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json({})));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(loggedIn ? json(session) : json({ error: { code: 'unauthorized', message: 'login required' } }, 401)));
  await page.route('**/api/v1/auth/login', (route) => { loggedIn = true; return route.fulfill(json(session)); });
  for (const path of ['saved-searches', 'upload-targets']) await page.route(`**/api/v1/${path}`, (route) => route.fulfill(json({ items: [] })));
  await page.route('**/api/v1/tags?**', (route) => route.fulfill(json({ tags: [], facets })));
  await page.route('**/api/v1/search/suggestions?**', (route) => route.fulfill(json({ items: [] })));
  await page.route('**/api/v1/files?**', (route) => route.fulfill(json({ files, total_count: 2, library_count: 2, facets })));
  const contents: Record<string, string> = { one: markdown, two: '<b>not bold</b>\n  indented' };
  for (const [id, body] of Object.entries(contents)) {
    await page.route(`**/api/v1/files/${id}/content`, (route) => route.fulfill({ contentType: 'application/octet-stream', body }));
  }
  await mockFileAround(page, () => files);
  await page.goto('/');
  await page.getByLabel('Username').fill('mac');
  await page.getByLabel('Password').fill('test-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
}

test('Markdown is formatted without running or loading anything from it', async ({ page }) => {
  const outside: string[] = [];
  page.on('request', (request) => { if (request.url().includes('example')) outside.push(request.url()); });
  await openLibrary(page);
  await page.getByRole('button', { name: 'Preview notes.md' }).click();

  const text = page.getByRole('article', { name: 'notes.md' });
  await expect(text.getByRole('heading', { name: 'Trip notes' })).toBeVisible();
  await expect(text.locator('strong')).toHaveText('bold');
  await expect(text.getByRole('cell', { name: 'Oslo' })).toBeVisible();
  await expect(text.locator('ol')).toHaveAttribute('start', '3');
  await expect(text.getByText('☑ packed')).toBeVisible();
  await expect(text.getByRole('link', { name: 'link', exact: true })).toHaveAttribute('rel', 'noopener noreferrer');
  await expect(text.getByRole('link', { name: 'The harbour' })).toHaveAttribute('href', 'https://tracker.example/harbour.png');
  await expect(text.getByRole('link', { name: 'Build passing' })).toHaveAttribute('href', 'https://example.com/build');
  await expect(text.locator('img, script, [onerror], a[href^="javascript"]')).toHaveCount(0);
  expect(await page.evaluate(() => (window as { hacked?: boolean }).hacked)).toBeUndefined();
  expect(outside).toEqual([]);
});

test('text files scroll with the keyboard and lead to the next file', async ({ page }) => {
  await openLibrary(page);
  await page.getByRole('button', { name: 'Preview notes.md' }).click();
  const heading = page.getByRole('heading', { name: 'Trip notes' });
  await expect(heading).toBeInViewport();
  await page.keyboard.press('End');
  await expect(heading).not.toBeInViewport();
  await page.keyboard.press('Home');
  await expect(heading).toBeInViewport();
  await page.keyboard.press('Space');
  await expect(heading).not.toBeInViewport();

  await page.keyboard.press('ArrowRight');
  const plain = page.getByRole('article', { name: 'plain.txt' });
  await expect(plain.locator('pre')).toHaveText('<b>not bold</b>\n  indented', { useInnerText: true });
  await expect(page.getByRole('status')).toHaveCount(0);
});

test('the library shows the text and lists only the kinds it has', async ({ page }) => {
  await openLibrary(page);
  await expect(page.getByRole('button', { name: 'Preview plain.txt' })).toContainText('<b>not bold</b>');
  const text = page.locator('.sidebar-item', { hasText: 'Text' });
  await expect(text.locator('.count')).toHaveText('2');
  await expect(page.locator('.sidebar-item', { hasText: 'Comics' })).toHaveCount(0);
  await expect(page.locator('.sidebar-item', { hasText: 'Other' })).toHaveCount(0);
  await text.click();
  await expect(page).toHaveURL(/type(:|%3A)text/);
});
