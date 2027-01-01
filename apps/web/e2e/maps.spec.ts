// The area page's Maps view in a real browser (MEDI-811): the snow on the map, what each view asks for, one
// finger past the map, and the sizes on a phone.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { BASE_STYLE_URL } from "../app/areas/map-style";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";

async function signIn(context: BrowserContext, baseURL: string, token = "browser-test") {
  await keepInside(context, baseURL);
  await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);
}

/** What the page asks Medi for the map, by route, and the map library's own worker. */
function mapRequests(page: Page) {
  const asked: string[] = [];
  page.on("request", (request) => {
    const { pathname } = new URL(request.url());
    if (/\/forecast\/maps\/|maplibre|openfreemap/.test(request.url())) asked.push(pathname);
  });
  return asked;
}

const frame = (page: Page) => page.locator("#nearby-map .map-frame:visible");
const settled = (page: Page) => expect(page.getByText(/^Loading\b/)).toHaveCount(0);

async function openMaps(page: Page, query = "") {
  await page.goto(`${AREA}&view=maps${query}`);
  await expect(frame(page)).toHaveAttribute("data-base", "ready");
  await settled(page);
}

async function expectFits(page: Page) {
  const found = await page.evaluate(() => {
    const shown = (element: Element) => {
      const { width, height } = element.getBoundingClientRect();
      return width > 1 && height > 1 && getComputedStyle(element).visibility !== "hidden";
    };
    // A radio button's and a checkbox's target is its label.
    const controls = [
      ...document.querySelectorAll("#maps label, #maps summary, #maps button, #maps .map-open"),
    ].filter(shown);
    return {
      content: document.documentElement.scrollWidth,
      window: window.innerWidth,
      small: controls
        .filter((element) => element.getBoundingClientRect().height < 43.5)
        .map((element) => element.textContent),
      count: controls.length,
    };
  });
  expect(found.content, "the page scrolls sideways").toBeLessThanOrEqual(found.window);
  expect(found.count).toBeGreaterThan(6);
  expect(found.small, "controls under 44 px tall").toEqual([]);
}

for (const scheme of ["light", "dark"] as const) {
  test(`GivenTheMapsView_In_${scheme}_WhenItOpens_ThenSnowStationsKeyAndDate_AndNothingIsCut`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.emulateMedia({ colorScheme: scheme });
    const asked = mapRequests(page);
    await openMaps(page);
    await expect
      .poll(() => asked.filter((path) => path.includes("/snow/depth/")).length)
      .toBeGreaterThan(0);
    const pictures = asked.filter((path) => path.includes("/snow/"));
    expect(pictures.length, pictures.join()).toBeLessThanOrEqual(4);
    expect(asked.filter((path) => path.endsWith("/point"))).toHaveLength(1);
    expect(asked.filter((path) => path.endsWith("/stations"))).toHaveLength(1);
    await expect(page.locator(".snow-key")).toContainText("Snow depth, inches");
    await expect(page.locator(".map-note", { hasText: "Estimated by NOAA" })).toContainText(
      "Often lower than nearby stations.",
    );
    await expect(page.locator(".map-card")).toContainText("34″ of snow");
    await expect(page.locator(".map-card")).toContainText("Measured at Red Mountain Pass SNOTEL");
    const box = (await frame(page).boundingBox())!;
    const wide = testInfo.project.name === "desktop";
    expect(box.height).toBe(wide ? 560 : 440);
    if (!wide) expect([box.x, box.width]).toEqual([0, 360]);
    await expectFits(page);
    await page.screenshot({
      path: testInfo.outputPath(`maps-${scheme}-${testInfo.project.name}.png`),
      fullPage: true,
    });

    // Zoomed in, the same pictures are enlarged.
    await page.getByRole("button", { name: "Zoom in" }).click();
    await page.waitForTimeout(600);
    expect(asked.filter((path) => path.includes("/snow/"))).toEqual(pictures);
  });
}

test("GivenAnotherView_WhenItOpens_ThenNoMapCodeAndNoMapRequest_AndMapsStillOpensFromItsTab", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  const asked = mapRequests(page);
  const scripts: string[] = [];
  page.on("response", async (response) => {
    if (!response.url().endsWith(".js")) return;
    const text = await response.text().catch(() => "");
    // What only the map's own code says.
    if (/Every colour|List of these stations|maplibregl-canvas/.test(text))
      scripts.push(response.url());
  });
  for (const view of ["overview", "charts", "snowpack"]) {
    await page.goto(`${AREA}&view=${view}`);
    await settled(page);
  }
  await page.waitForLoadState("networkidle");
  expect([asked, scripts]).toEqual([[], []]);
  await expect(page.locator(".map-frame")).toHaveCount(0);
  await page
    .getByRole("navigation", { name: "Area sections" })
    .getByRole("link", { name: "Maps" })
    .click();
  await expect(frame(page)).toHaveAttribute("data-base", "ready");
  await expect.poll(() => scripts.length).toBeGreaterThan(0);
});

for (const scheme of ["light", "dark"] as const) {
  test(`GivenReportedAvalanchesIn_${scheme}_ThenDotsKeyAndCardOnTheSnow_AndNoRequestWhileOff`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.emulateMedia({ colorScheme: scheme });
    const queries: URLSearchParams[] = [];
    page.on("request", (request) => {
      const url = new URL(request.url());
      if (url.pathname === "/areas/avalanches") queries.push(url.searchParams);
    });
    await openMaps(page);
    const status = page.locator(".avalanche-status:visible");
    await expect(status).toContainText("reported in this view in the last 30 days.");
    expect(queries).toHaveLength(1);
    await expect(page.getByRole("list", { name: "Avalanche trigger key" })).toBeVisible();
    await expect(page.getByRole("link", { name: "All seasons and filters" })).toHaveAttribute(
      "href",
      "/areas?latitude=37.8989&longitude=-107.7128",
    );
    await expectFits(page);
    await frame(page).scrollIntoViewIfNeeded();
    // The dots are drawn after the answer.
    await page.waitForTimeout(600);
    await page.screenshot({
      path: testInfo.outputPath(`maps-avalanches-${scheme}-${testInfo.project.name}.png`),
    });

    await page.getByText("List of these avalanches").click();
    await page
      .getByRole("region", { name: "Reported avalanches" })
      .getByRole("listitem")
      .getByRole("button")
      .first()
      .click();
    const card = page.getByRole("region", { name: "Selected avalanche" });
    await expect(card).toContainText("Location as reported");
    await page.screenshot({
      path: testInfo.outputPath(`maps-avalanche-card-${scheme}-${testInfo.project.name}.png`),
    });
    await card.getByRole("button", { name: "Close" }).click();

    await page.getByRole("combobox", { name: "Time range" }).selectOption("This season");
    await expect(status).toContainText("this season.");
    expect(queries).toHaveLength(2);
    await page.getByRole("checkbox", { name: "Avalanches" }).click();
    await expect(page).toHaveURL(/avalanches=off/);
    await expect(status).toHaveCount(0);
    await page.getByRole("button", { name: "Zoom in" }).click();
    await page.waitForTimeout(1_500);
    expect(queries).toHaveLength(2);
  });
}

for (const scheme of ["light", "dark"] as const) {
  test(`GivenFieldReportsIn_${scheme}_WhenSwitchedOn_ThenDiamondsKeyAndCard_AndNoneAreAskedForWhileOff`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await signIn(context, baseURL!);
    await page.emulateMedia({ colorScheme: scheme });
    const asked: (string | null)[] = [];
    page.on("request", (request) => {
      const url = new URL(request.url());
      if (url.pathname === "/areas/avalanches") asked.push(url.searchParams.get("include"));
    });
    await openMaps(page);
    await expect(page.locator(".avalanche-status:visible")).toContainText("avalanches reported");
    expect(asked).toEqual([null]);
    const shot = (name: string) =>
      page.screenshot({
        path: testInfo.outputPath(`maps-${name}-${scheme}-${testInfo.project.name}.png`),
      });

    await page.getByRole("checkbox", { name: "Field reports" }).click();
    await expect(page).toHaveURL(/reports=on/);
    const section = page.getByRole("region", { name: "Field reports" });
    await expect(section).toContainText("field reports in this view in the last 30 days");
    expect(asked).toEqual([null, "reports"]);
    await expect(section.getByRole("list", { name: "Field report key" })).toContainText(
      "Field report noting cracking or collapsing",
    );
    await expectFits(page);
    await frame(page).scrollIntoViewIfNeeded();
    // The diamonds are drawn after the answer.
    await page.waitForTimeout(600);
    await shot("reports");

    await section.getByText("List of these field reports").click();
    const list = section.getByRole("listitem").getByRole("button");
    await list.filter({ hasText: "cracking and collapsing" }).click();
    const card = page.getByRole("region", { name: "Selected field report" });
    await expect(card).toContainText("from Red Mountain Pass");
    // A stranger's HTML stays text.
    await expect(card).toContainText("dug a <b>pit</b> at the trees.");
    await expect(card.getByRole("link", { name: "Original report" })).toHaveAttribute(
      "href",
      "https://avalanche.state.co.us/invented/field-1",
    );
    await shot("report-card");
    await card.getByRole("button", { name: "Close" }).click();

    await page.getByText("List of these avalanches").click();
    await page
      .getByRole("region", { name: "Reported avalanches" })
      .getByRole("listitem")
      .getByRole("button")
      .first()
      .click();
    const avalanche = page.getByRole("region", { name: "Selected avalanche" });
    await expect(avalanche.getByRole("region", { name: "Its field report" })).toContainText(
      "Cracking",
    );
    await shot("avalanche-with-report");
    await avalanche.getByRole("button", { name: "Close", exact: true }).click();

    // The report with an avalanche is counted once the avalanches are off.
    await expect(section).toContainText("5 field reports");
    await page.getByRole("checkbox", { name: "Avalanches" }).click();
    await expect.poll(() => asked.at(-1)).toBe("onlyReports");
    await expect(section).toContainText("6 field reports");
    // A press on a diamond: 6.4 km east and 3.2 km south of the middle, on a map 25 miles across.
    const box = (await frame(page).boundingBox())!;
    const pxPerKm = Math.min(box.width, box.height) / 40.2;
    await page.waitForTimeout(600);
    await frame(page).click({
      position: { x: box.width / 2 + 6.4 * pxPerKm, y: box.height / 2 + 3.2 * pxPerKm },
    });
    await expect(card).toContainText("Cracking and collapsing");
    await card.getByRole("button", { name: "Close" }).click();
    await page.getByRole("checkbox", { name: "Field reports" }).click();
    await expect(section).toHaveCount(0);
    const before = asked.length;
    await page.getByRole("button", { name: "Zoom in" }).click();
    await page.waitForTimeout(1_500);
    expect(asked).toHaveLength(before);
  });
}

test("GivenAnOldLinkToTheSmallMap_WhenOpened_ThenMapsShowsIt", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  await page.goto(`${AREA}#nearby-map`);
  await expect(page).toHaveURL(/view=maps/);
  await expect(frame(page)).toBeInViewport();
});

test("GivenAChoice_WhenThePageIsOpenedAgain_ThenTheSameMapOpens", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!);
  const asked = mapRequests(page);
  await openMaps(page);
  await page.getByRole("radio", { name: "Snow water" }).click();
  await page.getByRole("checkbox", { name: "Stations" }).click();
  await expect(page).toHaveURL(/map=water&stations=off/);
  await expect(page.locator(".snow-key")).toContainText("Snow water, inches");
  await expect.poll(() => asked.some((path) => path.includes("/snow/water/"))).toBe(true);
  await page.reload();
  await expect(frame(page)).toHaveAttribute("data-base", "ready");
  await expect(page.getByRole("radio", { name: "Snow water" })).toBeChecked();
  await expect(page.getByRole("checkbox", { name: "Stations" })).not.toBeChecked();
  await page.getByRole("radio", { name: "Danger" }).click();
  await expect(page).toHaveURL(/map=danger/);
  await expect(page.locator(".snow-key")).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Avalanche danger key" })).toBeVisible();
});

test("GivenNoNoaaDataOrNoBackgroundMap_ThenDangerShowsAndItSaysWhy", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await signIn(context, baseURL!, "no-snow-data");
  await openMaps(page);
  await expect(page.getByText("NOAA's snow map has no data here.")).toBeVisible();
  await expect(page.getByRole("radio", { name: "Danger" })).toBeChecked();
  await expect(page.getByRole("radio", { name: "Snow depth" })).toBeDisabled();
  await expect(page.getByText(/^List of these stations \(3\)/)).toBeVisible();
  await expectFits(page);
  await page.screenshot({ path: testInfo.outputPath("maps-no-data.png"), fullPage: true });

  await signIn(context, baseURL!);
  await context.route(BASE_STYLE_URL, (route) => route.abort());
  await page.goto(`${AREA}&view=maps`);
  await expect(frame(page)).toHaveAttribute("data-base", "failed");
  await expect(page.getByText(/because they need the background map/)).toBeVisible();
  await expect(page.locator(".map-zone.danger-4").first()).toBeAttached();
  await expectFits(page);
});

for (const width of [360, 390]) {
  for (const map of ["ready", "failed"] as const) {
    test(`GivenAPhone${width}pxWide_WhenOneFingerMovesOverTheMap_${map}_ThenThePageScrollsPastIt`, async ({
      browser,
      baseURL,
    }, testInfo) => {
      test.skip(testInfo.project.name !== "phone", "the test sets its own width");
      const context = await browser.newContext({
        baseURL: baseURL!,
        viewport: { width, height: 800 },
        hasTouch: true,
      });
      await signIn(context, baseURL!);
      if (map === "failed") await context.route(BASE_STYLE_URL, (route) => route.abort());
      const page = await context.newPage();
      await page.goto(`${AREA}&view=maps`);
      await expect(frame(page)).toHaveAttribute("data-base", map);
      await settled(page);
      await expectFits(page);
      await frame(page).evaluate((box) => box.scrollIntoView({ block: "center" }));
      const box = (await frame(page).boundingBox())!;
      const before = await page.evaluate(() => window.scrollY);
      const client = await context.newCDPSession(page);
      const x = Math.round(box.x + box.width / 2);
      const y = Math.round(box.y + box.height / 2);
      const send = (type: "touchStart" | "touchMove" | "touchEnd", up = 0) =>
        client.send("Input.dispatchTouchEvent", {
          type,
          touchPoints: type === "touchEnd" ? [] : [{ x, y: y - up }],
        });
      await send("touchStart");
      for (let up = 40; up <= 320; up += 40) await send("touchMove", up);
      await send("touchEnd");
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(before + 150);
      await expect(page.locator(".map-card-name")).toHaveText("Red Mountain Pass");
      await context.close();
    });
  }
}
