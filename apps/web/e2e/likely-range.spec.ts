// The likely range on the charts in a real browser (MEDI-654): its words, its explainer and "Try
// again". The stand-in API fails it the first two times for each of these tests' made-up sessions, so
// a press that asked twice would get past the second failure.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const CHARTS = "/forecast?latitude=37.8989&longitude=-107.7128&view=charts";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
const FAILED = "Couldn't load the likely range.";

/** Nothing scrolls sideways, and none of these parts cuts its own text off. */
async function expectFits(page: Page, parts: Locator) {
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth),
  ).toBeLessThanOrEqual(0);
  const cut = await parts.evaluateAll((all) =>
    all
      .filter((part) => {
        const box = part.getBoundingClientRect();
        return part.scrollWidth > part.clientWidth + 1 || box.right > window.innerWidth;
      })
      .map((part) => part.textContent),
  );
  expect(cut).toEqual([]);
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenTheRangeFailsTwiceIn_${colorScheme}_WhenTryAgainIsPressed_ThenItLoadsInPlainWordsAndFits`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    const phone = testInfo.project.name === "phone";
    const shoot = async (name: string, of: Locator) => {
      const file = `${name}${colorScheme === "dark" ? "-dark" : ""}-${testInfo.project.name}.png`;
      const saved = testInfo.outputPath(file);
      await of.screenshot({ path: saved });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, file));
    };
    await keepInside(context, baseURL!);
    const token = `failing-range-${colorScheme}-${testInfo.project.name}-${Date.now()}`;
    await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL! }]);
    await page.emulateMedia({ colorScheme });
    await page.goto(CHARTS);

    const field = page.locator("#hourly");
    const controls = field.locator(".layer-controls");
    const retry = controls.getByRole("button", { name: "Try again" });
    await expect(controls.getByText(FAILED)).toBeVisible();
    await expectFits(page, controls.locator("p, button, label, li"));
    await shoot("likely-range-failed", controls);

    // The first press fails again, and nothing is asked until the next one.
    const stake = field.getByRole("slider");
    await stake.press("ArrowRight");
    const hour = await stake.getAttribute("aria-valuetext");
    await retry.focus();
    await page.keyboard.press("Enter");
    await expect(controls.getByText("Loading the likely range.")).toBeVisible();
    await expect(retry).toHaveAttribute("aria-disabled", "true");
    await page.keyboard.press("Enter");
    await expect(controls.getByText(FAILED)).toBeVisible();
    await expect(retry).toBeFocused();
    expect(await field.locator(".band-outer").count()).toBe(0);

    await page.keyboard.press("Enter");
    const show = controls.getByRole("checkbox", { name: "Show the likely range" });
    await expect(show).toBeEnabled();
    await expect(show).toBeFocused();
    await expect(retry).toHaveCount(0);
    await expect(stake).toHaveAttribute("aria-valuetext", hour!);
    const picker = controls.getByRole("combobox", { name: "Likely range based on" });
    await expect(picker.locator("option")).toHaveText([
      "All model families",
      "GFS, 31 runs",
      "ECMWF, 51 runs",
    ]);

    const explainer = field.getByText(/^Each weather model is run .* Medi collects 82 of/);
    await expect(explainer).toBeVisible();
    const snow = field.locator(".chart-group").first();
    await expect(snow).toContainText("How to read this");
    await expect(snow).toContainText("Most likely");
    await expect(snow).toContainText("Models say");
    await expectFits(
      page,
      field.locator(".layer-controls :is(p, label, li), .reading p, .chart-column p"),
    );
    await shoot("likely-range-controls", controls);
    await shoot("likely-range-snow", snow);

    // On a phone it starts closed from the second visit on, and still opens.
    await page.reload();
    await expect(snow).toContainText("Most likely");
    if (phone) {
      await expect(explainer).toBeHidden();
      await snow.getByText("How to read this").click();
    }
    await expect(explainer).toBeVisible();
    await expect(field).not.toContainText(/chance bands?|ensemble|percentile/i);
  });
}
