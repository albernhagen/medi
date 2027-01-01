// The area page's sub nav on a phone, with all eight tabs (MEDI-757, MEDI-811): what only a real browser's layout
// shows. It sets its own widths, so it runs in the phone project only.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { AREA_VIEWS, VIEW_LABELS, type AreaView } from "../app/forecast/page-sections";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const LABELS = AREA_VIEWS.map((view) => VIEW_LABELS[view]);
const WIDTHS = [360, 390];

test.beforeEach(() => {
  test.skip(test.info().project.name !== "phone", "the tests set their own width");
});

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
      tall: nav.getBoundingClientRect().height,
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
  expect(found.row.scrolls, "eight tabs are wider than a phone").toBe(true);
  expect(found.tall, "the row's height").toBe(48);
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
  test(`GivenEightTabsAt${width}px_WhenEachViewOpensOrIsPressed_ThenOneScrollingRowShowsItsTab`, async ({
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

    // On Overview the row starts at its first tab, so Avalanche and its hidden words are off the
    // screen. The bar adds nothing to the page's width, which other parts make too wide at this size.
    await page.goto(`${AREA}&view=overview`);
    await expectRowHolds(page, "overview");
    await page.addStyleTag({ content: "html { font-size: 200%; }" });
    const [shown, gone] = await page.evaluate(() => {
      const width = () => document.documentElement.scrollWidth;
      const shown = width();
      document.querySelector<HTMLElement>(".area-nav")!.style.display = "none";
      return [shown, width()];
    });
    expect(shown, "the sub nav widens the page").toBe(gone);
  });
}

// Today's danger in the Avalanche link is the number alone, on its colour (MEDI-850). The page has
// one rating, so each level's colour is put on its chip in turn.
for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenEachDangerLevelIn_${colorScheme}_ThenItsNumberAloneIsReadableBesideAvalanche`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.emulateMedia({ colorScheme });
    for (const width of [...WIDTHS, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      await page.goto(`${AREA}&view=avalanche`);
      const link = tabs(page).getByRole("link", { name: /^Avalanche ?, danger 4 High$/ });
      await expect(link).toBeVisible();
      // Not found through the link's name: that changes with the number put on the chip below.
      const chip = tabs(page).locator(".danger-chip");
      await expect(chip).toHaveText("4");
      for (const level of [1, 2, 3, 4, 5]) {
        const found = await chip.evaluate((element, level) => {
          element.setAttribute("class", `danger-chip danger-swatch-${level}`);
          element.textContent = String(level);
          const style = getComputedStyle(element);
          const light = (colour: string) => {
            const [r, g, b] = colour
              .match(/[\d.]+/g)!
              .slice(0, 3)
              .map((part) => {
                const c = Number(part) / 255;
                return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
              });
            return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
          };
          const [low, high] = [light(style.color), light(style.backgroundColor)].sort();
          const link = element.closest("a")!;
          const name = link.querySelector(".area-nav-text")!.getBoundingClientRect();
          const box = element.getBoundingClientRect();
          // What the link draws: its text, less what is for screen readers only.
          const copy = link.cloneNode(true) as HTMLElement;
          for (const hidden of copy.querySelectorAll(".visually-hidden")) hidden.remove();
          return {
            contrast: (high! + 0.05) / (low! + 0.05),
            drawn: copy.textContent!.replaceAll(/\s+/g, ""),
            size: style.fontSize,
            weight: style.fontWeight,
            width: box.width,
            offLine: Math.abs((box.top + box.bottom) / 2 - (name.top + name.bottom) / 2),
            after: box.left - name.right,
            outline: style.outlineColor,
            outlined: style.outlineStyle,
          };
        }, level);
        const at = `level ${level} at ${width}px`;
        expect(found.contrast, at).toBeGreaterThanOrEqual(4.5);
        expect(found.drawn, at).toBe(`Avalanche${level}`);
        expect([found.size, found.weight], at).toEqual(["14px", "700"]);
        expect(found.width, at).toBeCloseTo(21, 0);
        expect(found.offLine, at).toBeLessThan(4);
        expect(found.after, at).toBeGreaterThan(0);
        if (level === 5 && colorScheme === "dark") {
          expect([found.outlined, found.outline], at).toEqual(["solid", "rgb(182, 184, 190)"]);
        }
      }
      await page.screenshot({
        path: testInfo.outputPath(`area-nav-danger-${colorScheme}-${width}.png`),
      });
    }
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

// A tab pressed while the API is slow (MEDI-922): the screen changes at once, whatever the answers take.
test.describe("a press on a tab with a slow API, at 390 px", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  const API = "http://127.0.0.1:3101";
  const LATE_MS = 3_000;
  /** Well inside the 3 seconds, so what shows by then didn't wait for the late answer. */
  const SOON = { timeout: 2_000 };

  /** Opens the area with quick answers, and gives the way to make this session's later ones slow. */
  async function openArea(
    { page, context, baseURL }: { page: Page; context: BrowserContext; baseURL: string },
    address = AREA,
  ) {
    const token = `tabs-${crypto.randomUUID()}`;
    await signIn(context, baseURL, token);
    await page.goto(address);
    await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
    await expect(tabs(page).locator(".area-nav-text")).toHaveText(LABELS);
    await page.evaluate(() => document.fonts.ready);
    return async (routes: Record<string, number>) => {
      const body = JSON.stringify(routes);
      const headers = { authorization: `Bearer ${token}` };
      expect((await fetch(`${API}/test/delays`, { method: "PUT", headers, body })).ok).toBe(true);
    };
  }

  const tab = (page: Page, view: AreaView) =>
    tabs(page).getByRole("link", { name: VIEW_LABELS[view] });
  const marked = (page: Page) => tabs(page).locator('[aria-current="page"] .area-nav-text');
  const shapes = (page: Page) => page.locator(".area-view .skeletons");

  /** Taps a tab; gives the ms until it is the marked one, with loading shapes where the old view was. */
  async function tapAndTime(page: Page, view: AreaView): Promise<number> {
    await tab(page, view).scrollIntoViewIfNeeded();
    const took = page.evaluate(
      (name) =>
        new Promise<number>((resolve) => {
          const start = (event: Event) => {
            const look = () => {
              const text = document.querySelector('.area-nav [aria-current="page"] .area-nav-text');
              const view = document.querySelector(".area-view")!;
              const done =
                text?.textContent === name &&
                view.querySelector(".skeletons") !== null &&
                ![...view.querySelectorAll("section")].some((s) => s.checkVisibility());
              if (done) resolve(performance.now() - event.timeStamp);
              else requestAnimationFrame(look);
            };
            look();
          };
          window.addEventListener("click", start, { capture: true, once: true });
        }),
      VIEW_LABELS[view],
    );
    await tab(page, view).tap();
    return took;
  }

  /** Where the area's name, the bar and each tab's name are, in px. */
  const places = async (page: Page) => {
    const { tabs: row, bottom } = await measure(page);
    const name = await page.locator("h1").evaluate((h1) => h1.getBoundingClientRect().toJSON());
    return { name, bottom, tabs: row.map(({ name: text, at }) => [text, at]) };
  };

  test("GivenEveryAnswerIsLate_WhenATabIsTapped_ThenItIsMarkedAndTheViewGivesWayAtOnce", async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    const slow = await openArea({ page, context, baseURL: baseURL! });
    for (const view of [...AREA_VIEWS.slice(1), AREA_VIEWS[0]]) {
      await slow({});
      await page.goto(`${AREA}&view=${view === "overview" ? "avalanche" : "overview"}`);
      await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
      await expect(tabs(page).locator(".area-nav-text")).toHaveText(LABELS);
      await slow({ "*": LATE_MS });
      const before = await places(page);
      expect(await tapAndTime(page, view), view).toBeLessThan(200);
      expect(await places(page), view).toEqual(before);
      await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
      await expect(page.getByRole("status").filter({ hasText: "Loading" })).toHaveText(
        `Loading ${VIEW_LABELS[view]}`,
      );
      await expect(tab(page, view)).toBeFocused();
      if (view === "avalanche" || view === "charts") {
        await page.screenshot({ path: testInfo.outputPath(`area-nav-loading-${view}-390.png`) });
      }
    }
  });

  test("GivenEveryAnswerIsLate_WhenTheNewViewComes_ThenNoTabMovesAndTheFocusStays", async ({
    page,
    context,
    baseURL,
  }) => {
    const slow = await openArea({ page, context, baseURL: baseURL! });
    await slow({ "*": LATE_MS });
    const before = await places(page);
    // Tomer's tab itself waits for a late answer, in the page before and not in this one.
    await tab(page, "tomer").tap();
    await expect(shapes(page)).toBeVisible();
    await expect(page.locator("#video-summary")).toBeVisible();
    await expect(shapes(page)).toHaveCount(0);
    expect(await places(page)).toEqual(before);
    await expect(tab(page, "tomer")).toBeFocused();
    await expect(page).toHaveURL(/view=tomer/);
    // And back to one whose tabs wait again: the rating and every name stay up meanwhile.
    await tab(page, "avalanche").tap();
    await expect(page.locator("#avalanche")).toBeVisible();
    expect(await places(page)).toEqual(before);
    await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
    await expect(tab(page, "avalanche")).toBeFocused();
  });

  for (const [view, from] of [
    ["overview", "charts"],
    ["avalanche", "overview"],
  ] as const) {
    test(`GivenTheWeatherAndAvalancheAreEach3SecondsLate_WhenThe_${view}_TabIsTapped_ThenItsDangerShowsWithinAbout4`, async ({
      page,
      context,
      baseURL,
    }, testInfo) => {
      const slow = await openArea({ page, context, baseURL: baseURL! }, `${AREA}&view=${from}`);
      await slow({ "/weather/forecast": LATE_MS, "/avalanche/forecast": LATE_MS });
      await tab(page, view).tap();
      const tapped = Date.now();
      // One after the other they would take 6 seconds (MEDI-945).
      const danger = page.locator("#avalanche").getByText("Above treeline").first();
      await expect(danger).toBeVisible({ timeout: 4_500 });
      expect(Date.now() - tapped).toBeGreaterThan(LATE_MS - 500);
      await page.screenshot({ path: testInfo.outputPath(`area-nav-together-${view}-390.png`) });
    });
  }

  const SUMMARY = "Medi is making the AI summary for this area.";
  for (const [what, route, view, first, waiting] of [
    ["AiSummary", "/areas/red-mountain-pass/summary", "avalanche", "#avalanche-text", SUMMARY],
    ["VideoSummary", "/areas/red-mountain-pass/video-summary", "avalanche", "#avalanche-text", ""],
    ["VideoSummaryOfItsOwnView", "/areas/red-mountain-pass/video-summary", "tomer", "", "Loading"],
    ["Activity", "/avalanche/activity", "avalanche", "#avalanche-text", "Loading"],
    ["AvalancheForecast", "/avalanche/forecast", "avalanche", "#recent-avalanches", "Loading the"],
  ] as const) {
    test(`GivenOnlyThe${what}IsLate_WhenATabIsTapped_ThenTheRestShowsBeforeIt`, async ({
      page,
      context,
      baseURL,
    }) => {
      const slow = await openArea({ page, context, baseURL: baseURL! });
      await slow({ [route]: LATE_MS });
      await tab(page, view).tap();
      const status = page.getByRole("status").filter({ hasText: waiting });
      if (waiting) await expect(status.first()).toBeVisible(SOON);
      if (first) {
        await expect(page.locator(first).first()).toBeVisible(SOON);
        await expect(shapes(page)).toHaveCount(0);
        if (waiting) await expect(status.first()).toBeVisible({ timeout: 1 });
      }
      await expect(tabs(page).locator(".area-nav-text")).toHaveText(LABELS);
      await expect(tabs(page).locator(".danger-chip")).toHaveText("4");
      // Then the late part comes too, and nothing is left loading.
      if (waiting) await expect(status).toHaveCount(0);
      await expect(page.locator(view === "tomer" ? "#video-summary" : "#avalanche")).toBeVisible();
    });
  }

  test("GivenTwoQuickTaps_ThenTheLastOneWins_AndBackAndForwardAgree", async ({
    page,
    context,
    baseURL,
  }) => {
    const slow = await openArea({ page, context, baseURL: baseURL! });
    await slow({ "*": 1_000 });
    const expectView = async (view: AreaView, section: string) => {
      await expect(page.locator(section)).toBeVisible();
      await expect(marked(page)).toHaveText(VIEW_LABELS[view]);
      await expect(shapes(page)).toHaveCount(0);
      expect(new URL(page.url()).searchParams.get("view") ?? "overview").toBe(view);
    };
    await tab(page, "avalanche").tap();
    await tab(page, "discussion").tap();
    await expect(marked(page)).toHaveText("Discussion");
    await expectView("discussion", "#discussion");
    await expect(page.locator("#avalanche")).toHaveCount(0);

    await tab(page, "charts").tap();
    await expectView("charts", "#hourly");
    await page.goBack();
    await expectView("discussion", "#discussion");
    await page.goBack();
    await expectView("overview", "#snow");
    await page.goForward();
    await expectView("discussion", "#discussion");

    // Back to the tab that was open, before the other one came: it is as if nothing was pressed.
    await tab(page, "history").tap();
    await expect(shapes(page)).toBeVisible();
    await tab(page, "discussion").tap();
    await expectView("discussion", "#discussion");
  });

  test("GivenTheReaderSetTheCharts_WhenTheyTapAwayAndBackWhileItLoads_ThenTheChartsAreAsLeft", async ({
    page,
    context,
    baseURL,
  }) => {
    // A day past the three on a phone's screen, so the charts open scrolled to it (MEDI-916).
    const day = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Denver" }).format(
      Date.now() + 9 * 86_400_000,
    );
    const slow = await openArea(
      { page, context, baseURL: baseURL! },
      `${AREA}&view=charts&day=${day}`,
    );
    const sevenDays = page.getByRole("radio", { name: "7 days" });
    const stake = page.locator('.snow-field input[type="range"]');
    await expect(sevenDays).not.toBeChecked();
    await page.getByText("7 days", { exact: true }).tap();
    await expect(sevenDays).toBeChecked();
    await stake.fill("200");
    const first = (await stake.getAttribute("min"))!;
    expect(Number(first)).toBeGreaterThan(0);
    await expect(page).not.toHaveURL(new RegExp(`day=${day}`));
    const address = page.url();

    await slow({ "*": LATE_MS });
    await tab(page, "snowpack").tap();
    await expect(shapes(page)).toBeVisible();
    await expect(stake).toBeHidden();
    await tab(page, "charts").tap();
    await expect(shapes(page)).toHaveCount(0, SOON);
    await expect(stake).toHaveValue("200");
    await expect(stake).toHaveAttribute("min", first);
    await expect(sevenDays).toBeChecked();
    expect(page.url()).toBe(address);
  });

  test("GivenThePinnedBar_WhenATabIsTapped_ThenTheViewOpensAtItsTopAndTheAddressKeepsTheRest", async ({
    page,
    context,
    baseURL,
  }) => {
    const day = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Denver" }).format();
    const kept = `elevation=12518&day=${day}`;
    const slow = await openArea(
      { page, context, baseURL: baseURL! },
      `${AREA}&view=overview&${kept}`,
    );
    await slow({ "*": 1_000 });
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await expect(page.locator(".area-nav.pinned")).toBeVisible();
    const atTop = async () => {
      await expect(page.locator(".area-nav.pinned")).toBeVisible();
      const gap = await page.evaluate(() => {
        const view = document.querySelector(".area-view")!.getBoundingClientRect();
        return view.top - document.querySelector(".area-nav")!.getBoundingClientRect().bottom;
      });
      expect(Math.abs(gap), "the view starts under the bar").toBeLessThan(3);
    };
    // At the tab's place on the screen: Playwright's own tap first scrolls the page to where the bar
    // would be if it weren't pinned.
    const tapPinned = async (view: AreaView) => {
      await tab(page, view).evaluate((link) => {
        link.closest(".area-nav-row")!.scrollLeft = (link as HTMLElement).offsetLeft;
      });
      const box = (await tab(page, view).boundingBox())!;
      await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
    };
    // Charts has the elevation switch over its charts and not in the header, so the header's height
    // changes when it comes, and again on the way back.
    for (const [view, section] of [
      ["charts", "#hourly"],
      ["avalanche", "#avalanche"],
    ] as const) {
      await tapPinned(view);
      await expect(shapes(page)).toBeVisible();
      await atTop();
      await expect(page.locator(section)).toBeVisible();
      await atTop();
      const { searchParams } = new URL(page.url());
      expect(Object.fromEntries(searchParams)).toEqual({
        latitude: "37.8989",
        longitude: "-107.7128",
        area: "red-mountain-pass",
        elevation: "12518",
        day,
        view,
      });
    }
  });

  test("GivenThePageCantBeLoaded_WhenATabIsTapped_ThenNoShapesStay", async ({
    page,
    context,
    baseURL,
  }) => {
    await openArea({ page, context, baseURL: baseURL! });
    // A load of the page's data that fails is asked for again as a whole page.
    await page.route(
      (url) => url.searchParams.get("view") === "avalanche",
      (route) => (route.request().headers()["rsc"] ? route.abort() : route.continue()),
    );
    await tab(page, "avalanche").tap();
    // While the parts stream in, the page holds two of this: the loading line's and its answer's.
    await expect(page.locator("#avalanche").first()).toBeVisible();
    await expect(marked(page)).toHaveText("Avalanche");
    await expect(shapes(page)).toHaveCount(0);

    // With no connection at all, the browser says so itself.
    await context.setOffline(true);
    await tab(page, "charts").tap();
    await expect(page.locator(".area-view")).toHaveCount(0);
  });
});
