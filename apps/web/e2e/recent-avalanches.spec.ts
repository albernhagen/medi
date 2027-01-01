// "Recent avalanches nearby" in a real browser (MEDI-693): the switch through Next.js's own server action,
// and the block's fit at 360 px and on a desktop, light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const US = "/forecast?latitude=37.8989&longitude=-107.7128&view=avalanche";
const CANADA = "/forecast?latitude=51.3012&longitude=-117.5203&view=avalanche";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

const block = (page: Page) => page.getByRole("region", { name: "Recent avalanches nearby" });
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
    await block(page).getByText("Show all 8").click();
    await expect(block(page).getByRole("link", { name: /^Original report/ })).toHaveCount(8);
    await fits("recent-avalanches-30");
  });
}

test("GivenNothingReported_ThenItSaysSoAbovePublicReports", async ({ page }, testInfo) => {
  await page.goto(CANADA);
  await expect(block(page)).toContainText("this does not mean none happened.");
  const reports = page.getByRole("region", { name: "Public reports nearby" });
  await expect(reports).toContainText("Tree skiing near the pass");
  const [own, theirs] = [await block(page).boundingBox(), await reports.boundingBox()];
  expect(own!.y).toBeLessThan(theirs!.y);
  await block(page).screenshot({ path: testInfo.outputPath("recent-avalanches-none.png") });
  await days(page, 30).click();
  await expect(block(page)).toContainText("1 avalanche reported within 31 miles");
});

test("GivenSeeOnTheMap_WhenPressed_ThenTheAreasMapShowsCentredOnThePoint", async ({
  page,
}, testInfo) => {
  await page.goto(US);
  await block(page).getByRole("link", { name: "See on the map" }).click();
  await expect(page).toHaveURL("/areas?latitude=37.8989&longitude=-107.7128");
  // React keeps a hidden copy of a part that streams in until it is in its place.
  const map = page.locator(".map-frame:visible");
  await expect(map).toHaveAttribute("data-base", "ready");
  await page.screenshot({ path: testInfo.outputPath("see-on-the-map.png") });
});
