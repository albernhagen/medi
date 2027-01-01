// The area page's sub nav on a phone, with all seven tabs (MEDI-757): what only a real browser's layout
// shows. It sets its own widths, so it runs in the phone project only.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { AREA_VIEWS, VIEW_LABELS, type AreaView } from "../app/forecast/page-sections";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const LABELS = AREA_VIEWS.map((view) => VIEW_LABELS[view]);
const WIDTHS = [360, 390];

test.skip(({ viewport }) => viewport?.width !== 360, "the tests set their own width");

async function signIn(context: BrowserContext, baseURL: string, token = "browser-test") {
  await keepInside(context, baseURL);
  await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);
}

const tabs = (page: Page) => page.getByRole("navigation", { name: "Area sections" });

/** Where the row and its tabs are, in px. `at` is a name's place in the row, however far it scrolled. */
function measure(page: Page) {
  return page.evaluate(() => {
    const nav = document.querySelector(".area-nav")!;
    const row = nav.querySelector(".area-nav-row")!;
    const list = nav.querySelector("ul")!.getBoundingClientRect();
    const box = row.getBoundingClientRect();
    return {
      page: { content: document.documentElement.scrollWidth, window: window.innerWidth },
      bottom: nav.getBoundingClientRect().bottom,
      row: { left: box.left, right: box.right, scrolls: row.scrollWidth > row.clientWidth },
      cut: {
        start: nav.classList.contains("cut-start"),
        end: nav.classList.contains("cut-end"),
        startsBefore: list.left < box.left - 1,
        endsAfter: list.right > box.right + 1,
        fades: getComputedStyle(row).maskImage !== "none",
      },
      tabs: [...nav.querySelectorAll("a")].map((link) => {
        const { left, right, top, bottom, width, height } = link.getBoundingClientRect();
        const name = link.querySelector(".area-nav-text")!;
        const words = document.createRange();
        words.selectNodeContents(link);
        // Each line of text has its own rectangle: on one line they all overlap up and down.
        const lines = [...words.getClientRects()].filter((r) => r.width > 1);
        return {
          name: name.textContent,
          current: link.getAttribute("aria-current") === "page",
          at: name.getBoundingClientRect().left - list.left,
          left,
          right,
          top,
          bottom,
          width,
          height,
          oneLine: Math.max(...lines.map((r) => r.top)) < Math.min(...lines.map((r) => r.bottom)),
          text: parseFloat(getComputedStyle(name).fontSize),
        };
      }),
    };
  });
}

/** Everything the ticket asks of the row, once the tab for `view` is the current one. */
async function expectRowHolds(page: Page, view: AreaView) {
  await expect(tabs(page).locator('[aria-current="page"]')).toContainText(VIEW_LABELS[view]);
  await expect(tabs(page).locator(".area-nav-text")).toHaveText(LABELS);
  await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
  // The row scrolls to the current tab in an effect, after the page shows it.
  await expect(async () => {
    const found = await measure(page);
    const current = found.tabs.find((tab) => tab.current)!;
    expect(current.left, "the current tab's start").toBeGreaterThanOrEqual(found.row.left - 0.5);
    expect(current.right, "the current tab's end").toBeLessThanOrEqual(found.row.right + 0.5);
    expect([found.cut.start, found.cut.end]).toEqual([found.cut.startsBefore, found.cut.endsAfter]);
  }).toPass({ timeout: 5_000 });
  const found = await measure(page);
  expect(found.row.scrolls, "seven tabs are wider than a phone").toBe(true);
  expect(found.cut.fades).toBe(true);
  expect(found.page.content, "the page scrolls sideways").toBeLessThanOrEqual(found.page.window);
  expect(new Set(found.tabs.map((tab) => tab.top)).size, "the tabs are in one row").toBe(1);
  for (const tab of found.tabs) {
    expect(tab.oneLine, `${tab.name} is on one line`).toBe(true);
    expect(tab.height, tab.name!).toBeGreaterThanOrEqual(48);
    expect(tab.width, tab.name!).toBeGreaterThanOrEqual(44);
    expect(tab.text, tab.name!).toBeGreaterThanOrEqual(15);
  }
}

for (const width of WIDTHS) {
  test(`GivenSevenTabsAt${width}px_WhenEachViewOpensOrIsPressed_ThenOneScrollingRowShowsItsTab`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.setViewportSize({ width, height: 800 });
    for (const view of AREA_VIEWS) {
      await page.goto(`${AREA}&view=${view}`);
      await expectRowHolds(page, view);
      await page.screenshot({ path: testInfo.outputPath(`area-nav-${view}-${width}.png`) });
    }
    for (const view of AREA_VIEWS) {
      await tabs(page).getByRole("link", { name: VIEW_LABELS[view] }).click();
      await expect(page).toHaveURL(new RegExp(`view=${view}`));
      await expectRowHolds(page, view);
    }
  });

  test(`GivenTheRatingComesLateAt${width}px_ThenNoTabNameMovesAndItIsBesideAvalanche`, async ({
    page,
    context,
    baseURL,
  }) => {
    await signIn(context, baseURL!, "slow-danger");
    await page.setViewportSize({ width, height: 800 });
    await page.goto(AREA, { waitUntil: "commit" });
    // Tomer's place is held too, so its answer moves nothing either.
    await expect(tabs(page).locator(".area-nav-text")).toHaveText(LABELS);
    await page.evaluate(() => document.fonts.ready);
    await expect(tabs(page).locator(".danger-chip")).toHaveCount(0);
    const before = await measure(page);
    await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
    const after = await measure(page);
    expect(after.tabs.map(({ name, at }) => [name, at])).toEqual(
      before.tabs.map(({ name, at }) => [name, at]),
    );
    const middles = await tabs(page)
      .getByRole("link", { name: /^Avalanche ?, danger 4 High$/ })
      .evaluate((link) =>
        [".area-nav-text", ".danger-chip"].map((part) => {
          const { top, bottom } = link.querySelector(part)!.getBoundingClientRect();
          return (top + bottom) / 2;
        }),
      );
    expect(Math.abs(middles[0]! - middles[1]!)).toBeLessThan(4);
  });

  test(`GivenTextAt200PercentAt${width}px_ThenTheCurrentTabsBarIsOnTheRowsRule`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.setViewportSize({ width, height: 800 });
    await page.goto(`${AREA}&view=charts`);
    await expectRowHolds(page, "charts");
    await page.addStyleTag({ content: "html { font-size: 200%; }" });
    const found = await measure(page);
    const current = found.tabs.find((tab) => tab.current)!;
    expect(current.text).toBe(32);
    expect(Math.abs(current.bottom - found.bottom)).toBeLessThan(0.5);
    for (const tab of found.tabs) expect(tab.oneLine, `${tab.name} is on one line`).toBe(true);
    await page.screenshot({ path: testInfo.outputPath(`area-nav-large-${width}.png`) });
  });
}

test("GivenAnOldSectionLink_WhenItNamesNoView_ThenItsOwnViewOpensAtIt", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  for (const [hash, view] of [
    ["#discussion", "discussion"],
    ["#video-summary", "tomer"],
    ["#hourly", "charts"],
  ] as const) {
    await page.goto("about:blank");
    await page.goto(`${AREA}${hash}`);
    await expect(page).toHaveURL(`${AREA}&view=${view}${hash}`);
    await expect(page.locator(`${hash}:visible`)).toBeInViewport();
  }
});
