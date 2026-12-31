import type { Locator } from "@playwright/test";

/**
 * Scrolls to a map, and says whether it could. Playwright waits for a hidden one to show, by default
 * until the whole test is out of time, so this gives up early enough to save the screenshot.
 */
export async function scrollToMap(
  frame: Pick<Locator, "scrollIntoViewIfNeeded">,
): Promise<boolean> {
  try {
    await frame.scrollIntoViewIfNeeded({ timeout: 5_000 });
    return true;
  } catch {
    return false;
  }
}
