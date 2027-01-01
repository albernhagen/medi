// The small controls on a phone (MEDI-650): a finger that lands within 22 px of a control's middle, or
// of a marker's on the map, reaches it, though it is drawn smaller. It sets its own width and a touch
// screen, so it runs in the phone project only.
import { expect, test, type Locator, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { project } from "../app/areas/areas-map";
import { BASE_STYLE_URL } from "../app/areas/map-style";
import { keepInside } from "./outside-hosts";

const US = "/forecast?latitude=37.8989&longitude=-107.7128";
const CANADA = "/forecast?latitude=51.3012&longitude=-117.5203";
/** design.md's target, from its middle to its side. */
const REACH = 22;

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
test.beforeEach(async ({ context, baseURL }, testInfo) => {
  test.skip(testInfo.project.name !== "phone", "the tests set their own width");
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

/** Which sides of a 44 by 44 px box round a control's middle don't reach it, 1 px in for rounding. */
function missedSides(control: Locator): Promise<string[]> {
  return control.evaluate((element, reach) => {
    element.scrollIntoView({ block: "center" });
    // A link that wraps is pressed on either line; its longer one is measured.
    const box = [...element.getClientRects()].sort((a, b) => b.width - a.width)[0]!;
    const [x, y] = [box.left + box.width / 2, box.top + box.height / 2];
    const sides = { left: [-1, 0], right: [1, 0], top: [0, -1], bottom: [0, 1] };
    return Object.entries(sides)
      .filter(([, [dx, dy]]) => {
        const hit = document.elementFromPoint(x + dx! * (reach - 1), y + dy! * (reach - 1));
        return !element.contains(hit);
      })
      .map(([side]) => side);
  }, REACH);
}

/** At least `count` controls show and each answers 44 px both ways, again if a part was still coming in. */
async function expectTargets(controls: Locator, count = 1) {
  const shown = controls.filter({ visible: true });
  await expect(async () => {
    expect(await shown.count()).toBeGreaterThanOrEqual(count);
    for (const one of await shown.all()) {
      expect(await missedSides(one), await one.innerText()).toEqual([]);
    }
  }).toPass({ timeout: 10_000 });
}

const settled = (page: Page) => expect(page.getByText(/^Loading\b/)).toHaveCount(0);

for (const [name, path, control, count] of [
  ["TheStormsSnowTypeWord", CANADA, ".snow-type-word", 1],
  ["OverviewLinks", CANADA, ".standalone-link", 3],
  ["AvalancheLinks", `${US}&view=avalanche`, ".standalone-link", 2],
  ["CanadianAvalancheLinks", `${CANADA}&view=avalanche`, ".standalone-link", 2],
  ["VideoLinks", `${US}&view=tomer`, ".standalone-link", 1],
  ["DiscussionLinks", `${US}&view=discussion`, ".standalone-link", 1],
  ["TownForecastLinks", `${CANADA}&view=discussion`, ".standalone-link", 1],
  ["CompareASeason", `${US}&view=snowpack`, ".season-compare label", 1],
  ["SnowpackLinks", `${CANADA}&view=snowpack`, ".standalone-link", 3],
] as const) {
  test(`Given${name}_WhenTouchedNearTheirMiddle_ThenTheTargetIs44PxBothWays`, async ({ page }) => {
    await page.goto(path);
    await settled(page);
    await expectTargets(page.locator(control), count);
  });
}

// The weather.gc.ca link ends right above it, and its larger target must not take the button's taps.
test("GivenAWeatherAlert_WhenItsTitleIsTouchedAnywhere_ThenTheTouchReachesItsButton", async ({
  page,
}) => {
  await page.goto(`${CANADA}&view=avalanche`);
  await settled(page);
  const missed = await page
    .locator(".alert summary")
    .first()
    .evaluate((summary) => {
      summary.scrollIntoView({ block: "center" });
      const box = summary.getBoundingClientRect();
      const spots: string[] = [];
      for (let y = 1; y < box.height; y += 3) {
        for (let x = 1; x < box.width; x += 6) {
          const hit = document.elementFromPoint(box.left + x, box.top + y);
          if (!summary.contains(hit)) spots.push(`${x},${y}: ${hit?.textContent}`);
        }
      }
      return spots;
    });
  expect(missed).toEqual([]);
});

// A phone's day cards leave the word out.
test("GivenATablet_WhenADayCardsSnowTypeIsTouched_ThenTheTargetIs44PxBothWays", async ({
  page,
}) => {
  await page.setViewportSize({ width: 820, height: 1180 });
  await page.goto(US);
  await settled(page);
  await expectTargets(page.locator(".day-card .snow-type-word"));
});

test("GivenTheAreasTableWithNoMap_ThenNoHiddenShowOnMapButtonTakesTheFocus", async ({ page }) => {
  await page.goto("/areas-table");
  await expect(page.locator(".areas-table .area-name")).toHaveCount(2);
  await expect(page.locator(".show-on-map").filter({ visible: true })).toHaveCount(0);
  // With a map, a phone shows the button on every row.
  await page.goto("/areas");
  await expectTargets(page.locator(".show-on-map"), 2);
});

/**
 * Where to touch each marker that can be pressed: 20 px from its middle, on a side where no other one
 * and no avalanche's dot is nearer, as the nearest of them takes the press. The plain map is laid out
 * under the base map with the same first view, so it gives both; `dots` are in its own coordinates.
 */
function touches(page: Page, dots: readonly { x: number; y: number }[]) {
  return page.locator("#nearby-map .map-frame:visible").evaluate((frame, dots) => {
    const toScreen = frame.querySelector(".map-area")!.closest("svg")!.getScreenCTM()!;
    const others = dots.map(({ x, y }) => new DOMPoint(x, y).matrixTransform(toScreen));
    const markers = [...frame.querySelectorAll('.map-area[role="button"]')].map((marker) => {
      const box = marker.querySelector(".map-pin")!.getBoundingClientRect();
      return {
        name: marker.getAttribute("aria-label")!.split(/[,:]/)[0]!,
        station: marker.querySelector("rect") !== null,
        x: box.left + box.width / 2,
        y: box.top + box.height / 2,
      };
    });
    const shown = frame.getBoundingClientRect();
    // The user's other area is far outside the first view.
    const inFrame = markers.filter(
      ({ x, y }) => x > shown.left && x < shown.right && y > shown.top && y < shown.bottom,
    );
    return inFrame.map((marker) => {
      const spots = Array.from({ length: 16 }, (_, i) => ({
        x: marker.x + 20 * Math.cos((i * Math.PI) / 8),
        y: marker.y + 20 * Math.sin((i * Math.PI) / 8),
      }));
      // The side where the next marker is the farthest behind, so a fraction of a pixel decides nothing.
      const room = (spot: { x: number; y: number }) =>
        Math.min(
          ...[...markers.filter((other) => other !== marker), ...others].map((other) =>
            Math.hypot(other.x - spot.x, other.y - spot.y),
          ),
        );
      return { ...marker, spot: spots.toSorted((a, b) => room(b) - room(a))[0]! };
    });
  }, dots);
}

for (const map of ["ready", "failed"] as const) {
  test(`GivenTheMapsViewsMapIs_${map}_WhenAMarkerIsTouched20PxAway_ThenItIsSelected`, async ({
    page,
    context,
  }) => {
    // Without its style the base map gives up and the plain map stays.
    if (map === "failed") await context.route(BASE_STYLE_URL, (route) => route.abort());
    // The base map draws the reported avalanches too; the plain map asks for none.
    const answered =
      map === "ready"
        ? page.waitForResponse((response) => response.url().includes("/areas/avalanches?"))
        : null;
    await page.goto(`${US}&view=maps&places=on`);
    await settled(page);
    const frame = page.locator("#nearby-map .map-frame:visible");
    const show = () => frame.evaluate((box) => box.scrollIntoView({ block: "center" }));
    await show();
    await expect(frame).toHaveAttribute("data-base", map);
    let dots: { x: number; y: number }[] = [];
    if (answered) {
      const body = (await (await answered).json()) as {
        map: { avalanches: { latitude: number; longitude: number }[] };
      };
      dots = body.map.avalanches.map(project);
      expect(dots.length).toBeGreaterThan(0);
      await expect(page.locator(".avalanche-status:visible")).toContainText(
        "reported in this view",
      );
    }
    const markers = await touches(page, dots);
    expect(markers.filter((m) => m.station)).toHaveLength(3);
    expect(markers.filter((m) => !m.station).length).toBeGreaterThan(0);
    for (const [i, { name }] of markers.entries()) {
      await show();
      const { spot } = (await touches(page, dots))[i]!;
      await page.touchscreen.tap(spot.x, spot.y);
      await expect.soft(page.locator(".map-card-name"), name).toHaveText(name);
      // One card at a time: the area's own comes back when this one is closed.
      await expect.soft(page.locator(".map-card")).toHaveCount(1);
      const close = page.locator(".map-card").getByRole("button", { name: "Close" });
      if (await close.isVisible()) await close.tap();
      // Two taps close together and soon after each other zoom the map.
      await page.waitForTimeout(600);
    }
  });
}
