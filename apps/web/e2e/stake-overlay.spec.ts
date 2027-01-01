// When the snow stake's line, dots and cards show on the hourly charts (MEDI-819): what only a real
// browser gives, which are the pointer's leaving, the keyboard's visible focus and the fade. The rule
// itself is tested in pinned-time.test.ts. Each test sets its own size, so each runs in one project.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

async function open(page: Page, query = "") {
  await page.goto(`${AREA}&view=charts${query}`);
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
}

const hours = (page: Page) => page.locator(".field-hours:visible");
const plots = (page: Page) => hours(page).locator(".plot.interactive");
const slider = (page: Page) => page.getByRole("slider", { name: "Snow stake hour" });
const release = (page: Page) => page.getByRole("button", { name: "Release the pinned time" });

/** Every part is drawn, or none is, once the fade ends. */
async function expectStake(page: Page, drawn: boolean) {
  const parts = hours(page).locator(".stake-line, .pole, .dot, .stake-card");
  await expect(async () => {
    const opacities = await parts.evaluateAll((all) =>
      all.map((part) => {
        const { opacity, visibility } = getComputedStyle(part);
        return visibility === "visible" ? opacity : `${visibility} ${opacity}`;
      }),
    );
    expect(opacities.length).toBeGreaterThan(10);
    expect(new Set(opacities)).toEqual(new Set([drawn ? "1" : "hidden 0"]));
  }).toPass({ timeout: 5_000 });
  // What always shows.
  await expect(slider(page)).toBeVisible();
  await expect(page.locator(".stake-time:visible")).toBeVisible();
}

/** A point on a chart, as shares of its width and height, with the chart in the middle of the screen. */
async function spot(page: Page, across: number, chart = 2) {
  const plot = plots(page).nth(chart);
  await plot.evaluate((element) => element.scrollIntoView({ block: "center" }));
  const box = (await plot.boundingBox())!;
  return { x: box.x + box.width * across, y: box.y + box.height / 2 };
}

async function save(page: Page, name: string, testInfo: TestInfo) {
  const saved = testInfo.outputPath(`${name}.png`);
  await page.screenshot({ path: saved });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, `${name}.png`));
}

test.describe("with a mouse at 1280 px", () => {
  test.beforeEach(() => {
    test.skip(test.info().project.name !== "desktop", "the tests set their own width");
  });

  test("GivenCharts_WhenTheMouseComesAndGoes_ThenTheStakeShowsOnlyWhileItIsThere", async ({
    page,
  }, testInfo) => {
    await open(page);
    await expectStake(page, false);
    const at = await spot(page, 0.4);
    await save(page, "stake-hidden-desktop", testInfo);
    await page.mouse.move(at.x, at.y);
    await expectStake(page, true);
    await save(page, "stake-shown-desktop", testInfo);
    const hour = await slider(page).getAttribute("aria-valuetext");
    // Over the readings beside the charts.
    await page.mouse.move(150, at.y);
    await expectStake(page, false);
    expect(await slider(page).getAttribute("aria-valuetext")).toBe(hour);
  });

  test("GivenAStillMouse_WhenTheWheelScrollsAnotherChartUnderIt_ThenTheStakeStays", async ({
    page,
  }) => {
    await open(page);
    const at = await spot(page, 0.4, 1);
    await page.mouse.move(at.x, at.y);
    await expectStake(page, true);
    const hour = await slider(page).getAttribute("aria-valuetext");
    const next = (await plots(page).nth(2).boundingBox())!;
    const by = next.y + next.height / 2 - at.y;
    const before = await page.evaluate(() => window.scrollY);
    await page.mouse.wheel(0, by);
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeCloseTo(before + by, -1);
    const under = () =>
      plots(page)
        .nth(2)
        .evaluate((plot) => plot.matches(":hover"));
    await expect.poll(under).toBe(true);
    // Past the fade, so a stake on its way out is not taken for one that stays.
    await page.waitForTimeout(500);
    await expectStake(page, true);
    expect(await slider(page).getAttribute("aria-valuetext")).toBe(hour);
  });

  test("GivenAPressThatLeavesTheChart_WhenItEnds_ThenTheStakeHides", async ({ page }) => {
    await open(page);
    const at = await spot(page, 0.4);
    await page.mouse.move(at.x, at.y);
    await page.mouse.down();
    await page.mouse.move(40, at.y);
    await expectStake(page, true);
    await page.mouse.up();
    await page.mouse.move(42, at.y);
    await expectStake(page, false);
  });

  test("GivenAPin_WhenTheMouseLeaves_ThenTheStakeStaysUntilRelease", async ({ page }) => {
    await open(page);
    const at = await spot(page, 0.6);
    await page.mouse.click(at.x, at.y);
    await page.mouse.move(40, at.y);
    await expect(release(page)).toBeVisible();
    await expectStake(page, true);
    await release(page).click();
    await expectStake(page, false);
  });

  test("GivenTheKeyboard_WhenItsFocusIsInTheCharts_ThenTheStakeShows", async ({ page }) => {
    await open(page);
    await page.getByRole("radio", { name: "14 days" }).focus();
    for (let i = 0; i < 12; i += 1) {
      if (await slider(page).evaluate((s) => s === document.activeElement)) break;
      await page.keyboard.press("Tab");
    }
    await expect(slider(page)).toBeFocused();
    await expectStake(page, true);
    await page.keyboard.press("ArrowRight");
    await expectStake(page, true);
    // Back out above the charts, past the elevation's buttons in the stake row.
    const inside = () => hours(page).evaluate((charts) => charts.contains(document.activeElement));
    while (await inside()) await page.keyboard.press("Shift+Tab");
    await expectStake(page, false);
  });

  test("GivenTheSliderIsDragged_WhenAMousePassesOverAChart_ThenTheStakeGoesWithIt", async ({
    page,
  }) => {
    await open(page);
    await slider(page).scrollIntoViewIfNeeded();
    const box = (await slider(page).boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.3, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width * 0.5, box.y + box.height / 2);
    await expectStake(page, true);
    // The press ends off the slider.
    await page.mouse.move(box.x + box.width * 0.5, box.y + 300);
    await page.mouse.up();
    await expectStake(page, true);
    const at = await spot(page, 0.4);
    await page.mouse.move(at.x, at.y);
    await page.mouse.move(40, at.y);
    await expectStake(page, false);
  });

  test("GivenADayInTheAddress_WhenTheMouseFirstLeaves_ThenTheStakeHides", async ({ page }) => {
    // Two days on, so it is in the forecast whatever the time zone.
    const day = new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 10);
    await open(page, `&day=${day}`);
    await expectStake(page, true);
    const at = await spot(page, 0.4);
    await page.mouse.move(at.x, at.y);
    await page.mouse.move(40, at.y);
    await expectStake(page, false);
  });

  test("GivenReducedMotion_WhenTheMouseLeaves_ThenTheStakeIsGoneAtOnce", async ({ page }) => {
    const fade = () =>
      page
        .locator(".field-hours .stake-line")
        .first()
        .evaluate((line) => getComputedStyle(line).transitionDuration);
    await open(page);
    expect(await fade()).toContain("0.15s");
    await page.emulateMedia({ reducedMotion: "reduce" });
    expect(await fade()).toBe("0s");
  });

  test("GivenTheSeasonChart_WhenTheMouseLeaves_ThenItReadsTheNewestDateWithNoMarker", async ({
    page,
  }) => {
    await page.goto(`${AREA}&view=snowpack`);
    const plot = page.locator(".season-plot:visible");
    await plot.scrollIntoViewIfNeeded();
    const marker = page.locator(".season-plot:visible .season-marker");
    const date = page.locator(".season-reading:visible .stake-value");
    await expect(marker).toBeHidden();
    const newest = await date.innerText();
    await plot.hover({ position: { x: 100, y: 100 } });
    await expect(marker).toBeVisible();
    await expect(date).not.toHaveText(newest);
    await page.mouse.move(5, 5);
    await expect(marker).toBeHidden();
    await expect(date).toHaveText(newest);
  });
});

test.describe("with a finger at 390 px", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
  test.beforeEach(() => {
    test.skip(test.info().project.name !== "phone", "the tests set their own width");
  });

  /** A finger that lands, moves in steps and lifts. */
  async function swipe(page: Page, from: { x: number; y: number }, dx: number, dy: number) {
    const browser = await page.context().newCDPSession(page);
    const send = (type: "touchStart" | "touchMove" | "touchEnd", step?: number) =>
      browser.send("Input.dispatchTouchEvent", {
        type,
        touchPoints:
          step === undefined ? [] : [{ x: from.x + (dx * step) / 8, y: from.y + (dy * step) / 8 }],
      });
    await send("touchStart", 0);
    for (let step = 1; step <= 8; step += 1) await send("touchMove", step);
    await send("touchEnd");
  }

  test("GivenATapOrADrag_WhenTheFingerLifts_ThenTheStakeStaysUntilATapOutside", async ({
    page,
  }, testInfo) => {
    await open(page);
    await expectStake(page, false);
    const outside = async () => {
      const reading = page.locator(".group-body .field-quiet").first();
      await reading.evaluate((element) => element.scrollIntoView({ block: "center" }));
      const box = (await reading.boundingBox())!;
      await page.touchscreen.tap(box.x + 20, box.y + box.height / 2);
    };
    const at = await spot(page, 0.5, 1);
    await page.touchscreen.tap(at.x, at.y);
    await expect(release(page)).toBeVisible();
    await expectStake(page, true);
    await save(page, "stake-shown-phone", testInfo);
    await outside();
    await expectStake(page, false);
    await expect(release(page)).toBeHidden();

    // With every day on the screen a drag moves the stake; with fewer it scrolls the charts
    // (chart-scroll.spec.ts).
    await page.locator(".range-option", { hasText: "14 days" }).tap();
    await swipe(page, await spot(page, 0.5, 1), 100, 0);
    await expectStake(page, true);
    await expect(release(page)).toBeHidden();
    // Scrolling the page with a finger on the readings is no tap.
    const before = await page.evaluate(() => window.scrollY);
    await swipe(page, { x: 60, y: 600 }, 0, -120);
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(before);
    await expectStake(page, true);

    const again = await spot(page, 0.3, 1);
    await page.touchscreen.tap(again.x, again.y);
    await release(page).tap();
    await expectStake(page, false);
    await save(page, "stake-hidden-phone", testInfo);
  });
});
