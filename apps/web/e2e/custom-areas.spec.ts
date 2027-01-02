// The "Custom" tag and the official places on the Areas map (MEDI-847), at 360 and 1280 px in light and
// dark. Of the stand-in API's two areas, Red Mountain Pass is on an official place and Rogers Pass is a
// custom one.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { addHiddenCopy } from "./hidden-copy";
import { keepInside } from "./outside-hosts";
import { scrollToMap } from "./scroll-to-map";

const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
/** The Areas map with Bluewood in its middle: an official place with no other within 100 miles (places.yaml). */
const AT_BLUEWOOD = "/areas?latitude=46.0825&longitude=-117.8508";

// Visible: React keeps a hidden copy of a part that streams in until it is in its place.
const tag = (page: Page) => page.getByTitle("Only you see this place").filter({ visible: true });
const customRow = (page: Page) =>
  page.locator(".area-name", { hasText: "Custom" }).filter({ visible: true });
const card = (page: Page) => page.getByRole("region", { name: "Selected place" });

async function expectNoSidewaysScroll(page: Page, when: string) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect.soft(wide, `${when} scrolls sideways`).toBeLessThanOrEqual(0);
}

async function save(page: Page, name: string, testInfo: TestInfo) {
  const file = `${name}-${testInfo.project.name}.png`;
  const saved = testInfo.outputPath(file);
  await page.screenshot({ path: saved, fullPage: true });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

/** Puts the longest name an area can have, 60 characters, in the place of a short one. */
const setLongName = (page: Page, selector: string) =>
  page
    .locator(selector)
    .filter({ visible: true })
    .evaluate((element) => {
      element.textContent = "Upper Winterberghuettenabfahrt and the Long North Side Bowls";
    });

/** Shows the map, which a phone has behind a switch, and waits until it has loaded or given up. */
async function readyMap(page: Page, base: "ready" | "failed" = "ready") {
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
  const views = page.getByRole("group", { name: "View" });
  const button = views.getByRole("button", { name: "Map", exact: true });
  if (await views.isVisible()) {
    await expect(async () => {
      await button.click({ timeout: 1_000 });
      await expect(button).toHaveAttribute("aria-pressed", "true", { timeout: 1_000 });
    }).toPass({ timeout: 10_000 });
  }
  const frame = page.locator(".map-frame:visible");
  await expect(frame).toHaveCount(1);
  expect(await scrollToMap(frame)).toBe(true);
  await expect(frame).toHaveAttribute("data-base", base);
  return frame;
}

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

for (const colorScheme of ["light", "dark"] as const) {
  const suffix = colorScheme === "dark" ? "-dark" : "";

  test(`GivenACustomAreaIn_${colorScheme}_ThenItsRowAndHeadingHaveTheTag_AndAnOfficialOneNone`, async ({
    page,
  }, testInfo) => {
    await page.emulateMedia({ colorScheme });
    await page.goto("/areas");
    await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
    await expect(tag(page)).toHaveCount(1);
    await expect(customRow(page)).toHaveText("Rogers Pass Custom");
    await expectNoSidewaysScroll(page, "the table");
    await save(page, `custom-row${suffix}`, testInfo);
    await setLongName(page, ".tagged-name");
    await expectNoSidewaysScroll(page, "a long name in the table");

    await page.goto("/forecast?latitude=51.3012&longitude=-117.5203");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Rogers Pass");
    await expect(tag(page)).toHaveText("Custom");
    await expectNoSidewaysScroll(page, "the area page");
    await save(page, `custom-heading${suffix}`, testInfo);
    await setLongName(page, "h1");
    await expectNoSidewaysScroll(page, "a long name in the heading");
    await save(page, `custom-heading-long${suffix}`, testInfo);

    await page.goto("/forecast?latitude=37.8989&longitude=-107.7128");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Red Mountain Pass");
    await expect(tag(page)).toHaveCount(0);
  });

  test(`GivenTheAreasMapIn_${colorScheme}_WhenAnOfficialPlacesDotIsPressed_ThenItsCardOpens`, async ({
    page,
  }, testInfo) => {
    await page.emulateMedia({ colorScheme });
    await page.goto("/areas");
    await readyMap(page);
    await expect(page.getByText("Small open dots are official places")).toBeVisible();
    await expectNoSidewaysScroll(page, "the map");
    await save(page, `official-dots${suffix}`, testInfo);

    await page.goto(AT_BLUEWOOD);
    const frame = await readyMap(page);
    const { width, height } = (await frame.boundingBox())!;
    await frame.click({ position: { x: width / 2, y: height / 2 } });
    await expect(card(page)).toContainText("Bluewood");
    await expect(card(page).getByRole("link", { name: "Open forecast" })).toBeVisible();
    await expect(card(page).getByRole("button", { name: "Save", exact: true })).toBeVisible();
    await expectNoSidewaysScroll(page, "an official place's card");
    await save(page, `official-card${suffix}`, testInfo);
  });
}

test("GivenAHiddenCopyOfACustomRow_ThenTheTestsReadAndRenameTheOneOnScreen", async ({ page }) => {
  await page.goto("/areas");
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
  await expect(customRow(page)).toHaveText("Rogers Pass Custom");
  await addHiddenCopy(customRow(page));
  await expect(tag(page)).toHaveCount(1);
  await expect(customRow(page)).toHaveText("Rogers Pass Custom");
  await setLongName(page, ".tagged-name");
  await expect(customRow(page)).toContainText("Upper Winterberghuettenabfahrt");
});

test("GivenNoWebGl_WhenADotIsPressed_ThenItsCardOpens_AndTabPassesTheDotsBy", async ({ page }) => {
  await page.addInitScript(() => {
    HTMLCanvasElement.prototype.getContext = () => null;
  });
  await page.goto(AT_BLUEWOOD);
  const frame = await readyMap(page, "failed");
  await expect(frame.locator("svg .map-pin-place").first()).toBeAttached();
  // Only the two saved areas' pins.
  await expect(frame.locator('svg [role=button][tabindex="0"]')).toHaveCount(2);
  await frame.getByRole("button", { name: /^Bluewood,/ }).click();
  await expect(card(page)).toContainText("Bluewood");
});
