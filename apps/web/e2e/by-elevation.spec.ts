// "By elevation" and the elevation switch in a real browser (MEDI-653): what only the browser's layout
// and Next.js's own navigation show. The stand-in API works the forecast out at any elevation, and
// keeps each made-up session's default, so every test has a session of its own.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const OWN = "11,018 ft";
const HIGH = "12,518 ft";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

async function signIn(context: BrowserContext, baseURL: string, token: string) {
  await keepInside(context, baseURL);
  await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);
}

const table = (page: Page) => page.getByRole("table", { name: "By elevation" });
const strip = (page: Page) => page.getByRole("group", { name: "Charts at" });
const header = (page: Page) => page.getByRole("group", { name: "Forecast at" });
const loaded = (page: Page) => expect(page.getByText(/^Loading\b/)).toHaveCount(0);

async function expectShown(page: Page, feet: string) {
  await expect(strip(page).locator('[aria-pressed="true"]')).toHaveText(feet);
  await expect(table(page).locator('[aria-pressed="true"]')).toContainText(feet);
  // The page itself has moved, not only the buttons: the header's line and the charts' dashed line.
  await expect(page.locator(".head-facts:visible")).toContainText(feet);
  await expect(page.locator(".freezing-label:visible", { hasText: "This point" })).toHaveText(
    `This point, ${feet}`,
  );
}

const sideways = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);

/** A made-up session per test and size, so no test sees another's default. */
const session = (name: string) => `${name}-${test.info().project.name}`;

for (const [colorScheme, many, feet] of [
  ["light", "two", [HIGH, OWN]],
  ["dark", "three", [HIGH, OWN, "9,518 ft"]],
] as const) {
  test(`Given_${many}_ElevationsIn_${colorScheme}_WhenChartsOpens_ThenTheyAreSideBySideAndNothingScrolls`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!, session(`${many}-side-by-side`));
    await page.emulateMedia({ colorScheme });
    await page.goto(`${AREA}&view=charts`);
    await loaded(page);
    await expect(table(page).getByRole("rowheader")).toHaveText(
      feet.map((one) => new RegExp(`^${one}`)),
    );
    // Snow for the next 24 hours at the first two, on one line up and down or across.
    const [high, own] = await Promise.all(
      [0, 1].map((i) => table(page).locator("td.large-reading").nth(i).boundingBox()),
    );
    const phone = testInfo.project.name === "phone";
    if (phone) expect(high!.y).toBeCloseTo(own!.y, 0);
    else expect(high!.x).toBeCloseTo(own!.x, 0);
    // Wind once, across all of them.
    await expect(table(page).getByText("same at all elevations")).toHaveCount(1);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    const small = await page
      .locator(".by-elevation button, .elevation-switch button")
      .evaluateAll((all) =>
        all
          .map((b) => b.getBoundingClientRect())
          .filter((b) => b.width > 0 && (b.height < 44 || b.width < 44)),
      );
    expect(small).toEqual([]);
    const name = `by-elevation${colorScheme === "dark" ? "-dark" : ""}-${testInfo.project.name}.png`;
    const saved = testInfo.outputPath(name);
    await page.screenshot({ path: saved, fullPage: true });
    mkdirSync(SCREENSHOTS, { recursive: true });
    copyFileSync(saved, join(SCREENSHOTS, name));
  });
}

test("GivenTheSwitchOrARow_WhenPressed_ThenTheWholePageMovesAndTheAddressHasIt", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!, session("choose"));
  await page.goto(`${AREA}&view=charts`);
  await loaded(page);
  await expectShown(page, OWN);
  await strip(page).getByRole("button", { name: HIGH }).click();
  await expect(page).toHaveURL(/elevation=12518/);
  await expectShown(page, HIGH);
  // The switch stays in the pinned strip over the charts.
  await page.getByRole("button", { name: /^Snow depth/ }).scrollIntoViewIfNeeded();
  await expect(strip(page)).toBeInViewport();
  // A press on any of an elevation's cells.
  await table(page).locator("td.large-reading").nth(1).click();
  await expect(page).toHaveURL(/elevation=11018/);
  await expectShown(page, OWN);
  // Overview has the same switch in its header, and its readings move too.
  await page.goto(AREA);
  const temperature = page.locator(".now-reading .large-reading").first();
  const before = await temperature.textContent();
  await header(page).getByRole("button", { name: HIGH }).click();
  await expect(page).toHaveURL(/elevation=12518/);
  await expect(page.locator(".head-facts:visible")).toContainText(HIGH);
  await expect(temperature).not.toHaveText(before!);
});

test("GivenMakeDefault_WhenPressed_ThenOnlyTheMarkMovesAndANewVisitOpensOnIt", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!, session("default"));
  await page.goto(`${AREA}&view=charts`);
  await loaded(page);
  await expect(table(page).getByRole("row", { name: /^11,018 ft/ })).toContainText("Default");
  await page.getByRole("button", { name: `Make default for ${HIGH}` }).click();
  await expect(page.getByText(`${HIGH} is now the default.`)).toBeVisible();
  await expect(page.getByRole("button", { name: `Make default for ${OWN}` })).toBeVisible();
  await expect(page.getByText(`${HIGH} is this area's default.`)).toBeVisible();
  // The charts stay where they were.
  await expectShown(page, OWN);
  // Nobody chose that elevation, so the Forecast tab follows the new default.
  await expect(page).toHaveURL(/elevation=11018/);
  const kept = await page.evaluate(() => localStorage.getItem("medi.lastForecast"));
  expect(JSON.parse(kept!)).toMatchObject({ area: "red-mountain-pass", elevation: null });
  await page.reload();
  await loaded(page);
  await expect(page.getByText(`${HIGH} is this area's default.`)).toBeVisible();
  await expectShown(page, OWN);
  await page.goto(`${AREA}&view=charts`);
  await expectShown(page, HIGH);
  // An elevation the area doesn't follow opens the default too.
  await page.goto(`${AREA}&view=charts&elevation=9000`);
  await expectShown(page, HIGH);
});

test("GivenTheApiFails_WhenMakeDefaultIsPressed_ThenTheOldDefaultStaysAndTheOtherElevationIsDashes", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!, "no-elevations");
  await page.goto(`${AREA}&view=charts`);
  await loaded(page);
  const [high, own] = [0, 1].map((i) => table(page).locator("td.large-reading").nth(i));
  await expect(high!).toContainText("no data");
  await expect(own!).toContainText(/inch/);
  await expect(page.getByText(`The forecast for ${HIGH} didn't load.`)).toBeVisible();
  await page.getByRole("button", { name: `Make default for ${HIGH}` }).click();
  await expect(page.getByText(`Medi couldn't confirm that ${HIGH} is now`)).toBeVisible();
  await expect(page.getByText(`${OWN} is this area's default.`)).toBeVisible();
});
