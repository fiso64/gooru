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

async function openLibrary(page: Page, extra: Record<string, unknown> = {}) {
  const files = [textFile('one', 'notes.md', 'text/markdown; charset=utf-8'), textFile('two', 'plain.txt', 'text/plain; charset=utf-8')].map((file) => ({ ...file, ...extra }));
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

test('Markdown is formatted in the library, and highlighted while it is edited', async ({ page }) => {
  await openLibrary(page, { can_delete: true });
  const card = page.getByRole('button', { name: 'Preview notes.md' });
  await expect(card.locator('h1')).toHaveText('Trip notes');
  // A click on its links opens the file like anywhere else on the card.
  await card.getByText('link', { exact: true }).click({ force: true });
  await expect(page.getByRole('article', { name: 'notes.md' })).toBeVisible();
  await page.keyboard.press('e');
  const editor = page.getByRole('textbox', { name: 'Text of notes.md' });
  await expect(editor.getByText('bold', { exact: true })).toHaveCSS('font-weight', '700');

  await editor.press('Control+Home');
  await page.keyboard.type('- one');
  await page.keyboard.press('Enter');
  await page.keyboard.type('two');
  await expect(editor.locator('.cm-line').nth(1)).toHaveText('- two# Trip notes');
});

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

test('text is edited in the viewer and saved over the version that was opened', async ({ page }) => {
  await openLibrary(page, { can_delete: true, size: 27 });
  let answer: 'saved' | 'changed' = 'changed';
  const requests: { match?: string; body: string | null }[] = [];
  await page.route('**/api/v1/files/two/content', async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback();
    requests.push({ match: route.request().headers()['if-match'], body: route.request().postData() });
    if (answer === 'changed') {
      return route.fulfill({ status: 412, contentType: 'application/json', body: JSON.stringify({ error: { code: 'content_changed', message: 'changed' } }) });
    }
    return route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ ...textFile('two', 'plain.txt', 'text/plain'), can_delete: true, content_id: 'new', media_urls: { content: '/api/v1/files/two/content?v=new' } })
    });
  });
  await page.route('**/api/v1/files/two/content?v=new', (route) => route.fulfill({ body: 'saved text' }));

  await page.getByRole('button', { name: 'Preview plain.txt' }).click();
  await expect(page.getByRole('article', { name: 'plain.txt' })).toBeVisible();
  await page.keyboard.press('e');
  const editor = page.getByRole('textbox', { name: 'Text of plain.txt' });
  await expect(editor).toContainText('not bold');
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  await editor.fill('new\ntext');

  // Leaving asks first, and staying keeps the text.
  await page.keyboard.press('Escape');
  const warning = page.getByRole('dialog', { name: 'Discard changes?' });
  await warning.getByRole('button', { name: 'Cancel' }).click();
  await expect(warning).toHaveCount(0);
  expect(await editor.locator('.cm-line').allTextContents()).toEqual(['new', 'text']);

  await page.keyboard.press('Control+s');
  await expect(page.getByRole('alert')).toContainText('changed elsewhere');
  expect(await editor.locator('.cm-line').allTextContents()).toEqual(['new', 'text']);
  answer = 'saved';
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('article', { name: 'plain.txt' })).toHaveText('saved text');
  expect(requests.at(-1)).toEqual({ match: '"hash-two"', body: 'new\ntext' });
});

test('replacing a file confirms, and asks again when the content is already in the library', async ({ page }) => {
  await openLibrary(page, { can_delete: true });
  const requests: string[] = [];
  await page.route('**/api/v1/files/two/content?*', async (route) => {
    requests.push(new URL(route.request().url()).search);
    if (requests.length === 1) {
      return route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: { code: 'duplicate_content', message: 'the same content is already in the library as "copy.md"' } }) });
    }
    return route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ ...textFile('two', 'plain.md', 'text/markdown'), can_delete: true, content_id: 'new', media_urls: { content: '/api/v1/files/one/content' } })
    });
  });
  await page.getByRole('button', { name: 'Preview plain.txt' }).click();
  await page.getByLabel('New content for plain.txt').setInputFiles({ name: 'other.md', mimeType: 'text/markdown', buffer: Buffer.from('# x') });
  const confirm = page.getByRole('dialog', { name: 'Replace file' });
  await expect(confirm).toContainText('which becomes "plain.md"');
  await confirm.getByRole('button', { name: 'Replace' }).click();
  const duplicate = page.getByRole('dialog', { name: 'Already in the library' });
  await expect(duplicate).toContainText('"copy.md"');
  await duplicate.getByRole('button', { name: 'Replace anyway' }).click();
  await expect(page.getByRole('heading', { name: 'Trip notes' })).toBeVisible();
  await expect(page.getByRole('dialog', { name: 'Already in the library' })).toHaveCount(0);
  expect(requests).toEqual(['?extension=.md', '?extension=.md&allow_duplicate=true']);
});
