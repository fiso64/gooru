import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};
const picture = '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64"><rect width="96" height="64" fill="teal"/></svg>';
const file = {
  id: 'file_one', path: 'wave.png', name: 'wave.png', size: 2048, media_kind: 'photo', media_type: 'image/png', tags: [],
  added_at: '2026-01-01T00:00:00Z', modified_time: '2026-01-01T00:00:00Z', can_delete: true, metadata: { image_width: 96, image_height: 64 },
  media_urls: { thumbnail: '/api/v1/files/file_one/thumbnail', preview: '/api/v1/files/file_one/preview', content: '/api/v1/files/file_one/content', download: '/api/v1/files/file_one/download' }
};

async function openApp(page: Page, path: string, config: Record<string, unknown> = { capabilities: ['smart_search'] }) {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/v1/**', (route) => route.fulfill(json({ items: [], files: [], tags: [], before: [], after: [], total_count: 0 })));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill(json(session)));
  await page.route('**/api/v1/ui-config', (route) => route.fulfill(json(config)));
  await page.route('**/api/v1/files?**', (route) => route.fulfill(json({ files: [file], total_count: 1 })));
  await page.route('**/api/v1/files/file_one', (route) => route.fulfill(json(file)));
  await page.route('**/api/v1/files/file_one/{thumbnail,preview,content}*', (route) => route.fulfill({ contentType: 'image/svg+xml', body: picture }));
  await page.route('**/api/v1/smart-search', (route) => route.fulfill(json({ enabled: true, activity: 'downloading', work: { stage: 'Downloading the model', unit: 'bytes', done: 5e8, total: 15e8, failed: 0 }, files: 9, indexed_files: 0, stored_bytes: 5e8 })));
  await page.route('**/api/v1/settings', (route) => route.fulfill(json({ policy: 'prefer_ui', settings: [
    { name: 'smart_search.enabled', label: 'Smart search', description: '', group: 'Library', type: 'bool', value: true, fallback: false, stored: true }
  ] })));
  await page.goto(path);
}

const query = (page: Page) => new URL(page.url()).searchParams.get('q');

test.setTimeout(15_000);

test('a description is searched next to the tags and can be edited', async ({ page }) => {
  await openApp(page, '/?q=type:photo');
  const input = page.getByLabel('Search library');
  const toggle = page.getByRole('button', { name: 'Smart search' });
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(input).toBeFocused();
  await page.keyboard.type('red car (or a bus) | boat');
  await page.keyboard.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo "@smart:red car (or a bus) | boat"');
  await expect(page.getByText('Best matches first')).toBeVisible();
  await expect(page.getByLabel('Sort field')).toHaveCount(0);

  // It stays text, next to the pills of the tags.
  await expect(input).toHaveValue('red car (or a bus) | boat');
  await expect(page.locator('.searchbar-pill')).toHaveCount(1);
  await input.fill('cat');
  await page.keyboard.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo @smart:cat');
  await page.reload();
  await expect(input).toHaveValue('cat');
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');

  // Escape drops an edit that was not searched.
  await input.fill('dog');
  await input.press('Escape');
  await expect(input).toHaveValue('cat');

  // It is a pill while the input takes tags.
  await toggle.click();
  await expect(input).toHaveValue('');
  await expect(page.locator('.searchbar-pill')).toHaveCount(2);
  await page.keyboard.type('blue');
  await page.keyboard.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo @smart:cat blue');
  await expect(page.locator('.searchbar-pill')).toHaveCount(3);
  await page.getByTitle('Edit description').click();
  await expect(input).toHaveValue('cat');
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');

  // Removing a tag keeps the description, and clearing the text removes it.
  await page.getByRole('button', { name: 'Remove blue' }).click();
  await expect.poll(() => query(page)).toBe('type:photo @smart:cat');
  await input.fill('');
  await input.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo');
  await toggle.click();
  await page.keyboard.type('dog');
  await page.keyboard.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo dog');
});

test('a minus asks for the least similar files', async ({ page }) => {
  await openApp(page, '/');
  const input = page.getByLabel('Search library');
  await input.press('Alt+s');
  await expect(input).toHaveAttribute('placeholder', 'Describe what to find');
  await input.press('-');
  const minus = page.getByRole('button', { name: 'Remove minus' });
  await expect(minus).toBeVisible();
  await expect(input).toHaveAttribute('placeholder', 'Describe what to avoid');
  await input.pressSequentially('red car');
  await input.press('Enter');
  await expect.poll(() => query(page)).toBe('-"@smart:red car"');
  await expect(page.getByText('Least similar first')).toBeVisible();
  await expect(input).toHaveValue('red car');
  await input.press('Alt+s');
  await expect(minus).toHaveCount(0);
  await expect(page.locator('.searchbar-pill.neg')).toHaveText(/red car/);
  await expect.poll(() => query(page)).toBe('-"@smart:red car"');

  // Backspace at the start and a click both remove it.
  await input.press('Alt+s');
  await expect(minus).toBeVisible();
  await input.press('Home');
  await input.press('Backspace');
  await expect(minus).toHaveCount(0);
  await expect(input).toHaveValue('red car');
  await input.press('-');
  await expect(minus).toBeVisible();
  await expect(input).toHaveValue('red car');
  await minus.click();
  await expect.poll(() => query(page)).toBe('"@smart:red car"');
});

test('one selection covers tags, the minus and the text', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const start = '/?q=animal+cat+-"@smart:red+car"';
  await openApp(page, start);
  const input = page.getByLabel('Search library');
  const minus = page.getByRole('button', { name: 'Remove minus' });
  const pills = page.locator('.searchbar-pill.is-selected');
  const selected = () => input.evaluate((element: HTMLInputElement) => element.value.slice(element.selectionStart ?? 0, element.selectionEnd ?? 0));
  await expect(input).toHaveValue('red car');

  // Everything, copied as a search, and back to the end.
  await input.click();
  await input.press('Control+a');
  await expect(pills).toHaveCount(2);
  await expect(minus).toHaveClass(/is-selected/);
  expect(await selected()).toBe('red car');
  await input.press('Control+c');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('animal cat -"@smart:red car"');
  await input.press('ArrowRight');
  await expect(pills).toHaveCount(0);
  expect(await input.evaluate((element: HTMLInputElement) => element.selectionStart)).toBe(7);

  // From within the text by keyboard: first the text, then the minus and the tags.
  await input.press('Control+Shift+ArrowLeft');
  expect(await selected()).toBe('car');
  await input.press('Shift+Home');
  await expect(minus).not.toHaveClass(/is-selected/);
  await input.press('Shift+ArrowLeft');
  await expect(minus).toHaveClass(/is-selected/);
  await expect(pills).toHaveCount(0);
  await input.press('Shift+ArrowLeft');
  await expect(pills).toHaveText(/cat/);
  expect(await selected()).toBe('red car');
  await input.press('Shift+ArrowRight');
  await expect(pills).toHaveCount(0);

  // By mouse, from the middle of the text to the first tag, and typing replaces it.
  const box = (await input.boundingBox())!;
  const width = await input.evaluate((element: HTMLInputElement) => {
    const canvas = document.createElement('canvas').getContext('2d')!;
    canvas.font = getComputedStyle(element).font;
    return canvas.measureText('red ').width;
  });
  const cat = (await page.locator('.searchbar-pill').nth(1).boundingBox())!;
  await page.mouse.move(box.x + width, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(cat.x + 2, cat.y + cat.height / 2, { steps: 8 });
  await page.mouse.up();
  await expect(pills).toHaveText(/cat/);
  await expect(minus).toHaveClass(/is-selected/);
  await expect.poll(selected).toBe('red ');
  await page.keyboard.type('blue ');
  await expect(input).toHaveValue('blue car');
  await expect(minus).toHaveCount(0);
  await input.press('Enter');
  await expect.poll(() => query(page)).toBe('animal "@smart:blue car"');

  await input.press('Control+a');
  await input.press('Backspace');
  await expect.poll(() => query(page) ?? '').toBe('');
  await expect(page.locator('.searchbar-pill')).toHaveCount(0);
  await expect(input).toHaveValue('');
});

test('tags and a tag being typed are selected together', async ({ page }) => {
  await openApp(page, '/?q=a+b');
  const input = page.getByLabel('Search library');
  await input.click();
  await page.keyboard.type('cd');
  await input.press('Control+a');
  await expect(page.locator('.searchbar-pill.is-selected')).toHaveCount(2);
  await page.keyboard.press('(');
  await expect.poll(() => query(page)).toBe('(a b cd)');
  await input.press('Control+a');
  await page.keyboard.type('x');
  await expect(input).toHaveValue('x');
  await expect(page.locator('.searchbar-pill, .searchbar-op')).toHaveCount(0);
});

test('the text search bar shows the description and names the other terms', async ({ page }) => {
  await openApp(page, '/?q=type:photo+@smart:cat', { ui_theme: 'booru-light', capabilities: ['smart_search'] });
  const input = page.getByLabel('Search library');
  await expect(input).toHaveValue('cat');
  await expect(page.getByRole('button', { name: 'in type:photo' })).toBeVisible();
  await input.fill('red car');
  await page.keyboard.press('Enter');
  await expect.poll(() => query(page)).toBe('type:photo "@smart:red car"');
  await page.getByRole('button', { name: 'Smart search' }).click();
  await expect(input).toHaveValue('type:photo "@smart:red car"');
});

test('Alt+S switches smart search in the search bar and keeps the text', async ({ page }) => {
  await openApp(page, '/');
  const input = page.getByLabel('Search library');
  const toggle = page.getByRole('button', { name: 'Smart search' });
  await page.keyboard.press('Alt+s');
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await input.fill('red car');
  await input.press('Alt+s');
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(input).toHaveValue('red car');
  await expect(input).toBeFocused();
  await input.press('Alt+s');
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await expect(input).toHaveValue('red car');
});

test('the viewer finds similar files', async ({ page }) => {
  await openApp(page, '/');
  await page.getByRole('button', { name: 'Preview wave.png' }).click();
  await page.getByRole('button', { name: 'Find similar', exact: true }).click();
  await expect.poll(() => query(page)).toBe('@similar_to:file_one');
  await expect(page.locator('.lightbox-rail')).toHaveCount(0);
  await expect(page.getByText('similar files')).toBeVisible();
});

test('a file in the grid finds similar ones, but not while selecting', async ({ page }) => {
  await openApp(page, '/');
  const button = page.getByRole('button', { name: 'Find similar to wave.png' });
  const checkbox = page.getByRole('checkbox', { name: 'Select wave.png' });
  await checkbox.click();
  await expect(button).toHaveCount(0);
  await page.getByRole('checkbox', { name: 'Deselect wave.png' }).click();
  await button.click();
  await expect.poll(() => query(page)).toBe('@similar_to:file_one');
  await expect(page.locator('.lightbox-rail')).toHaveCount(0);
});

test('a selection and a search find files like all of theirs', async ({ page }) => {
  await openApp(page, '/');
  const similar = page.getByRole('button', { name: 'Find similar', exact: true });
  await expect(page.getByRole('checkbox', { name: 'Select wave.png' })).toBeVisible();
  await expect(similar).toHaveCount(0);
  await page.getByRole('checkbox', { name: 'Select wave.png' }).click();
  await similar.click();
  await expect.poll(() => query(page)).toBe('@similar_to:file_one');
  await expect(page.getByText('1 selected')).toHaveCount(0);

  await page.goto('/?q=animal+cat');
  await similar.click();
  await expect.poll(() => query(page)).toBe('"@similar_to_search:animal cat" -(animal cat)');
  await expect(page.getByText('Best matches first')).toBeVisible();
  await expect(page.locator('.searchbar-similar-query')).toHaveText('animal cat');
  await expect(similar).toHaveCount(0);
});

test('without smart search there is no sign of it', async ({ page }) => {
  await openApp(page, '/', { capabilities: [] });
  await page.getByRole('button', { name: 'Preview wave.png' }).click();
  await expect(page.locator('.lightbox-rail')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Find similar' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Smart search' })).toHaveCount(0);
});

test('the settings show how far it is', async ({ page }) => {
  await openApp(page, '/settings');
  await expect(page.getByText(/Downloading the model: .* of /)).toBeVisible();
});

test.describe('the question whether to use smart search', () => {
  async function openUnanswered(page: Page, theme = 'default') {
    await openApp(page, '/', { ui_theme: theme, capabilities: ['smart_search_offer'] });
    const answers: unknown[] = [];
    await page.route('**/api/v1/settings', async (route) => {
      const { changes } = route.request().postDataJSON();
      answers.push(...changes);
      await page.route('**/api/v1/ui-config', (config) => config.fulfill({ json: { ui_theme: theme, capabilities: changes[0].value ? ['smart_search'] : [] } }));
      await route.fulfill({ json: { policy: 'prefer_ui', settings: [] } });
    });
    return answers;
  }
  const offer = (page: Page) => page.getByRole('group', { name: 'Smart search' });

  test('appears with the focus and stays out of the way of typing', async ({ page }) => {
    await openUnanswered(page);
    const input = page.getByLabel('Search library');
    await expect(input).toBeVisible();
    await expect(offer(page)).toHaveCount(0);
    await input.focus();
    await expect(offer(page)).toBeVisible();
    await page.keyboard.type('a');
    await expect(offer(page)).toHaveCount(0);
    await page.keyboard.press('Backspace');
    await expect(offer(page)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(offer(page)).toHaveCount(0);
    await input.focus();
    await page.getByText('Saved searches', { exact: true }).click();
    await expect(offer(page)).toHaveCount(0);
  });

  test('yes shows the progress and the switch', async ({ page }) => {
    const answers = await openUnanswered(page);
    await page.getByLabel('Search library').focus();
    // Reachable without a mouse.
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: 'Turn on' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(offer(page).getByText(/Downloading the model: .* of /)).toBeVisible();
    await expect(page.getByLabel('Search library')).toBeFocused();
    await expect(page.getByRole('button', { name: 'Smart search' })).toBeVisible();
    expect(answers).toEqual([{ name: 'smart_search.enabled', value: true }]);
  });

  test('the progress goes away once it is done', async ({ page }) => {
    await openUnanswered(page);
    const input = page.getByLabel('Search library');
    await input.focus();
    await page.getByRole('button', { name: 'Turn on' }).click();
    await expect(offer(page).getByText(/Downloading the model/)).toBeVisible();
    // Still there while it works.
    await input.blur();
    await expect(offer(page)).toHaveCount(0);
    await input.focus();
    await expect(offer(page).getByText(/Downloading the model/)).toBeVisible();

    await page.route('**/api/v1/smart-search', (route) => route.fulfill({ json: { enabled: true, files: 9, indexed_files: 9, stored_bytes: 1.5e9 } }));
    await expect(offer(page).getByText('Ready, 9 files indexed')).toBeVisible();
    await input.blur();
    await input.focus();
    await expect(input).toBeFocused();
    await expect(offer(page)).toHaveCount(0);
  });

  test('no is stored and not asked again', async ({ page }) => {
    const answers = await openUnanswered(page, 'booru-light');
    const input = page.getByLabel('Search library');
    await input.focus();
    await page.getByRole('button', { name: 'No thanks' }).click();
    await expect(offer(page)).toHaveCount(0);
    expect(answers).toEqual([{ name: 'smart_search.enabled', value: false }]);
    await page.getByRole('heading', { name: 'Library' }).click();
    await input.focus();
    await expect(offer(page)).toHaveCount(0);
  });
});

test('turning it off offers to delete what it has stored', async ({ page }) => {
  await openApp(page, '/settings');
  let on = true;
  let stored = 1.5e9;
  const setting = () => ({ policy: 'prefer_ui', settings: [{ name: 'smart_search.enabled', label: 'Smart search', description: '', group: 'Library', type: 'bool', value: on, fallback: false, stored: true }] });
  await page.route('**/api/v1/settings', (route) => {
    if (route.request().method() === 'PATCH') on = route.request().postDataJSON().changes[0].value;
    return route.fulfill({ json: setting() });
  });
  await page.route('**/api/v1/smart-search', (route) => {
    if (route.request().method() === 'DELETE') stored = 0;
    return route.fulfill({ json: { enabled: on, files: 9, indexed_files: stored ? 9 : 0, stored_bytes: stored } });
  });
  await page.reload();
  await expect(page.getByText('Ready, 9 files indexed')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Delete them' })).toHaveCount(0);
  await page.getByRole('switch', { name: 'Smart search' }).click();
  await expect(page.getByText('take up 1.4 GB')).toBeVisible();
  await page.getByRole('button', { name: 'Delete them' }).click();
  await expect(page.getByRole('button', { name: 'Delete them' })).toHaveCount(0);
  expect(stored).toBe(0);
});

test('indexing that was canceled can be continued', async ({ page }) => {
  await openApp(page, '/settings');
  let running = false;
  await page.route('**/api/v1/smart-search', (route) => route.fulfill({ json: {
    enabled: true, files: 262, indexed_files: 120, stored_bytes: 1.5e9,
    ...(running
      ? { activity: 'indexing', work: { stage: 'Indexing', unit: 'files', done: 0, total: 142, failed: 0 } }
      : { stopped: true })
  } }));
  await page.route('**/api/v1/maintenance-jobs/smart-search', (route) => {
    running = true;
    return route.fulfill({ status: 202, json: { created: true, job: { id: 'smart-search', name: 'Index for smart search', description: '', running: true, stopped: false } } });
  });
  await page.reload();
  await expect(page.getByText('Stopped, 120 of 262 files indexed')).toBeVisible();
  await page.getByRole('button', { name: 'Continue' }).click();
  await expect(page.getByText('Indexing: 0 of 142 files')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Continue' })).toHaveCount(0);
});

for (const theme of ['default', 'booru-dark']) {
  test(`d focuses the search bar unless it downloads something (${theme})`, async ({ page }) => {
    await openApp(page, '/', { ui_theme: theme, capabilities: [] });
    await page.route('**/api/v1/files/file_one/download', (route) => route.fulfill({ headers: { 'content-disposition': 'attachment; filename=wave.png' }, body: 'x' }));
    const input = page.getByLabel('Search library');
    const thumbnail = page.getByRole('button', { name: 'Preview wave.png' });
    await expect(thumbnail).toBeVisible();
    await page.keyboard.press('d');
    await expect(input).toBeFocused();
    await expect(input).toHaveValue('');
    await page.keyboard.type('d');
    await expect(input).toHaveValue('d');
    await input.fill('');

    // The cursor on a file does not count.
    let tickets = 0;
    page.on('request', (request) => { if (request.url().includes('/file-downloads')) tickets++; });
    await thumbnail.focus();
    await page.keyboard.press('d');
    await expect(input).toBeFocused();

    // The viewer downloads its file. After leaving it, the cursor is on that file.
    await thumbnail.click();
    await expect(page.getByRole('dialog')).toBeVisible();
    const download = page.waitForEvent('download');
    await page.keyboard.press('d');
    await download;
    await expect(input).not.toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.keyboard.press('d');
    await expect(input).toBeFocused();
    await expect(input).toHaveValue('');
    expect(tickets).toBe(0);

    // A selection is downloaded.
    await thumbnail.focus();
    await page.keyboard.press('Space');
    await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
    const ticket = page.waitForRequest('**/api/v1/file-downloads');
    await page.keyboard.press('d');
    await ticket;
    await expect(input).not.toBeFocused();
  });
}
