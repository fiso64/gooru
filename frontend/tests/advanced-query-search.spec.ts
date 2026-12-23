import { expect, test, type Page } from '@playwright/test';

const session = {
  user: { id: 'usr_test', username: 'mac', role: 'admin' },
  capabilities: { upload: true, tag: true, delete: true, admin: true },
  csrf_token: 'csrf-one'
};

type SavedSearch = { id: string; name: string; query: string; sort: string; order: string };

async function mockApp(page: Page, theme: 'default' | 'booru-dark', saved: SavedSearch[] = []) {
  const fileQueries: string[] = [];
  const createdQueries: string[] = [];

  await page.route('**/api/v1/ui-config', async (route) => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify({ ui_theme: theme, grid_size: 180, grid_type: 'fit', pagination_mode: 'paged', items_per_page: 50, capabilities: [] })
  }));
  await page.route('**/api/v1/auth/me', async (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify(session) }));
  await page.route('**/api/v1/jobs', async (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ items: [] }) }));
  await page.route('**/api/v1/saved-searches', async (route) => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON() as Omit<SavedSearch, 'id'>;
      createdQueries.push(body.query);
      const created = { ...body, id: `saved-${saved.length + 1}` };
      saved.push(created);
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(created) });
      return;
    }
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ items: saved }) });
  });
  await page.route('**/api/v1/upload-targets', async (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ items: [] }) }));
  await page.route('**/api/v1/tags?**', async (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ tags: [] }) }));
  await page.route('**/api/v1/search/suggestions?**', async (route) => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify({ items: [], meta_tags: [] })
  }));
  await page.route('**/api/v1/files?**', async (route) => {
    fileQueries.push(new URL(route.request().url()).searchParams.get('query') ?? '');
    await route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ files: [], total_count: 0, library_count: 0, facets: { kind: [] } })
    });
  });

  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Library' })).toBeVisible();
  return { fileQueries, createdQueries };
}

function pillLabels(page: Page) {
  return page.locator('.searchbar').locator('.searchbar-pill .x, .searchbar-op').evaluateAll((nodes) =>
    nodes.map((node) => node.getAttribute('aria-label'))
  );
}

test('token search bar builds grouped OR queries and saves them', async ({ page }) => {
  const { fileQueries, createdQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');

  await search.click();
  await search.pressSequentially('(cat|dog');
  // `(` auto-closes, so the group is complete while its contents are typed.
  await expect(page.locator('.searchbar-op')).toHaveText(['(', '|', ')']);
  await search.pressSequentially(')-work');
  await search.press('Enter');

  await expect.poll(() => pillLabels(page)).toEqual(['Remove group', 'Remove cat', 'Remove OR', 'Remove dog', 'Remove group', 'Remove -work']);
  await expect.poll(() => fileQueries.at(-1)).toBe('(cat | dog) -work');

  // Removing a parenthesis drops its partner and keeps the contents.
  await page.locator('.searchbar-op-close').click();
  await expect.poll(() => fileQueries.at(-1)).toBe('cat | dog -work');

  await search.click();
  await search.press('Backspace'); // -work
  await search.press('Backspace'); // dog
  await search.pressSequentially('-(bird|fish');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('cat | -(bird | fish)');
  await expect(page.locator('.searchbar-op.neg')).toHaveText(['−(', ')']);

  await page.getByRole('button', { name: 'Save current search' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Name').fill('Pets');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect.poll(() => createdQueries).toEqual(['cat | -(bird | fish)']);
  await expect(dialog).toBeHidden();

  await page.getByRole('button', { name: 'Clear search' }).click();
  await expect(page.locator('.searchbar-pill, .searchbar-op')).toHaveCount(0);
  // Both queries were fetched before, so the results come from cache: assert on the bar.
  await page.getByRole('button', { name: 'Pets', exact: true }).click();
  await expect.poll(() => pillLabels(page)).toEqual(['Remove cat', 'Remove OR', 'Remove group', 'Remove bird', 'Remove OR', 'Remove fish', 'Remove group']);
});

test('tokens can be inserted between existing pills', async ({ page }) => {
  const { fileQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');

  await search.click();
  await search.pressSequentially('a b');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('a b');
  await search.press('ArrowLeft');
  await search.pressSequentially('|c');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('a | c b');
});

test('ctrl+backspace removes operator pills as well as tags', async ({ page }) => {
  const { fileQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');

  await search.click();
  await search.pressSequentially('a (b|c');
  await search.press('Enter');
  await search.press('ArrowRight'); // step out of the group
  await expect.poll(() => fileQueries.at(-1)).toBe('a (b | c)');
  await search.press('Control+Backspace'); // the group's ")" with its "("
  await expect.poll(() => fileQueries.at(-1)).toBe('a b | c');
  await search.press('Control+Backspace'); // c
  await search.press('Control+Backspace'); // |
  await expect.poll(() => fileQueries.at(-1)).toBe('a b');
  await expect(page.locator('.searchbar-op')).toHaveCount(0);
});

test('selected pills are wrapped by ( and removed together', async ({ page }) => {
  const { fileQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');

  await search.click();
  await search.pressSequentially('a b c');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('a b c');

  // Keyboard: select the last two pills and wrap them.
  await search.press('Shift+ArrowLeft');
  await search.press('Shift+ArrowLeft');
  await expect(page.locator('.searchbar-pill.is-selected')).toHaveCount(2);
  await search.pressSequentially('(');
  await expect.poll(() => fileQueries.at(-1)).toBe('a (b c)');
  await expect(page.locator('.is-selected')).toHaveCount(0);

  // Mouse: drag from the input leftwards across pills, then type `(`. The range grows to keep the group whole.
  const pill = async (text: string) => (await page.locator('.searchbar-pill').filter({ hasText: text }).first().boundingBox())!;
  const drag = async (from: { x: number; y: number }, to: { x: number; y: number }) => {
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    await page.mouse.move(to.x, to.y, { steps: 8 });
    await page.mouse.up();
  };
  const input = (await search.boundingBox())!;
  const pillA = await pill('a');
  await drag({ x: input.x + 40, y: input.y + input.height / 2 }, { x: pillA.x + 2, y: pillA.y + pillA.height / 2 });
  await expect(page.locator('.is-selected')).toHaveCount(5); // a ( b c )
  await expect(search).toBeFocused();
  await page.keyboard.press('(');
  await expect.poll(() => fileQueries.at(-1)).toBe('(a (b c))');

  // Dragging from a pill's remove button selects instead of removing.
  const pillB = await pill('b');
  const pillC = await pill('c');
  await drag({ x: pillC.x + pillC.width - 8, y: pillC.y + pillC.height / 2 }, { x: pillB.x + 2, y: pillB.y + pillB.height / 2 });
  await expect(page.locator('.searchbar-pill.is-selected')).toHaveCount(2);
  await page.keyboard.press('Backspace');
  await expect.poll(() => fileQueries.at(-1)).toBe('(a)');

  // A plain click places the cursor between pills, as in text.
  const pillA2 = await pill('a');
  await page.mouse.click(pillA2.x + 2, pillA2.y + pillA2.height / 2);
  await page.keyboard.type('z');
  await page.keyboard.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('(z a)');

  // Select all and delete.
  await search.press('Control+a');
  await search.press('Backspace');
  await expect(page.locator('.searchbar-pill, .searchbar-op')).toHaveCount(0);
});

test('a minus typed before a tag or group excludes it when the cursor leaves', async ({ page }) => {
  const { fileQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');
  await search.click();
  await search.pressSequentially('a b (c | d');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('a b (c | d)');

  // Moving on, past the group.
  await search.press('Home');
  await search.press('ArrowRight');
  await search.press('ArrowRight');
  await search.pressSequentially('-');
  await search.press('ArrowRight');
  await expect.poll(() => fileQueries.at(-1)).toBe('a b -(c | d)');
  await expect(search).toHaveValue('');

  // Leaving the search bar.
  await search.press('Home');
  await search.pressSequentially('-');
  await search.blur();
  await expect.poll(() => fileQueries.at(-1)).toBe('-a b -(c | d)');

  // Clicking elsewhere in the bar.
  await search.click();
  await search.press('Home');
  await search.press('ArrowRight');
  await search.pressSequentially('-');
  const last = (await page.locator('.searchbar-op').last().boundingBox())!;
  await page.mouse.click(last.x + last.width - 2, last.y + last.height / 2 );
  await expect.poll(() => fileQueries).toContain('-a -b -(c | d)');

  // A completion chosen after the minus is added instead.
  await page.route('**/api/v1/search/suggestions?**', async (route) => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify({ items: [], meta_tags: [{ name: 'tagged', syntax: '@tagged', hint: 'has tags', requires_value: false }] })
  }));
  await page.keyboard.press('Control+a');
  await page.keyboard.press('Backspace');
  await search.pressSequentially('e');
  await search.press('Enter');
  await search.press('Home');
  await search.pressSequentially('-');
  await page.getByRole('option', { name: /@tagged/ }).click();
  await expect.poll(() => fileQueries.at(-1)).toBe('-@tagged e');

  // Escape drops the minus.
  await page.keyboard.press('Control+a');
  await page.keyboard.press('Backspace');
  await search.pressSequentially('e');
  await search.press('Enter');
  await search.press('Home');
  await search.pressSequentially('-');
  await search.press('Escape');
  await expect(search).toHaveValue('');
  await expect(page.locator('.searchbar-pill.neg')).toHaveCount(0);
});

test('selecting an excluded tag is visible', async ({ page }) => {
  await mockApp(page, 'default');
  const search = page.getByLabel('Search library');
  await search.click();
  await search.pressSequentially('a -b');
  await search.press('Enter');
  const pill = page.locator('.searchbar-pill.neg');
  const background = () => pill.evaluate((element) => getComputedStyle(element).backgroundColor);
  const before = await background();
  await search.press('Shift+ArrowLeft');
  await expect(pill).toHaveClass(/is-selected/);
  expect(await background()).not.toBe(before);
});

test('ctrl+arrows move between pills and ctrl+shift+arrows select them', async ({ page }) => {
  const { fileQueries } = await mockApp(page, 'default');
  const search = page.getByLabel('Search library');

  await search.click();
  await search.pressSequentially('a b c');
  await search.press('Enter');
  await search.press('Control+ArrowLeft');
  await search.press('Control+ArrowLeft');
  await search.pressSequentially('x');
  await search.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('a x b c');

  await search.press('Control+Shift+ArrowRight');
  await search.press('Control+Shift+ArrowRight');
  await expect(page.locator('.searchbar-pill.is-selected')).toHaveText([/b/, /c/]);
  await search.press('Control+Shift+ArrowLeft');
  await expect(page.locator('.searchbar-pill.is-selected')).toHaveText([/b/]);
  await search.pressSequentially('(');
  await expect.poll(() => fileQueries.at(-1)).toBe('a x (b) c');

  // With text typed, Ctrl+arrows stay native word motion inside the draft.
  await search.pressSequentially('foo bar');
  await search.press('Control+ArrowLeft');
  await search.pressSequentially('z');
  await expect(search).toHaveValue('foo zbar');
});

test('booru text search highlights operators and auto-pairs parentheses', async ({ page }) => {
  const saved = [{ id: 'saved-1', name: 'Pets', query: '(cat | dog) -work', sort: 'added', order: 'desc' }];
  const { fileQueries } = await mockApp(page, 'booru-dark', saved);
  const input = page.locator('.booru-sidebar .searchbar-input');

  await input.click();
  await input.pressSequentially('(');
  await expect(input).toHaveValue('()');
  await input.press('Backspace');
  await expect(input).toHaveValue('');

  await input.pressSequentially('(cat | dog) -work');
  await expect(input).toHaveValue('(cat | dog) -work');
  await input.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('(cat | dog) -work');

  const highlight = page.locator('.booru-sidebar .searchbar-highlight');
  await expect(highlight).toHaveText('(cat | dog) -work');
  await expect(highlight.locator('.qh-op')).toHaveText(['(', '|', ')']);
  await expect(highlight.locator('.qh-neg')).toHaveText('-');
  await expect(input).toHaveCSS('color', 'rgba(0, 0, 0, 0)');
  // Overlay and input share metrics, so the highlighted text sits where the caret does.
  const [inputBox, textBox] = await Promise.all([input.boundingBox(), highlight.locator('> span').boundingBox()]);
  expect(Math.abs((inputBox?.x ?? 0) - (textBox?.x ?? 1))).toBeLessThan(1);

  // `(` over a selection wraps it.
  await input.press('Control+A');
  await input.pressSequentially('(');
  await expect(input).toHaveValue('((cat | dog) -work)');

  await input.fill('');
  await input.pressSequentially('(a');
  await expect(highlight.locator('.qh-unmatched')).toHaveCount(0);
  await expect(input).toHaveValue('(a)');
  await input.press('Enter');
  await expect.poll(() => fileQueries.at(-1)).toBe('(a)');

  await page.locator('.booru-sidebar').getByRole('button', { name: 'Pets', exact: true }).click();
  await expect(input).toHaveValue('(cat | dog) -work');
  await expect(highlight.locator('.qh-op')).toHaveText(['(', '|', ')']);
});

test('an invalid search is reported at once, and a failing server is asked again', async ({ page }) => {
  await mockApp(page, 'default');
  const requests: string[] = [];
  await page.route('**/api/v1/files?**', (route) => {
    const query = new URL(route.request().url()).searchParams.get('query') ?? '';
    requests.push(query);
    return query === '@cat'
      ? route.fulfill({ status: 400, json: { error: { code: 'invalid_query', message: 'unsupported meta-tag @cat' } } })
      : route.fulfill({ status: 503, json: { error: { code: 'service_unavailable', message: 'busy' } } });
  });
  const search = page.getByLabel('Search library');
  await search.fill('@cat');
  await search.press('Enter');
  await expect(page.getByText('unsupported meta-tag @cat')).toBeVisible({ timeout: 900 });

  await search.press('Backspace');
  await search.fill('dog');
  await search.press('Enter');
  await expect.poll(() => requests.filter((query) => query === 'dog').length).toBeGreaterThan(1);
});
