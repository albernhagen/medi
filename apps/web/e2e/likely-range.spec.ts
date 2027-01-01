// The likely range's words, explainer and "Try again" in a real browser (MEDI-654): what only the
// browser's layout, its storage and Next.js's server actions show. The stand-in API fails the range
// once for each made-up session, so every test has a session of its own.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const CHARTS = "/forecast?latitude=37.8989&longitude=-107.7128&view=charts";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
const ERROR = "Couldn't load the likely range.";

const sideways = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
const loaded = (page: Page) => expect(page.getByText(/^Loading\b/)).toHaveCount(0);
const explainer = (page: Page) => page.getByText(/^Each weather model is run about 20 to 50 times/);

/** Parts of the new text wider than their own box, which the page would cut. */
const clipped = (page: Page) =>
  page
    .locator(".range-status *, .range-help *:not(option), .chance-label")
    .evaluateAll((all) =>
      all
        .filter((part) => part.clientWidth > 1 && part.scrollWidth > part.clientWidth + 1)
        .map((part) => part.textContent),
    );

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenTheRangeFails_In_${colorScheme}_WhenTryAgainIsPressed_ThenItShowsWithItsExplainer`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    const size = testInfo.project.name;
    const save = async (name: string) => {
      const file = `${name}${colorScheme === "dark" ? "-dark" : ""}-${size}.png`;
      const saved = testInfo.outputPath(file);
      await page.screenshot({ path: saved, fullPage: true });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, file));
    };
    await keepInside(context, baseURL!);
    const token = `range-fails-once-${colorScheme}-${size}-${testInfo.repeatEachIndex}-${testInfo.retry}`;
    await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL! }]);
    await page.emulateMedia({ colorScheme });
    await page.goto(CHARTS);
    await loaded(page);
    await expect(page.getByText(ERROR)).toBeVisible();
    await expect(explainer(page)).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    expect(await clipped(page)).toEqual([]);
    const button = page.getByRole("button", { name: "Try again" });
    expect((await button.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await save("likely-range-error");

    const slider = page.getByRole("slider", { name: "Snow stake hour" });
    const hour = await slider.getAttribute("aria-valuetext");
    await button.focus();
    await page.keyboard.press("Enter");
    await expect(page.getByText("Likely range from all model families, 82 runs.")).toBeFocused();
    await expect(button).toHaveCount(0);
    await expect(explainer(page)).toBeVisible();
    await expect(explainer(page)).toContainText("Medi collects 82 of those runs.");
    await expect(page.getByText("Chance of snow by day")).toBeVisible();
    await expect(page.getByText(/^Most likely: half of the runs land here$/)).toBeVisible();
    expect(await slider.getAttribute("aria-valuetext")).toBe(hour);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    expect(await clipped(page)).toEqual([]);
    await save("likely-range");
    const picker = page.getByLabel("Likely range based on");
    expect((await picker.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await picker.selectOption({ label: "GFS, 31 runs" });
    await expect(explainer(page)).toContainText("Medi collects 31 of those runs.");

    // The next visit keeps the family. On a phone the explainer starts closed.
    await page.reload();
    await expect(page.getByText("Likely range from GFS, 31 runs.")).toBeVisible();
    if (size !== "phone") {
      await expect(explainer(page)).toBeVisible();
      return;
    }
    await expect(explainer(page)).toBeHidden();
    const summary = page.getByText("How to read this: the likely range");
    await summary.click();
    await expect(explainer(page)).toBeVisible();
    await summary.click();
    await expect(explainer(page)).toBeHidden();
  });
}

test("GivenTheDailyLimit_WhenChartsOpens_ThenItSaysToComeBackTomorrowWithNoButton", async ({
  page,
  context,
  baseURL,
}) => {
  await keepInside(context, baseURL!);
  await context.addCookies([
    { name: SESSION_COOKIE, value: `daily-limit-${test.info().project.name}`, url: baseURL! },
  ]);
  await page.goto(CHARTS);
  await loaded(page);
  await expect(page.getByText(`${ERROR} Medi has used all`)).toContainText("Come back tomorrow.");
  await expect(page.getByRole("button", { name: "Try again" })).toHaveCount(0);
  expect(await sideways(page)).toBeLessThanOrEqual(0);
});
