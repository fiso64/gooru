import type { Page } from '@playwright/test';

/** An empty library. Without this, staging files asks whatever listens on the API port. */
export async function mockUploadMatches(page: Page) {
  await page.route('**/api/v1/upload-matches', (route) => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify({ hashing_strategy: 'partial', sizes: [], files: [] })
  }));
}
