import { describe, expect, it } from "vitest";
import { scrollToMap } from "./scroll-to-map";

describe("scrollToMap", () => {
  it("GivenAMapThatNeverShows_WhenScrolledTo_ThenItGivesUpAndSaysSo", async () => {
    // Like Playwright: it waits for the map to show, for ever unless the call has a time limit.
    const hidden = {
      scrollIntoViewIfNeeded: ({ timeout }: { timeout?: number } = {}) =>
        timeout
          ? Promise.reject(new Error(`Timeout ${timeout}ms exceeded.`))
          : new Promise<void>(() => {}),
    };
    expect(await scrollToMap(hidden)).toBe(false);
  });

  it("GivenAMapOnThePage_WhenScrolledTo_ThenItSaysSo", async () => {
    expect(await scrollToMap({ scrollIntoViewIfNeeded: () => Promise.resolve() })).toBe(true);
  });
});
