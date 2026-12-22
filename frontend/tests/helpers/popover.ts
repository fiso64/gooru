import { expect, type Locator } from '@playwright/test';

/** Expects the button to open and close its popover, starting and ending with it closed. */
export async function expectToggles(button: Locator, popover: Locator) {
  for (let round = 0; round < 2; round += 1) {
    await button.click();
    await expect(popover).toBeVisible();
    await expect(button).toHaveAttribute('aria-expanded', 'true');
    await button.click();
    await expect(popover).toBeHidden();
    await expect(button).toHaveAttribute('aria-expanded', 'false');
  }
  // By keyboard, and closed from outside in between.
  await button.press('Enter');
  await expect(popover).toBeVisible();
  // The left edge has nothing to click, in the sidebar as in the viewer.
  await button.page().mouse.click(2, 400);
  await expect(popover).toBeHidden();
  await button.press('Enter');
  await expect(popover).toBeVisible();
  await button.page().keyboard.press('Escape');
  await expect(popover).toBeHidden();
}
