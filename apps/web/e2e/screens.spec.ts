// Opens each main screen in a real browser and saves a full-page screenshot of it
// (docs/features/browser-tests.md). Every check is soft, so the screenshot is saved even when one
// fails. How a screen looks is never compared with anything.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";
import { scrollToMap } from "./scroll-to-map";

/** One flat folder with a fixed path, beside Playwright's own test-results/. Neither is committed. */
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

interface Screen {
  /** The screenshot's name, before the size. */
  name: string;
  path: string;
  heading: string;
  /** How many maps the page has: each must load. */
  maps: number;
  signedOut?: true;
  dark?: true;
  /** Every control in the page's body and the navigation is at least 44 px tall. */
  tallControls?: true;
}

const AREAS = { path: "/areas", heading: "Areas", maps: 1 };
// These open the area page's first view, Overview. Its map is in the Snowpack view (MEDI-706).
const US_FORECAST = {
  path: "/forecast?latitude=37.8989&longitude=-107.7128",
  heading: "Red Mountain Pass",
  maps: 0,
};
const CANADIAN_FORECAST = {
  path: "/forecast?latitude=51.3012&longitude=-117.5203",
  heading: "Rogers Pass",
  maps: 0,
};
// The Alerts page with one area open, so its checkboxes and choices show (MEDI-585).
const ALERTS = {
  path: "/notifications?area=red-mountain-pass",
  heading: "Alerts",
  maps: 0,
  tallControls: true,
} as const;

// The consent page (MEDI-831), for Claude's website and for an app on this computer.
const connectPath = (redirectUri: string) =>
  `/connect?${new URLSearchParams({
    response_type: "code",
    client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata",
    redirect_uri: redirectUri,
    code_challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
    code_challenge_method: "S256",
    resource: "http://127.0.0.1:3100/mcp",
    state: "state-1",
  })}`;
const CONNECT = {
  path: connectPath("https://claude.ai/api/mcp/auth_callback"),
  heading: "Connect Claude to Medi",
  maps: 0,
  tallControls: true,
} as const;
const CONNECT_APP = { ...CONNECT, path: connectPath("http://localhost:33418/callback") };
const CONNECT_CLAUDE = {
  path: "/connect-claude",
  heading: "Connect Claude",
  maps: 0,
  tallControls: true,
} as const;

const SCREENS: Screen[] = [
  { name: "sign-in", path: "/sign-in", heading: "Sign in", maps: 0, signedOut: true },
  { name: "areas", ...AREAS },
  { name: "forecast-us", ...US_FORECAST },
  { name: "forecast-canada", ...CANADIAN_FORECAST },
  // A saved area whose Tomer tab shows an older video's summary and links to the newest one (MEDI-907).
  {
    name: "forecast-canada-tomer",
    ...CANADIAN_FORECAST,
    path: `${CANADIAN_FORECAST.path}&view=tomer`,
  },
  { name: "alerts", ...ALERTS },
  { name: "connect", ...CONNECT },
  { name: "connect-app", ...CONNECT_APP },
  { name: "connect-claude", ...CONNECT_CLAUDE },
  { name: "connect-dark", ...CONNECT, dark: true },
  { name: "connect-app-dark", ...CONNECT_APP, dark: true },
  { name: "connect-claude-dark", ...CONNECT_CLAUDE, dark: true },
  { name: "areas-dark", ...AREAS, dark: true },
  { name: "alerts-dark", ...ALERTS, dark: true },
  { name: "forecast-us-dark", ...US_FORECAST, dark: true },
];

/** Presses a button of the phone's List and Map switch, again if the page wasn't listening yet. */
async function showView(views: Locator, name: "List" | "Map") {
  const button = views.getByRole("button", { name, exact: true });
  await expect
    .soft(async () => {
      await button.click({ timeout: 1_000 });
      await expect(button).toHaveAttribute("aria-pressed", "true", { timeout: 1_000 });
    })
    .toPass({ timeout: 10_000 });
}

/** Waits until every streamed part, map and font is in, then goes back to the top of the page. */
async function settle(page: Page, maps: number) {
  // Each part that streams in holds its place with a line that starts with "Loading".
  await expect.soft(page.getByText(/^Loading\b/)).toHaveCount(0);
  const frames = page.locator(".map-frame");
  await expect.soft(frames).toHaveCount(maps);
  // A phone shows the Areas page's list or its map (MEDI-649), and the map loads only once shown.
  const views = page.getByRole("group", { name: "View" });
  const switched = await views.isVisible();
  if (switched) await showView(views, "Map");
  for (const frame of await frames.all()) {
    // A map starts only when it is near the screen.
    const shown = await scrollToMap(frame);
    expect.soft(shown, "the map shows on the page").toBe(true);
    if (!shown) continue;
    await expect.soft(frame, "the map loads").toHaveAttribute("data-base", "ready");
  }
  // The screenshot is of the view the page opens in.
  if (switched) await showView(views, "List");
  await page.evaluate(async () => {
    await document.fonts.ready;
    window.scrollTo(0, 0);
  });
}

/** The page's width against the window's: the page must never scroll sideways. */
async function expectNoSidewaysScroll(page: Page, when: string) {
  const width = await page.evaluate(() => ({
    content: document.documentElement.scrollWidth,
    window: window.innerWidth,
  }));
  expect.soft(width.content, `${when} scrolls sideways`).toBeLessThanOrEqual(width.window);
}

/** Saves a full-page screenshot beside the test's own files and in the flat folder. */
async function saveScreenshot(page: Page, name: string, testInfo: TestInfo) {
  const file = `${name}-${testInfo.project.name}.png`;
  const saved = testInfo.outputPath(file);
  await page.screenshot({ path: saved, fullPage: true });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

/** The controls that show and are under 44 px tall. A checkbox counts by its label, which is pressed. */
function shortControls(page: Page): Promise<string[]> {
  return page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>("main, .shell-nav")]
      .flatMap((part) => [
        ...part.querySelectorAll<HTMLElement>("a, button, select, label:has(input)"),
      ])
      .filter((control) => control.checkVisibility())
      .map((control) => ({ text: control.innerText, height: control.offsetHeight }))
      .filter(({ height }) => height < 44)
      .map(({ text, height }) => `${text}: ${height} px`),
  );
}

for (const screen of SCREENS) {
  test(`Given ${screen.name}_WhenOpened_ThenItLoadsFitsAndLogsNoError`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (message) => {
      if (message.type() === "error") errors.push(message.text());
    });
    const refused = await keepInside(context, baseURL!);
    if (!screen.signedOut) {
      // The web server passes the cookie on, and the stand-in API takes any token.
      await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
    }
    await page.emulateMedia({ colorScheme: screen.dark ? "dark" : "light" });

    await page.goto(screen.path);
    await settle(page, screen.maps);

    await expect.soft(page.getByRole("heading", { level: 1 })).toHaveText(screen.heading);
    await expectNoSidewaysScroll(page, "the page");
    if (screen.tallControls) {
      expect.soft(await shortControls(page), "controls under 44 px tall").toEqual([]);
    }

    await saveScreenshot(page, screen.name, testInfo);

    expect.soft(refused, "requests to outside services").toEqual([]);
    expect.soft(errors, "errors in the browser's console").toEqual([]);
  });
}

// The Areas table's column buttons (MEDI-641): the first headings each one shows after Area.
const COLUMN_BUTTONS = [
  ["Safety", ["Danger today, tomorrow", "Recent slides"]],
  ["Weather", ["Weather Today", "Weather Tomorrow", /^Weather \w{3}$/, "Freezing level"]],
  ["Wind", ["Wind Today", "Wind Tomorrow", /^Wind \w{3}$/]],
  ["Snowpack", ["Snowpack"]],
  ["Snow", ["Last 24 h", "Next 24 h", "3 days", "7 days", "14 days"]],
] as const;

// Metric's words are longer than inches' (MEDI-899): "gusts 51 km/h", "10–20 cm".
for (const [look, colorScheme, token] of [
  ["light", "light", "browser-test"],
  ["dark", "dark", "browser-test"],
  ["metric", "light", "metric-columns"],
] as const) {
  test(`GivenTheAreasPageIn_${look}_WhenEachColumnButtonIsPressed_ThenItsColumnsFit`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await keepInside(context, baseURL!);
    await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL! }]);
    await page.emulateMedia({ colorScheme });
    await page.goto(AREAS.path);
    await settle(page, AREAS.maps);
    for (const [name, headings] of COLUMN_BUTTONS) {
      await page
        .getByRole("group", { name: "Columns to show" })
        .getByRole("button", { name, exact: true })
        .click();
      await expect.soft(page.getByRole("columnheader"), name).toHaveText(["Area▲", ...headings]);
      await expectNoSidewaysScroll(page, name);
      const table = await page.locator(".areas-table-wrap:visible").evaluate((wrap) => ({
        content: wrap.scrollWidth,
        box: wrap.clientWidth,
      }));
      expect
        .soft(table.content, `${name}'s table scrolls in its box`)
        .toBeLessThanOrEqual(table.box);
      const suffix = look === "light" ? "" : `-${look}`;
      await saveScreenshot(page, `areas-${name.toLowerCase()}${suffix}`, testInfo);
    }
    const shown = await page.locator("main").innerText();
    if (look === "metric") expect.soft(shown).not.toMatch(/\d(″| ft\b| mph\b| mi\b)/);
    else expect.soft(shown).toMatch(/\d″/);
  });
}

/** The headings of the column group that shows, without "Area". */
const pinnedHeadings = (page: Page) =>
  page.locator(".areas-table thead th:not(.col-area)").filter({ visible: true });

/** Each heading's left edge and width against those of the numbers under it, in every row that shows. */
function misaligned(page: Page): Promise<string[]> {
  return page.locator(".areas-table").evaluate((table) => {
    const edges = (cells: Iterable<Element>) =>
      [...cells]
        .filter((cell) => cell.checkVisibility())
        .map((cell) => cell.getBoundingClientRect())
        .map(({ left, width }) => `${Math.round(left)}+${Math.round(width)}`)
        .join(" ");
    const headings = edges(table.querySelectorAll("thead th:not(.col-area)"));
    return [...table.querySelectorAll("tbody tr")]
      .map((row) => edges(row.querySelectorAll("td")))
      .filter((cells) => cells !== headings)
      .map((cells) => `headings ${headings}, numbers ${cells}`);
  });
}

/**
 * The pinned block: where the headings end, and what else shows anywhere from the top of the screen
 * down to there, out to the chosen row's outline 4 px past each side of the rows.
 */
function pinned(page: Page): Promise<{ top: number; bottom: number; through: string[] }> {
  return page.locator(".areas-table thead").evaluate((head) => {
    const headings = [...head.querySelectorAll("th:not(.col-area)")]
      .filter((th) => th.checkVisibility())
      .map((th) => th.getBoundingClientRect());
    const top = Math.min(...headings.map((box) => box.top));
    const bottom = Math.max(...headings.map((box) => box.bottom));
    const { left, right } = head.getBoundingClientRect();
    const through: string[] = [];
    for (let y = 1; y < bottom; y += 3) {
      for (let x = left + 1; x < right; x += 3) {
        const hit = document.elementFromPoint(x, y);
        // Above the headings is the status bar's cover, which is `main`'s own.
        const covered = y < top ? hit?.matches("main") : head.contains(hit);
        if (!covered) through.push(`${Math.round(x)},${y}: ${hit?.className}`);
      }
    }
    return { top, bottom, through: through.slice(0, 5) };
  });
}

/** Scrolls until the fourth area's row starts above the screen, so rows are behind the headings. */
const scrollDownTheList = (page: Page) =>
  page
    .locator(".areas-table tbody tr:not(.area-elevation)")
    .nth(3)
    .evaluate((row) => window.scrollBy(0, row.getBoundingClientRect().top + 20));

// A phone's stacked table pins its column headings while the list scrolls (MEDI-990). 47 px is a
// notched phone's top safe area, as the home-screen app may have it.
for (const [width, safeTop] of [
  [360, 0],
  [390, 0],
  [390, 47],
] as const) {
  test(`GivenALongListAt_${width}pxWithATopInsetOf_${safeTop}_WhenScrolled_ThenTheHeadingsStayInViewAndLinedUp`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    test.skip(testInfo.project.name !== "phone", "the test sets its own width");
    await page.setViewportSize({ width, height: 800 });
    const browser = await context.newCDPSession(page);
    await browser.send("Emulation.setSafeAreaInsetsOverride", { insets: { top: safeTop } });
    await keepInside(context, baseURL!);
    await context.addCookies([{ name: SESSION_COOKIE, value: "many-areas", url: baseURL! }]);
    await page.goto(AREAS.path);
    await settle(page, AREAS.maps);
    await expect(page.locator(".areas-table tbody tr:not(.area-elevation)")).toHaveCount(8);
    // The fourth area, with its other elevation open, is also chosen, so its outline passes behind.
    const fourth = page.locator(".areas-table tbody tr:not(.area-elevation)").nth(3);
    await fourth.getByRole("button", { name: /more elevation/ }).click();
    await fourth.locator("td.col-snow").first().click();
    await expect(page.locator(".areas-table tr[aria-current]")).toHaveCount(1);
    await scrollDownTheList(page);

    const checkPinned = async (when: string) => {
      const { top, bottom, through } = await pinned(page);
      expect.soft(top, `${when}: the headings' top`).toBe(safeTop);
      // At 360 px a sorted "Last 24 h" or "Next 24 h" puts its mark on a third line.
      expect
        .soft(bottom - safeTop, `${when}: the headings' height`)
        .toBeLessThanOrEqual(width === 390 ? 64 : 80);
      expect.soft(through, `${when}: shows over the headings`).toEqual([]);
      expect.soft(await misaligned(page), `${when}: columns out of line`).toEqual([]);
      await expectNoSidewaysScroll(page, when);
    };
    await expect(pinnedHeadings(page)).toHaveText([
      "Last 24 h",
      "Next 24 h",
      "3 days",
      "7 days",
      "14 days",
    ]);
    await checkPinned("Snow");
    // What the screen shows, not the full page.
    await page.screenshot({ path: join(SCREENSHOTS, `areas-pinned-${width}-${safeTop}.png`) });

    // A tap on a pinned heading sorts, and the sort's mark still fits.
    for (const name of ["Last 24 h", "Next 24 h", "3 days", "7 days", "14 days"]) {
      const heading = page.getByRole("columnheader", { name });
      await heading.getByRole("button").click();
      await expect(heading).toHaveAttribute("aria-sort", "descending");
      await scrollDownTheList(page);
      await checkPinned(`sorted by ${name}`);
    }

    // The buttons have scrolled away, so each is pressed from a script, which doesn't scroll to it.
    for (const [name, headings] of COLUMN_BUTTONS) {
      await page
        .getByRole("group", { name: "Columns to show" })
        .getByRole("button", { name, exact: true })
        .evaluate((button: HTMLButtonElement) => button.click());
      // "Contain": the sorted heading ends in its mark.
      await expect.soft(pinnedHeadings(page), name).toContainText([...headings]);
      await scrollDownTheList(page);
      await checkPinned(name);
    }

    // Shift+Tab up the list from its last control: none ends up behind the headings, also at their
    // tallest, sorted by "Last 24 h".
    await page.getByRole("columnheader", { name: "Last 24 h" }).getByRole("button").click();
    const controls = page.locator(".areas-table tbody :is(a, button)").filter({ visible: true });
    await controls.last().focus();
    const hidden: string[] = [];
    for (let i = (await controls.count()) - 1; i > 0; i--) {
      await page.keyboard.press("Shift+Tab");
      const focus = await page.evaluate(() => ({
        text: document.activeElement!.textContent,
        top: document.activeElement!.getBoundingClientRect().top,
        head: document.querySelector(".areas-table thead")!.getBoundingClientRect().bottom,
      }));
      if (focus.top < focus.head) hidden.push(`${focus.text}: ${focus.top} px`);
    }
    expect.soft(hidden, "focused controls behind the headings").toEqual([]);

    // Shift+Tab from the first pinned heading reaches "Area", whose line had scrolled away.
    await scrollDownTheList(page);
    await page.getByRole("columnheader", { name: "Last 24 h" }).getByRole("button").click();
    await scrollDownTheList(page);
    await page.keyboard.press("Shift+Tab");
    const area = page.locator(".areas-table thead .col-area button");
    await expect(area).toBeFocused();
    const shown = await area.evaluate((button) => {
      const { top, bottom, left, width } = button.getBoundingClientRect();
      const hit = document.elementFromPoint(left + width / 2, (top + bottom) / 2);
      const ring = getComputedStyle(button);
      const out = parseFloat(ring.outlineOffset) + parseFloat(ring.outlineWidth);
      return { top: top - Math.max(0, out), hit: button.contains(hit) };
    });
    expect.soft(shown.top, "the focused Area button's ring").toBeGreaterThanOrEqual(safeTop);
    expect.soft(shown.hit, "the focused Area button shows").toBe(true);
    await page.screenshot({ path: join(SCREENSHOTS, `areas-pinned-area-${width}-${safeTop}.png`) });
  });
}

for (const [name, html] of [
  ["AMapHiddenByStyles", '<div class="map-frame" style="display: none">Map</div>'],
  // React keeps a streamed part in a hidden element until it puts it in its place.
  ["AMapInAPartNeverShown", '<div hidden><div class="map-frame">Map</div></div>'],
] as const) {
  test(`Given${name}_WhenScrolledTo_ThenItGivesUpInTimeForTheScreenshot`, async ({ page }) => {
    test.setTimeout(20_000);
    await page.setContent(html);
    const frame = page.locator(".map-frame");
    await expect(frame).toHaveCount(1);
    expect(await scrollToMap(frame)).toBe(false);
    expect((await page.screenshot({ fullPage: true })).length).toBeGreaterThan(0);
  });
}
