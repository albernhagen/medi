// Swiping the hourly charts sideways on a phone (MEDI-916), which needs a real browser: whether it or the
// page takes a finger's move, the glide, the fades and the row that sticks. The rules are tested in
// chart-scroll.test.ts. Each test sets its own size, so each runs in one project.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type CDPSession, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
/** The hours the recorded forecast has, and how many fit on a phone at first. */
const ALL = 14 * 24;
const SHOWN = 3 * 24;

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
test.beforeEach(async ({ context, baseURL }) => {
  test.skip(test.info().project.name !== "phone", "the tests set their own width");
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
const time = (page: Page) => slider(page).getAttribute("aria-valuetext");
const release = (page: Page) => page.getByRole("button", { name: "Release the pinned time" });
const pageTop = (page: Page) => page.evaluate(() => window.scrollY);
const range = async (page: Page, days: number) =>
  page.locator(".range-option", { hasText: `${days} days` }).tap();

/** The first hour each track shows, in hours from the first: one number while they move together. */
const firstHours = (page: Page) =>
  hours(page)
    .locator(".chart-track")
    .evaluateAll(
      (tracks, all) => [
        ...new Set(
          tracks.map((track) => {
            const window = track.parentElement!.getBoundingClientRect();
            const box = track.getBoundingClientRect();
            // A window has 8 px to spare at its sides.
            return Math.round(((window.left + 8 - box.left) / box.width) * all * 10) / 10;
          }),
        ),
      ],
      ALL,
    );

/** Waits for a scroll to stop, and says where the charts are. */
async function settled(page: Page): Promise<number> {
  await expect(page.locator("[data-moving]")).toHaveCount(0);
  const first = await firstHours(page);
  expect(first).toHaveLength(1);
  // The slider covers the hours on screen.
  expect(Number(await slider(page).getAttribute("min"))).toBeCloseTo(first[0]!, 0);
  return Math.round(first[0]!);
}

async function spot(page: Page, across: number, chart = 2) {
  const plot = plots(page).nth(chart);
  await plot.evaluate((element) => element.scrollIntoView({ block: "center" }));
  const box = (await plot.boundingBox())!;
  return { x: box.x + box.width * across, y: box.y + box.height / 2, box };
}

/**
 * A finger that lands, moves in steps and lifts. `during` runs before it lifts. One that `rests`
 * stands still before it lifts, so the browser starts no fling of its own. On a busy machine such a
 * fling can still be running at the next tap, which then only stops it and presses nothing.
 */
async function swipe(
  page: Page,
  from: { x: number; y: number },
  dx: number,
  dy: number,
  during?: () => Promise<void>,
  rests = false,
) {
  const browser: CDPSession = await page.context().newCDPSession(page);
  const send = (type: "touchStart" | "touchMove" | "touchEnd", step?: number) =>
    browser.send("Input.dispatchTouchEvent", {
      type,
      touchPoints:
        step === undefined ? [] : [{ x: from.x + (dx * step) / 8, y: from.y + (dy * step) / 8 }],
    });
  await send("touchStart", 0);
  for (let step = 1; step <= 8; step += 1) await send("touchMove", step);
  await during?.();
  if (rests) {
    // Longer than the time a swipe's speed is counted over (SPEED_MS in chart-scroll.ts).
    await page.waitForTimeout(150);
    await send("touchMove", 8);
  }
  await send("touchEnd");
  await browser.detach();
}

/** Each open chart's scale, by its edge labels but the lines' names, which follow the lines. */
const scales = (page: Page) =>
  hours(page)
    .locator(".chart-edges")
    .evaluateAll((edges) =>
      edges.map((edge) =>
        [...edge.querySelectorAll(".tick:not(.line-name)")]
          .map((label) => `${label.textContent} ${label.getAttribute("y")}`)
          .join(),
      ),
    );
const heights = (page: Page) =>
  hours(page)
    .locator(".plot")
    .evaluateAll((all) => all.map((plot) => plot.getBoundingClientRect().height));
/** Whether each chart fades at its left and its right edge: the same on all of them. */
const fades = (page: Page) =>
  hours(page)
    .locator(".chart-window")
    .evaluateAll((all) => [
      ...new Set(
        all.map((window) =>
          ["::before", "::after"]
            .map((edge) => (getComputedStyle(window, edge).opacity === "1" ? "fade" : "clear"))
            .join(" "),
        ),
      ),
    ]);
const noSidewaysPage = async (page: Page) =>
  expect(
    await page.evaluate(() => [
      window.scrollX,
      document.documentElement.scrollWidth - document.documentElement.clientWidth,
    ]),
  ).toEqual([0, 0]);

async function save(page: Page, name: string, testInfo: TestInfo) {
  const saved = testInfo.outputPath(`${name}.png`);
  await page.screenshot({ path: saved });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, `${name}.png`));
}

for (const width of [360, 390]) {
  test(`GivenThreeDaysAt${width}Px_WhenSwipedSideways_ThenEveryChartScrollsToTheLastHourAndBack`, async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    await open(page);
    // Snow depth too, so every chart is open.
    await page.getByRole("button", { name: /^Snow depth/ }).tap();
    await expect(hours(page).locator(".row-chances .chart-track")).not.toHaveCount(0);
    expect(await settled(page)).toBe(0);
    expect(await fades(page)).toEqual(["clear fade"]);
    const chosen = await time(page);
    const at = await spot(page, 0.9);
    const top = await pageTop(page);
    const [scale, height] = [await scales(page), await heights(page)];

    let first = 0;
    for (let i = 0; i < 20 && first < ALL - SHOWN; i += 1) {
      await swipe(page, at, -width * 0.7, 0, async () => {
        // Under the finger every chart is at the same hour, and no scale has changed yet.
        const moving = await firstHours(page);
        expect(moving).toHaveLength(1);
        expect(moving[0]).toBeGreaterThan(first);
        if (i === 0) expect(await scales(page)).toEqual(scale);
      });
      expect(await firstHours(page)).toHaveLength(1);
      const now = await settled(page);
      expect(now).toBeGreaterThan(first);
      first = now;
      if (i === 0) {
        expect(await fades(page)).toEqual(["fade fade"]);
        await save(page, `chart-scroll-middle-${width}`, testInfo);
      }
    }
    expect(first).toBe(ALL - SHOWN);
    expect(await fades(page)).toEqual(["fade clear"]);
    await save(page, `chart-scroll-end-${width}`, testInfo);
    expect(await scales(page)).not.toEqual(scale);
    expect(await heights(page)).toEqual(height);
    expect(await pageTop(page)).toBe(top);
    expect(await time(page)).toBe(chosen);
    await expect(release(page)).toBeHidden();

    for (let i = 0; i < 20 && first > 0; i += 1) {
      await swipe(page, { ...at, x: width * 0.1 }, width * 0.7, 0);
      first = await settled(page);
    }
    expect(first).toBe(0);
    expect(await scales(page)).toEqual(scale);
    await noSidewaysPage(page);
  });
}

test("GivenTheCharts_WhenSwipedUpOrDown_ThenThePageScrollsAndTheChartsStay", async ({ page }) => {
  await open(page);
  await swipe(page, await spot(page, 0.9), -200, 0);
  const first = await settled(page);
  for (const dy of [-200, 200]) {
    const at = await spot(page, 0.5);
    const top = await pageTop(page);
    await swipe(page, at, 12, dy);
    await expect
      .poll(async () => Math.sign((await pageTop(page)) - top), { timeout: 5_000 })
      .toBe(-Math.sign(dy));
    expect(await settled(page)).toBe(first);
  }
  await expect(release(page)).toBeHidden();
});

test("GivenAScrolledChart_WhenTapped_ThenTheHourUnderTheFingerIsPinnedAndRead", async ({
  page,
}, testInfo) => {
  await open(page);
  await swipe(page, await spot(page, 0.9), -250, 0);
  const first = await settled(page);
  expect(first).toBeGreaterThan(0);
  const at = await spot(page, 0.6, 1);
  const before = await time(page);
  await page.touchscreen.tap(at.x, at.y);
  await expect(release(page)).toBeVisible();
  expect(await time(page)).not.toBe(before);
  expect(Number(await slider(page).inputValue())).toBe(first + Math.round(0.6 * SHOWN));
  // The stake's line is under the finger, and so is the slider's thumb.
  const line = (await plots(page).nth(1).locator(".stake-line").boundingBox())!;
  expect(Math.abs(line.x + line.width / 2 - at.x)).toBeLessThan(at.box.width / SHOWN);
  // "Wednesday, December 30, 11 PM" and "Dec 30, 11 PM".
  const [, month, day, clock] = /, (\w{3})\w* (\d+), (.+)$/.exec((await time(page))!)!;
  await expect(page.locator(".stake-time:visible")).toContainText(`${month} ${day}, ${clock}`);
  await save(page, "chart-scroll-pinned", testInfo);

  // Scrolled off the screen, it stays pinned and named, and the slider goes on from the nearest hour.
  const pinned = await time(page);
  await swipe(page, { ...at, x: 350 }, -300, 0);
  const next = await settled(page);
  expect(await time(page)).toBe(pinned);
  await expect(release(page)).toBeVisible();
  const thumb = Number(await slider(page).inputValue());
  expect(thumb).toBeGreaterThanOrEqual(next);
  // A finger that stops a glide is no tap.
  await swipe(page, { ...at, x: 50 }, 300, 0);
  await page.touchscreen.tap(at.x, at.y);
  await settled(page);
  expect(await time(page)).toBe(pinned);
});

test("GivenTheKeyboard_WhenTheArrowsArePressed_ThenEveryHourIsReachedOnScreen", async ({
  page,
}) => {
  await open(page);
  await slider(page).focus();
  await page.keyboard.press("Home");
  const seen = new Set<string | null>();
  const onScreen = async () => {
    const [value, min, max] = await slider(page).evaluate((input: HTMLInputElement) =>
      [input.value, input.min, input.max].map(Number),
    );
    expect(value).toBeGreaterThanOrEqual(min!);
    expect(value).toBeLessThanOrEqual(max!);
    return value;
  };
  expect(await onScreen()).toBe(0);
  for (let hour = 0; hour < ALL; hour += 1) {
    seen.add(await time(page));
    expect(await onScreen()).toBe(hour);
    await page.keyboard.press("ArrowRight");
  }
  expect(seen.size).toBe(ALL);
  expect(await settled(page)).toBe(ALL - SHOWN);
  const line = (await plots(page).nth(1).locator(".stake-line").boundingBox())!;
  expect(line.x).toBeLessThan(390);
  await page.keyboard.press("Home");
  expect(await onScreen()).toBe(0);
  expect(await settled(page)).toBe(0);
});

test("GivenTheSlider_WhenAFingerLeavesItAtTheLastHourShown_ThenTheNextHoursComeIn", async ({
  page,
}) => {
  await open(page);
  await slider(page).evaluate((element) => element.scrollIntoView({ block: "center" }));
  const box = (await slider(page).boundingBox())!;
  const y = box.y + box.height / 2;
  await page.mouse.move(box.x + box.width / 2, y);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width + 5, y, { steps: 4 });
  expect(await settled(page)).toBe(0);
  await page.mouse.up();
  await expect(slider(page)).toHaveAttribute("min", "24");
  expect(await settled(page)).toBe(24);
  await expect(slider(page)).toHaveValue(String(SHOWN - 1));
});

test("GivenSevenOrFourteenDays_WhenSwiped_ThenSevenScrollAndFourteenMoveTheStake", async ({
  page,
}, testInfo) => {
  await open(page);
  await range(page, 7);
  const at = await spot(page, 0.9);
  const tracks = hours(page).locator(".chart-track");
  const share = () =>
    tracks
      .first()
      .evaluate(
        (track) => track.getBoundingClientRect().width / (track.parentElement!.clientWidth - 16),
      );
  await expect.poll(share).toBeCloseTo(2, 1);
  let first = 0;
  for (let i = 0; i < 10 && first < ALL / 2; i += 1) {
    // Resting, as "14 days" is tapped next.
    await swipe(page, at, -250, 0, undefined, true);
    first = await settled(page);
  }
  expect(first).toBe(ALL / 2);
  await save(page, "chart-scroll-seven", testInfo);

  await range(page, 14);
  await expect(tracks).toHaveCount(0);
  await expect(hours(page)).not.toHaveAttribute("data-cut");
  await expect(hours(page).locator(".day-band li")).toHaveCount(14);
  const before = await time(page);
  const from = await spot(page, 0.3);
  await swipe(page, from, 150, 0);
  expect(await time(page)).not.toBe(before);
  const line = (await plots(page).nth(1).locator(".stake-line").boundingBox())!;
  expect(Math.abs(line.x + line.width / 2 - (from.x + 150))).toBeLessThan(3);
  await expect(release(page)).toBeHidden();
});

for (const width of [360, 390, 430]) {
  test(`GivenTheChartsAt${width}Px_WhenThePageScrollsPastThem_ThenTheStakeRowSticks`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 844 });
    await open(page);
    await swipe(page, await spot(page, 0.9), -200, 0);
    await settled(page);
    for (const chart of [2, 4]) {
      await spot(page, 0.5, chart);
      const row = (await page.locator(".field-sticky:visible").boundingBox())!;
      expect(Math.abs(row.y)).toBeLessThanOrEqual(1);
      await noSidewaysPage(page);
    }
  });
}

test("GivenALaterDayOnOverview_WhenPressed_ThenTheChartsOpenScrolledToIt", async ({
  page,
}, testInfo) => {
  await page.goto(AREA);
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
  const day = page.locator('a[href*="day="]:visible').nth(8);
  const date = /day=([\d-]+)/.exec((await day.getAttribute("href"))!)![1]!;
  await day.tap();
  await expect(slider(page)).toBeVisible();
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
  const number = String(Number(date.slice(8)));
  await expect(slider(page)).toHaveAttribute("aria-valuetext", new RegExp(` ${number}, 3 PM$`));
  await expect(hours(page)).toHaveAttribute("data-stake", "shown");
  await expect(page.getByRole("radio", { name: "3 days" })).toBeChecked();
  // In the middle of the three days on screen.
  expect(await settled(page)).toBe((8 - 1) * 24);
  const line = (await plots(page).nth(0).locator(".stake-line").first().boundingBox())!;
  expect(line.x).toBeGreaterThan(130);
  expect(line.x).toBeLessThan(260);
  await save(page, "chart-scroll-day", testInfo);
});
