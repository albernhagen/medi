// What /forecast does with no point (MEDI-645): the page as the server renders it, mounted on a
// stand-in for the browser, with the saved areas from the API and the last forecast in storage.
import { act, type ComponentProps } from "react";
import type { Root } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom } from "../areas/fake-dom";
import type { ForecastState } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import { ForecastStart } from "./forecast-start";
import ForecastPage from "./page";
import { RememberForecast } from "./remember-forecast";
import { sampleForecast } from "./sample";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: () => {} }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => router,
}));
// The sub nav measures the page as it scrolls, which the stand-in for the browser can't.
vi.mock("./area-nav", () => ({ AreaNav: () => null, AreaLoadingHead: () => null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: (name: string) => ({ name, value: "token-1" }) }),
}));

const KEY = "medi.lastForecast";
const area = (id: string, name: string, latitude: number) => ({
  id,
  name,
  latitude,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-02-01T00:00:00Z",
});
/** Listed newest first, so the first by name is not the first in the list. */
const AREAS = [area("z1", "Telluride", 37.9), area("a1", "Mesa Lakes", 39.1)];
const FIRST_BY_NAME = "/forecast?latitude=39.1&longitude=-107.6&area=a1";
const remembered = (value: object) =>
  JSON.stringify({ latitude: 37.9, longitude: -107.6, area: "z1", elevation: null, ...value });

let root: Root | null = null;

afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  router.replace.mockReset();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

/** The page at /forecast, as the server renders it. `areas` null is an API that can't be read. */
async function render(areas: readonly object[] | null) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      areas ? new Response(JSON.stringify({ areas })) : new Response("{}", { status: 503 }),
    ),
  );
  return ForecastPage({ searchParams: Promise.resolve({}) });
}

/** The same page in a browser holding `stored`. */
async function open(areas: readonly object[] | null, stored: string | null = null) {
  const page = await render(areas);
  const dom = await mountOnFakeDom();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => (key === KEY ? stored : null),
    setItem: () => {},
  });
  root = dom.root;
  await act(async () => {
    dom.root.render(page);
    await (page.props as ComponentProps<typeof ForecastStart>).areas;
  });
  return dom.container;
}

describe("/forecast with no place", () => {
  it.each([
    ["a saved area", remembered({}), "/forecast?latitude=37.9&longitude=-107.6&area=z1"],
    [
      "a saved area at another elevation",
      remembered({ elevation: 12500 }),
      "/forecast?latitude=37.9&longitude=-107.6&area=z1&elevation=12500",
    ],
    [
      "a place that isn't saved",
      remembered({ latitude: 40.5, area: null }),
      "/forecast?latitude=40.5&longitude=-107.6",
    ],
  ])("GivenARememberedForecast of %s_WhenOpened_ThenGoesToIt", async (_what, stored, path) => {
    await open(AREAS, stored);
    expect(router.replace.mock.calls).toEqual([[path]]);
  });

  it("GivenNothingRememberedAndSavedAreas_WhenOpened_ThenGoesToTheFirstByName", async () => {
    await open(AREAS);
    expect(router.replace.mock.calls).toEqual([[FIRST_BY_NAME]]);
  });

  it("GivenNothingRememberedAndNoSavedAreas_WhenOpened_ThenShowsFindAPlace", async () => {
    const page = await open([]);
    expect(router.replace).not.toHaveBeenCalled();
    expect(page.textContent).toContain("Find a place");
  });

  it("GivenARememberedAreaSinceDeleted_WhenOpened_ThenGoesToTheFirstByName", async () => {
    await open(AREAS, remembered({ area: "gone" }));
    expect(router.replace.mock.calls).toEqual([[FIRST_BY_NAME]]);
  });

  it("GivenTheOnlyAreaWasDeleted_WhenOpened_ThenShowsFindAPlace", async () => {
    const page = await open([], remembered({ area: "gone" }));
    expect(router.replace).not.toHaveBeenCalled();
    expect(page.textContent).toContain("Find a place");
  });

  it("GivenTheAreasCantBeRead_WhenOpened_ThenGoesToTheRememberedForecast", async () => {
    await open(null, remembered({}));
    expect(router.replace.mock.calls).toEqual([
      ["/forecast?latitude=37.9&longitude=-107.6&area=z1"],
    ]);
  });

  it("GivenNoJavaScript_WhenRendered_ThenTheFindAPlaceMessageIsThere", async () => {
    const html = renderToStaticMarkup(await render(AREAS));
    expect(/<noscript>.*Find a place.*<\/noscript>/.test(html)).toBe(true);
  });

  // A page that waits for the areas streams behind loading.tsx, out of reach without JavaScript.
  it("GivenTheAreasAreSlow_WhenRendered_ThenThePageDoesntWaitForThem", async () => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.stubGlobal(
      "fetch",
      vi.fn(() => new Promise<Response>(() => {})),
    );
    const page = await ForecastPage({ searchParams: Promise.resolve({}) });
    expect(renderToStaticMarkup(page)).toContain("Find a place");
  });
});

describe("/forecast with a place", () => {
  /** What the page at this address asks the browser to remember, or undefined. */
  async function remembers(searchParams: Record<string, string>, areasRead = true) {
    const mesa = {
      ...area("a1", "Mesa Lakes", 39.1),
      elevations: [
        { label: "Base", feet: 10000 },
        { label: "Top", feet: 11500 },
      ],
    };
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        const { pathname } = new URL(url);
        if (pathname === "/areas" && areasRead) {
          return new Response(JSON.stringify({ areas: [mesa] }));
        }
        if (pathname === "/weather/forecast") return new Response(JSON.stringify(sampleForecast()));
        return new Response("{}", { status: 503 });
      }),
    );
    const page = await ForecastPage({ searchParams: Promise.resolve(searchParams) });
    // The page is inside the units (MEDI-898) and the elevation choices (MEDI-653).
    const inside = (node: object) =>
      (node as { props: { children: { props: object } } }).props.children;
    const screen = inside(inside(page));
    return (screen.props as { remember?: { props: object } | null }).remember?.props;
  }

  const point = { latitude: "39.1", longitude: "-107.6" };

  it("GivenASavedAreaAtAnotherElevation_WhenOpened_ThenRemembersItsIdAndElevation", async () => {
    expect(await remembers({ ...point, elevation: "11500" })).toEqual({
      latitude: 39.1,
      longitude: -107.6,
      area: "a1",
      elevation: 11500,
    });
  });

  it("GivenNoElevationInTheAddress_WhenOpened_ThenRemembersNone_SoItFollowsTheDefault (MEDI-653)", async () => {
    for (const elevation of [{}, { elevation: "9000" }]) {
      expect(await remembers({ ...point, ...elevation })).toMatchObject({ elevation: null });
    }
    expect(await remembers({ ...point, elevation: "10000" })).toMatchObject({ elevation: 10000 });
  });

  it("GivenAPlaceThatIsntSaved_WhenOpened_ThenRemembersThePointAlone", async () => {
    expect(await remembers({ latitude: "40.5", longitude: "-107.6", area: "a1" })).toEqual({
      latitude: 40.5,
      longitude: -107.6,
      area: null,
      elevation: null,
    });
  });

  // Without the areas the page can't tell the point is saved, and would keep it as a bare point.
  it("GivenTheAreasCantBeRead_WhenOpened_ThenRemembersNothingNew", async () => {
    expect(await remembers(point, false)).toBeUndefined();
  });
});

describe("the forecast screen", () => {
  const forecast = sampleForecast();
  const input = { latitude: "39.1", longitude: "-107.6" };
  const last = { latitude: 39.1, longitude: -107.6, area: "a1", elevation: null };

  /** What the screen in this state writes to the browser's storage. */
  async function written(state: ForecastState) {
    const dom = await mountOnFakeDom();
    // Next's links read the browser's `self`.
    vi.stubGlobal("self", globalThis);
    const setItem = vi.fn();
    vi.stubGlobal("localStorage", { getItem: () => null, setItem });
    root = dom.root;
    await act(async () =>
      dom.root.render(
        <ForecastScreen
          state={state}
          now={new Date("2026-02-20T00:30:00Z")}
          remember={<RememberForecast {...last} />}
        />,
      ),
    );
    return setItem.mock.calls;
  }

  it("GivenAForecastWithData_WhenShown_ThenItIsRemembered", async () => {
    expect(await written({ status: "ready", input, forecast })).toEqual([
      [KEY, JSON.stringify(last)],
    ]);
  });

  it.each<[string, ForecastState]>([
    [
      "no data",
      {
        status: "ready",
        input,
        forecast: {
          ...forecast,
          models: [],
          hourly: { times: [], models: [] },
          daily: { dates: [], models: [] },
        },
      },
    ],
    ["that failed", { status: "failed", input, failure: "unavailable" }],
  ])("GivenAForecast with %s_WhenShown_ThenNothingIsRemembered", async (_what, state) => {
    expect(await written(state)).toEqual([]);
  });
});
