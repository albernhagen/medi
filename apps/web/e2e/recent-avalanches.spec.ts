// "Recent reports nearby" in a real browser (MEDI-693, MEDI-764): the switch through Next.js's own server
// action, and the block's fit at 360 px and on a desktop, light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { addHiddenCopy } from "./hidden-copy";
import { keepInside } from "./outside-hosts";

const US = "/forecast?latitude=37.8989&longitude=-107.7128&view=avalanche";
const CANADA = "/forecast?latitude=51.3012&longitude=-117.5203&view=avalanche";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

const block = (page: Page) => page.getByRole("region", { name: "Recent reports nearby" });
const days = (page: Page, count: number) =>
  block(page).getByRole("button", { name: `${count} days` });

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenTheBlockIn_${colorScheme}_WhenTheRangeChanges_ThenOnlyItReloadsAndNothingScrollsSideways`, async ({
    page,
  }, testInfo) => {
    await page.emulateMedia({ colorScheme });
    await page.goto(US);
    await expect(block(page)).toContainText("6 avalanches reported within 31 miles");
    await expect(block(page)).toContainText("match today's persistent slab problem.");
    await expect(block(page)).toContainText("1 noted cracking and 1 noted collapsing.");
    await expect(block(page)).toContainText("location approximate");
    await expect(block(page)).toContainText(
      /Colorado Avalanche Information Center reports read \w{3}, \w{3} \d+, \d+:\d\d [AP]M/,
    );
    // A long report's first lines, and all of it after "Show more".
    const end = block(page).getByText("before the afternoon wind picked up.");
    await expect(end).toBeHidden();
    await block(page).getByText("Show more").first().click();
    await expect(end).toBeVisible();
    await expect(block(page).getByText("Show less").first()).toBeVisible();
    const fits = async (name: string) => {
      const wide = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth,
      );
      expect(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
      const file = `${name}${colorScheme === "dark" ? "-dark" : ""}-${testInfo.project.name}.png`;
      const saved = testInfo.outputPath(file);
      await block(page).screenshot({ path: saved });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, file));
    };
    await fits("recent-avalanches");

    // A mark on the rest of the page, which a reload of the page would lose.
    // By role, which leaves out the hidden copy React keeps of a part that streams in. The mark waits for
    // the forecast, which takes the loading line's place.
    const danger = page.getByRole("region", { name: "Avalanche danger" });
    await expect(danger).toContainText("Colorado Avalanche Information Center");
    await danger.evaluate((section) => section.setAttribute("data-mark", "kept"));
    await days(page, 30).click();
    await expect(block(page)).toContainText("8 avalanches reported within 31 miles");
    await expect(block(page)).toContainText("in the last 30 days");
    await expect(danger).toHaveAttribute("data-mark", "kept");
    await block(page).getByText("Show all 8", { exact: true }).click();
    await expect(
      block(page).getByRole("link", { name: /^Original report for the avalanche/ }),
    ).toHaveCount(8);
    await fits("recent-avalanches-30");
  });
}

test("GivenACanadianPoint_ThenItsPublicReportsShowOnceWithEveryField", async ({
  page,
}, testInfo) => {
  await page.goto(CANADA);
  await expect(block(page)).toContainText("2 field reports within 31 miles");
  await expect(page.getByRole("heading", { name: "Tree skiing near the pass" })).toHaveCount(1);
  await expect(block(page)).toContainText("Selkirks. Skiing.");
  await expect(block(page)).toContainText("Signs of instability: Whumpfing, Shooting cracks.");
  await expect(page.getByRole("region", { name: "Public reports nearby" })).toHaveCount(0);
  await block(page).screenshot({ path: testInfo.outputPath("recent-reports-canada.png") });
  await days(page, 30).click();
  await expect(block(page)).toContainText("3 field reports within 31 miles");
  await expect(block(page)).toContainText("Selkirks. Skiing.");
});

test("GivenHiddenCopiesOfTheBlocks_ThenTheTestsReadTheOnesOnScreen", async ({ page }) => {
  await page.goto(US);
  const danger = page.getByRole("region", { name: "Avalanche danger" });
  await expect(danger).toContainText("Colorado Avalanche Information Center");
  await expect(block(page)).toContainText("6 avalanches reported within 31 miles");
  await addHiddenCopy(danger);
  await addHiddenCopy(block(page));
  await expect(danger).toContainText("Colorado Avalanche Information Center");
  await expect(block(page)).toContainText("6 avalanches reported within 31 miles");
});

test("GivenSeeOnTheMap_WhenPressed_ThenThisAreasMapsTabShowsWithAvalanchesOn", async ({
  page,
}, testInfo) => {
  await page.goto(US);
  await block(page).getByRole("link", { name: "See on the map" }).click();
  await expect(page).toHaveURL(/\/forecast\?.*view=maps#maps$/);
  // React keeps a hidden copy of a part that streams in until it is in its place.
  const map = page.locator("#nearby-map .map-frame:visible");
  await expect(map).toHaveAttribute("data-base", "ready");
  await expect(page.getByRole("checkbox", { name: "Avalanches" })).toBeChecked();
  await expect(page.locator(".avalanche-status:visible")).toContainText("in the last 30 days");
  await page.screenshot({ path: testInfo.outputPath("see-on-the-map.png") });
});
