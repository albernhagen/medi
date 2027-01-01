import type { Locator } from "@playwright/test";

/**
 * Puts a second copy of a block in the page, inside a hidden element, as React does while a streamed
 * part arrives (MEDI-931). A locator by id or class needs `:visible` to still match only one.
 */
export function addHiddenCopy(block: Locator): Promise<void> {
  return block.evaluate((element) => {
    const holder = document.createElement("div");
    holder.hidden = true;
    holder.append(element.cloneNode(true));
    document.body.append(holder);
  });
}
