// The area page's Maps view in a real browser (MEDI-811): what it draws and asks for, the choices in the
// address, its size on a phone, one finger scrolling past it, and what it says when the map or NOAA fails.
import { expect, test, type Page, type Request } from "@playwright/test";
import { BASE_STYLE_URL } from "../app/areas/map-style";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const MAPS = `${AREA}&view=maps`;

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await signIn(context, baseURL!, "browser-test");
});

const signIn = (
  context: { addCookies: (cookies: { name: string; value: string; url: string }[]) => unknown },
  url: string,
  value: string,
) => context.addCookies([{ name: SESSION_COOKIE, value, url }]);

const frame = (page: Page) => page.locator("#nearby-map .map-frame:visible");
const background = (page: Page, name: string) => page.getByRole("button", { name, exact: true });
const card = (page: Page) => page.locator(".map-card");

/** The browser's requests to the view's own routes, as the last part of each path. */
function watch(page: Page): { maps: string[]; all: Request[] } {
  const seen = { maps: [] as string[], all: [] as Request[] };
  page.on("request", (request) => {
    seen.all.push(request);
    const { pathname } = new URL(request.url());
    if (pathname.startsWith("/forecast/maps/")) seen.maps.push(pathname.slice(15));
  });
  return seen;
}

async function opened(page: Page, state = "ready") {
  await expect(frame(page)).toHaveAttribute("data-base", state);
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
}

test("GivenTheMapsView_WhenItOpens_ThenSnowStationsKeyAndDateShow_WithFewRequests", async ({
  page,
}, testInfo) => {
  const seen = watch(page);
  await page.goto(MAPS);
  await opened(page);
  await expect(background(page, "Snow depth")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("list", { name: "Snow depth key" })).toBeVisible();
  await expect(
    page.getByText(/Estimated by NOAA's daily snow analysis on a 1 km grid/),
  ).toBeVisible();
  await expect(card(page)).toContainText("NOAA estimates");
  await expect(card(page)).toContainText("North Bowl SNOTEL, 1 mile away, measured 48");
  await expect(card(page)).toContainText("Danger today");
  const size = await frame(page).evaluate((box) => {
    const { left, width, height } = box.getBoundingClientRect();
    return { left, width, height, window: window.innerWidth, content: document.body.scrollWidth };
  });
  const phone = testInfo.project.name === "phone";
  expect(size.height).toBe(phone ? 440 : 560);
  if (phone) expect([size.left, size.width]).toEqual([0, size.window]);
  await page.screenshot({ path: testInfo.outputPath("maps.png"), fullPage: true });

  // docs/features/rate-limit.md counts these: one point, one list, and at most 4 pictures.
  expect(seen.maps.filter((path) => !path.startsWith("tiles/")).sort()).toEqual([
    "point",
    "stations",
  ]);
  const tiles = seen.maps.filter((path) => path.startsWith("tiles/"));
  expect(tiles.length).toBeGreaterThan(0);
  expect(tiles.length).toBeLessThanOrEqual(4);
  expect(tiles.every((path) => path.startsWith("tiles/depth/7/"))).toBe(true);
  // Closer, the same pictures are enlarged.
  await page.getByRole("button", { name: "Zoom in" }).click();
  await page.waitForTimeout(1_000);
  expect(seen.maps.filter((path) => path.startsWith("tiles/"))).toHaveLength(tiles.length);
});

test("GivenABackgroundAndSwitches_WhenPicked_ThenKeyMapAndAddressFollow_AndTheLinkOpensTheSame", async ({
  page,
}, testInfo) => {
  const seen = watch(page);
  await page.goto(MAPS);
  await opened(page);
  await background(page, "Snow water").click();
  await expect(page).toHaveURL(/[?&]map=water&show=stations/);
  await expect(page.getByText("Less water on the left")).toBeVisible();
  await expect.poll(() => seen.maps.some((path) => path.startsWith("tiles/water/"))).toBe(true);
  await opened(page);
  await background(page, "Danger").click();
  await page.getByRole("checkbox", { name: "Stations" }).uncheck();
  await page.getByRole("checkbox", { name: "Places" }).check();
  await expect(page).toHaveURL(/[?&]map=danger&show=places/);
  await expect(page.getByRole("list", { name: "Avalanche danger key" })).toBeVisible();
  await opened(page);
  await page.screenshot({ path: testInfo.outputPath("maps-danger.png"), fullPage: true });

  await page.reload();
  await opened(page);
  await expect(background(page, "Danger")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("checkbox", { name: "Stations" })).not.toBeChecked();
  await expect(page.getByRole("checkbox", { name: "Places" })).toBeChecked();
});

test("GivenAPressOnAPlaceAndOnAStation_ThenEachOpensItsCard", async ({ page }, testInfo) => {
  await page.goto(MAPS);
  await opened(page);
  await frame(page).scrollIntoViewIfNeeded();
  const box = (await frame(page).boundingBox())!;
  await page.mouse.click(box.x + box.width / 2 + 60, box.y + box.height / 2 + 90);
  await expect(page.getByRole("region", { name: "Selected place" })).toContainText(
    "NOAA estimates",
  );
  await expect(card(page)).toHaveCount(1);
  await expect(card(page)).toContainText("Zone:");
  await expect(card(page).getByRole("link", { name: "Open forecast" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("maps-place.png"), fullPage: true });

  await page.getByText("List of these stations").click();
  await page.getByRole("button", { name: /^Cabin Creek SNOTEL/ }).click();
  const station = page.getByRole("region", { name: "Selected snow station" });
  await expect(station).toContainText("Cabin Creek SNOTEL");
  await expect(station).toContainText("31");
  await expect(station.getByRole("link")).toHaveAttribute("href", /sitenum=901$/);
  await expect(station).toBeInViewport();
});

test("GivenAnotherView_WhenItOpens_ThenNoMapCodeAndNoMapRequest_AndAnOldMapLinkOpensMaps", async ({
  page,
  request,
}) => {
  /** Whether any script the page asked for has the map's own code in it. */
  const hasMapCode = async (seen: Request[]) => {
    const scripts = new Set(seen.map((r) => r.url()).filter((url) => /\/_next\/.*\.js/.test(url)));
    for (const url of scripts) {
      const text = await (await request.get(url)).text();
      if (text.includes("medi-hillshade") || text.includes("maplibregl")) return true;
    }
    return false;
  };
  for (const view of ["overview", "charts", "avalanche", "snowpack"]) {
    const seen = watch(page);
    await page.goto(`${AREA}&view=${view}`, { waitUntil: "networkidle" });
    await expect(page.locator(".map-frame")).toHaveCount(0);
    expect(seen.maps, view).toEqual([]);
    expect(await hasMapCode(seen.all), view).toBe(false);
  }
  const seen = watch(page);
  await page.goto("about:blank");
  await page.goto(`${AREA}#nearby-map`);
  await expect(page).toHaveURL(`${AREA}&view=maps#nearby-map`);
  await opened(page);
  expect(await hasMapCode(seen.all)).toBe(true);
});

test("GivenTheDetailedMapCantLoad_ThenThePlainMapShowsAndSaysWhySnowIsOff", async ({
  page,
  context,
}, testInfo) => {
  await context.route(BASE_STYLE_URL, (route) => route.abort());
  await page.goto(MAPS);
  await opened(page, "failed");
  await expect(page.getByText("the plain map is shown")).toBeVisible();
  await expect(page.getByText("they are drawn on the detailed map")).toBeVisible();
  for (const name of ["Snow depth", "Snow water"])
    await expect(background(page, name)).toBeDisabled();
  await expect(background(page, "Danger")).toHaveAttribute("aria-pressed", "true");
  await expect(frame(page).locator("svg rect.map-pin").first()).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("maps-plain.png"), fullPage: true });
});

for (const [status, words] of [
  [502, "Bare map doesn't mean no snow there."],
  [429, "too many requests"],
] as const) {
  test(`GivenTheSnowMapAnswers${status}_ThenItSaysSoAndTryAgainAsksAgain`, async ({
    page,
    context,
    baseURL,
  }) => {
    await signIn(context, baseURL!, `snow-map-${status}-${crypto.randomUUID()}`);
    const seen = watch(page);
    await page.goto(MAPS);
    await opened(page);
    await expect(page.getByRole("alert").filter({ hasText: words }).first()).toBeVisible();
    const before = seen.maps.length;
    await page.getByRole("button", { name: "Try again" }).first().click();
    await expect.poll(() => seen.maps.length).toBeGreaterThan(before);
  });
}

test.describe("on a phone", () => {
  test.use({ hasTouch: true });

  for (const width of [360, 390]) {
    test(`Given${width}px_ThenControlsAreTall_NothingScrollsSideways_AndOneFingerScrollsPastTheMap`, async ({
      page,
      context,
    }, testInfo) => {
      test.skip(testInfo.project.name !== "phone", "the test sets its own width");
      await page.setViewportSize({ width, height: 844 });
      await page.goto(MAPS);
      await opened(page);
      const short = await page.evaluate(() =>
        [...document.querySelectorAll<HTMLElement>("#maps :is(a, button, summary, label)")]
          // A credit inside a sentence may stay text-sized (design.md, Touch targets).
          .filter(
            (control) => control.checkVisibility() && !control.closest(".map-note, .base-map"),
          )
          .map((control) => ({ text: control.innerText, height: control.offsetHeight }))
          .filter(({ height }) => height < 44),
      );
      expect(short.filter(({ text }) => !/map$|Center$/.test(text))).toEqual([]);
      const fits = await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      );
      expect(fits, "the page doesn't scroll sideways").toBe(true);
      await page.screenshot({ path: testInfo.outputPath(`maps-${width}.png`) });

      // The finger lands on the map, which is part of the way up the screen.
      await page.evaluate(() => window.scrollTo(0, 0));
      const box = (await frame(page).boundingBox())!;
      expect(box.y + 120).toBeLessThan(844 - 80);
      const client = await context.newCDPSession(page);
      const finger = (type: string, y?: number) =>
        client.send("Input.dispatchTouchEvent", {
          type: type as "touchStart",
          touchPoints: y === undefined ? [] : [{ x: width / 2, y }],
        });
      await finger("touchStart", box.y + 100);
      for (let up = 15; up <= 255; up += 15) await finger("touchMove", box.y + 100 - up);
      await finger("touchEnd");
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(200);
    });
  }
});
