// The Areas map's Avalanches layer in a real browser (MEDI-695): real presses on MapLibre's dots, one
// request once the map is still, and the fit of the sheet and the card at 360 px, light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { addHiddenCopy } from "./hidden-copy";
import { keepInside } from "./outside-hosts";

/** "See on the map" at Red Mountain Pass: 3 degrees across, with the layer on. */
const POINT = { latitude: 37.8989, longitude: -107.7128 };
const SEE_ON_THE_MAP = `/areas?latitude=${POINT.latitude}&longitude=${POINT.longitude}`;
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

const frame = (page: Page) => page.locator(".map-frame:visible");
// Visible: React keeps a hidden copy of a part that streams in until it is in its place.
const status = (page: Page) => page.locator(".avalanche-status:visible");
const pattern = (page: Page) => page.getByRole("region", { name: "Avalanche pattern" });
const card = (page: Page) => page.getByRole("region", { name: "Selected avalanche" });
const sheet = (page: Page) => page.getByRole("region", { name: "Filter avalanches" });

/** The queries the page sends to Medi's own route. */
function asked(page: Page): URLSearchParams[] {
  const queries: URLSearchParams[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname === "/areas/avalanches") queries.push(url.searchParams);
  });
  return queries;
}

/** Presses the map where a point is drawn: the view opens round POINT, 3 degrees across the shorter side. */
async function pressAt(page: Page, latitude: number, longitude: number) {
  const box = (await frame(page).boundingBox())!;
  const perDegree = Math.min(box.width, box.height) / 3;
  const north = (degrees: number) =>
    (Math.log(Math.tan(Math.PI / 4 + (degrees * Math.PI) / 360)) * 180) / Math.PI;
  await page.mouse.click(
    box.x + box.width / 2 + (longitude - POINT.longitude) * perDegree,
    box.y + box.height / 2 - (north(latitude) - north(POINT.latitude)) * perDegree,
  );
}

async function save(page: Page, name: string, testInfo: TestInfo) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect.soft(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
  const file = `${name}-${testInfo.project.name}.png`;
  const saved = testInfo.outputPath(file);
  await page.screenshot({ path: saved });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

for (const colorScheme of ["light", "dark"] as const) {
  const suffix = colorScheme === "dark" ? "-dark" : "";
  test(`GivenSeeOnTheMapIn_${colorScheme}_ThenDotsPatternFiltersAndTheCard`, async ({
    page,
  }, testInfo) => {
    const phone = testInfo.project.name === "phone";
    const errors: string[] = [];
    page.on("console", (message) => message.type() === "error" && errors.push(message.text()));
    const queries = asked(page);
    await page.emulateMedia({ colorScheme });
    await page.goto(SEE_ON_THE_MAP);
    await expect(frame(page)).toHaveAttribute("data-base", "ready");
    await expect(page.getByRole("checkbox", { name: "Avalanches" })).toBeChecked();
    await expect(status(page)).toContainText("5 avalanches reported in this view");
    expect(queries).toHaveLength(1);
    await save(page, `avalanche-layer${suffix}`, testInfo);
    await pattern(page).getByText("By month").scrollIntoViewIfNeeded();
    await save(page, `avalanche-layer-pattern${suffix}`, testInfo);

    const filters = page.getByRole("button", { name: /^Filters/ });
    if (phone) {
      await expect(sheet(page)).toBeHidden();
      await filters.click();
    } else {
      await expect(filters).toBeHidden();
    }
    await expect(sheet(page)).toBeVisible();
    await page.getByRole("combobox", { name: "Smallest size" }).selectOption("Size 2 and up");
    await expect(status(page)).toContainText("3 avalanches reported in this view");
    await save(page, `avalanche-layer-filters${suffix}`, testInfo);

    if (!phone) await frame(page).scrollIntoViewIfNeeded();
    await pressAt(page, 37.82, -107.82);
    await expect(card(page)).toContainText("Wind slab");
    await expect(card(page)).toContainText("cracked <b>wide</b> on the third turn.");
    await expect(card(page).getByRole("link", { name: "Original report" })).toHaveAttribute(
      "href",
      "https://avalanche.state.co.us/invented/2",
    );
    if (phone) await expect(sheet(page)).toBeHidden();
    await save(page, `avalanche-layer-card${suffix}`, testInfo);
    for (const button of await card(page).getByRole("button").all()) {
      expect.soft((await button.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
    await card(page).getByRole("button", { name: "Close" }).click();
    await expect(card(page)).toHaveCount(0);
    await expect(status(page)).toContainText("3 avalanches reported in this view");
    if (phone) await expect(sheet(page)).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test("GivenEverySeason_WhenACircleIsPressed_ThenTheMapComesCloserAndAsksAgainOnce", async ({
  page,
}, testInfo) => {
  const queries = asked(page);
  await page.goto(SEE_ON_THE_MAP);
  await expect(status(page)).toContainText("5 avalanches reported");
  await page.getByRole("combobox", { name: "Time range" }).selectOption("All seasons");
  await expect(status(page)).toContainText("1,842 avalanches reported in this view in all seasons");
  await save(page, "avalanche-layer-groups", testInfo);
  expect(queries).toHaveLength(2);
  // Beside the saved area's pin, which the circle is drawn round.
  await pressAt(page, 38.05, -107.58);
  await expect(pattern(page)).toContainText("List of these avalanches");
  expect(queries).toHaveLength(3);
  await page.getByText("List of these avalanches").click();
  await pattern(page)
    .getByRole("button", { name: /triggered by a person/ })
    .first()
    .click();
  await expect(card(page).getByRole("button", { name: "Next here (1 of 2)" })).toBeVisible();
});

test("GivenAreasOpens_ThenTheLayerIsOff_AndNothingIsAskedUntilItIsTurnedOn", async ({
  page,
}, testInfo) => {
  const queries = asked(page);
  await page.goto("/areas");
  if (testInfo.project.name === "phone") {
    await expect(async () => {
      await page.getByRole("button", { name: "Map", exact: true }).click();
      await expect(frame(page)).toBeVisible({ timeout: 1_000 });
    }).toPass();
  }
  await expect(frame(page)).toHaveAttribute("data-base", "ready");
  const layer = page.getByRole("checkbox", { name: "Avalanches" });
  await expect(layer).not.toBeChecked();
  await page.getByRole("button", { name: "Zoom in" }).click();
  await page.waitForTimeout(1_500);
  expect(queries).toHaveLength(0);
  await layer.check();
  // The view is between the two saved areas, one in Colorado and one in British Columbia.
  await expect(status(page)).toContainText("this does not mean none happened.");
  expect(queries).toHaveLength(1);
});

test("GivenAHiddenCopyOfTheLayersPanel_ThenTheStatusReadIsTheOneOnScreen", async ({ page }) => {
  await page.goto(SEE_ON_THE_MAP);
  await expect(status(page)).toContainText("5 avalanches reported in this view");
  // The status line with the block round it.
  await addHiddenCopy(status(page).locator(".."));
  await expect(status(page)).toContainText("5 avalanches reported in this view");
});
