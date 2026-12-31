// Opens the main screens and saves a picture of each (MEDI-523, docs/features/browser-tests.md). A
// missing heading, a page that scrolls sideways, a console error or a request to an outside service
// fails; how a screen looks never does. The checks are soft, so a failing screen still gets its
// picture.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { TERRAIN_HOST, TILE_HOST } from "../lib/content-security-policy";
import { RED_MOUNTAIN_PASS, ROGERS_PASS, type TestArea } from "./stand-in-api";

const forecastPath = ({ id, latitude, longitude }: TestArea) =>
  `/forecast?latitude=${latitude}&longitude=${longitude}&area=${id}`;

interface Screen {
  /** The start of the picture's file name. */
  name: string;
  path: string;
  heading: string;
  signedOut?: true;
  theme?: "dark";
}

const SCREENS: Screen[] = [
  { name: "sign-in", path: "/sign-in", heading: "Sign in", signedOut: true },
  { name: "areas", path: "/areas", heading: "Areas" },
  { name: "areas-dark", path: "/areas", heading: "Areas", theme: "dark" },
  {
    name: "forecast-red-mountain-pass",
    path: forecastPath(RED_MOUNTAIN_PASS),
    heading: RED_MOUNTAIN_PASS.name,
  },
  {
    name: "forecast-red-mountain-pass-dark",
    path: forecastPath(RED_MOUNTAIN_PASS),
    heading: RED_MOUNTAIN_PASS.name,
    theme: "dark",
  },
  { name: "forecast-rogers-pass", path: forecastPath(ROGERS_PASS), heading: ROGERS_PASS.name },
];

/** Stands in for the map's base style: land and no towns, so the zones and pins still draw. */
const BLANK_MAP = {
  version: 8,
  sources: {},
  layers: [{ id: "land", type: "background", paint: { "background-color": "#eef0ea" } }],
};

/** Stands in for every terrain tile: 256 by 256 pixels, all at sea level. */
const FLAT_TILE = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAQAAAAEAAQMAAABmvDolAAAAA1BMVEWAAABGTyZaAAAAH0lEQVR42u3BAQ0AAADCoPdPbQ43oAAAAAAAAAAAvg0hAAABYOSdlwAAAABJRU5ErkJggg==",
  "base64",
);

/** Answers the map's two tile hosts here, and blocks and lists every other outside request. */
async function keepInside(context: BrowserContext, appOrigin: string): Promise<string[]> {
  const blocked: string[] = [];
  // The page reads both hosts' answers from its own origin.
  const headers = { "access-control-allow-origin": "*" };
  await context.route(
    (url) => url.origin !== appOrigin,
    async (route) => {
      const url = new URL(route.request().url());
      if (url.origin === TILE_HOST) return route.fulfill({ headers, json: BLANK_MAP });
      if (url.origin === TERRAIN_HOST) {
        return route.fulfill({ headers, contentType: "image/png", body: FLAT_TILE });
      }
      blocked.push(url.href);
      return route.abort();
    },
  );
  return blocked;
}

/** Waits for the parts the server streams in and for the maps, which start once scrolled to. */
async function settle(page: Page) {
  await expect.soft(page.getByText(/^Loading/)).toHaveCount(0);
  for (const map of await page.locator(".map-frame").all()) await map.scrollIntoViewIfNeeded();
  await expect.soft(page.locator('.map-frame[data-base="pending"]')).toHaveCount(0);
  await page.evaluate(async () => {
    window.scrollTo(0, 0);
    await document.fonts.ready;
  });
}

for (const screen of SCREENS) {
  test.describe(screen.name, () => {
    test.use({ colorScheme: screen.theme ?? "light" });

    test("has its heading, fits the width and logs no error", async ({
      page,
      context,
      baseURL,
    }, testInfo) => {
      const errors: string[] = [];
      page.on("console", (message) => {
        if (message.type() === "error") errors.push(message.text());
      });
      page.on("pageerror", (error) => errors.push(String(error)));
      const blocked = await keepInside(context, baseURL!);
      if (!screen.signedOut) {
        // The web server only looks for the cookie; the API decides whose it is, and the stand-in
        // accepts any.
        await context.addCookies([{ name: "medi_session", value: "e2e", url: baseURL! }]);
      }

      await page.goto(screen.path);
      await expect
        .soft(page.getByRole("heading", { level: 1, name: screen.heading, exact: true }))
        .toBeVisible();
      await settle(page);

      const width = await page.evaluate(() => ({
        page: document.documentElement.scrollWidth,
        window: window.innerWidth,
      }));
      expect.soft(width.page, "the page scrolls sideways").toBeLessThanOrEqual(width.window);
      await page.screenshot({
        path: `e2e-screenshots/${screen.name}-${testInfo.project.name}.png`,
        fullPage: true,
      });
      expect.soft(blocked, "requests to outside services").toEqual([]);
      expect.soft(errors, "console errors").toEqual([]);
    });
  });
}
