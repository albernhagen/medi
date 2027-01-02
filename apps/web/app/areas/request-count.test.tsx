import { existsSync, readFileSync } from "node:fs";
import { NextRequest } from "next/server";
import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AreasTablePage from "../areas-table/page";
import { historyAction, mapPlacesAction, retryProbabilitiesAction } from "../forecast/actions";
import { saveChartModelsAction } from "../forecast/chart-models-action";
import { GET as snowPointRoute } from "../forecast/maps/point/route";
import { GET as snowTileRoute } from "../forecast/maps/snow/[layer]/[z]/[x]/[y]/route";
import { GET as mapStationsRoute } from "../forecast/maps/stations/route";
import ForecastPage from "../forecast/page";
import { sampleAvalancheBody, sampleForecast } from "../forecast/sample";
import RootLayout from "../layout";
import { saveAlertsAction } from "../notifications/actions";
import NotificationsPage from "../notifications/page";
import { saveUnitsAction } from "../shell/units-actions";
import {
  addNearbyAction,
  addPlaceAction,
  lookupPlaceAction,
  officialNearAction,
  renameAreaAction,
  saveAreaAction,
  setDefaultElevationAction,
  sharedPlacesAction,
} from "./actions";
import { MAX_NEARBY } from "./add-place";
import { SAVE_IDLE } from "./areas";
import { GET as avalanchesRoute } from "./avalanches/route";
import AreasPage from "./page";

// How many API requests each page and action makes (MEDI-487). The API allows each signed-in user
// a fixed number a minute (docs/features/rate-limit.md), so these counts set that allowance. The
// numbers here are the ones the feature doc lists; change both together.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
const revalidated = vi.hoisted(() => [] as string[]);
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
  headers: async () => new Headers(),
}));
vi.mock("next/font/local", () => ({ default: () => ({ variable: "font" }) }));
vi.mock("next/cache", () => ({
  revalidatePath: (path: string, type?: string) =>
    revalidated.push(type ? `${path} ${type}` : path),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/areas",
}));

// Outside Next.js, React's cache keeps nothing. This stands in for it: within one request, one answer for
// each function and its arguments, as the layout and the page share one GET /me (MEDI-899).
const request = vi.hoisted(() => ({
  answers: [] as { load: unknown; args: unknown[]; answer: unknown }[],
}));
vi.mock("react", async (actual) => ({
  ...(await actual<typeof import("react")>()),
  cache:
    (load: (...args: unknown[]) => unknown) =>
    (...args: unknown[]) => {
      const kept = request.answers.find(
        (a) => a.load === load && args.every((arg, i) => Object.is(arg, a.args[i])),
      );
      if (kept) return kept.answer;
      const answer = load(...args);
      request.answers.push({ load, args, answer });
      return answer;
    },
}));
/** The next page load is a request of its own. */
const newRequest = () => void (request.answers.length = 0);

const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

// Grand Mesa: a US point whose avalanche forecast is CAIC's, so the page makes every call it can.
const point = { latitude: "39.11539", longitude: "-107.6584" };

/** A fake API that answers every route and records each request as "METHOD /path". */
function countingApi(overrides: Record<string, () => Promise<Response>> = {}) {
  const calls: string[] = [];
  const stored: Record<string, unknown>[] = [];
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    const path = new URL(url).pathname;
    const method = init?.method ?? "GET";
    calls.push(`${method} ${path}`);
    const override = overrides[path];
    if (override) return override();
    if (path === "/areas" && method === "POST") {
      const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
      stored.push({
        id: `a${stored.length + 1}`,
        placeName: "",
        ...body,
        createdAt: "2026-12-26T09:00:00Z",
      });
      return reply(stored.at(-1), 201);
    }
    if (path.startsWith("/areas/") && method === "PATCH") {
      const at = stored.findIndex((a) => a.id === path.slice(7));
      stored[at] = { ...stored[at], ...(JSON.parse(String(init?.body)) as object) };
      return reply(stored[at]);
    }
    if (path === "/areas") return reply({ areas: stored });
    if (path === "/weather/forecast") return reply(sampleForecast());
    if (path === "/avalanche/forecast") return reply(sampleAvalancheBody());
    return reply({}, 502);
  });
  const save = (name: string, more: object = {}) => {
    stored.push({
      id: `a${stored.length + 1}`,
      name,
      latitude: Number(point.latitude),
      longitude: Number(point.longitude),
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
      ...more,
    });
  };
  return { fetch, calls, save };
}

let api = countingApi();
beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
  vi.spyOn(console, "error").mockImplementation(() => {});
  api = countingApi();
  vi.stubGlobal("fetch", api.fetch);
  newRequest();
  revalidated.length = 0;
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** A page inside the root layout, as a full load renders it: the layout asks who the owner is. */
const loaded = async (page: ReactNode) => streamed(await RootLayout({ children: page }));

/** Opens the forecast page and waits for every part to stream in; returns the requests it made. */
async function forecastLoad(params: Record<string, string> = point): Promise<string[]> {
  const before = api.calls.length;
  newRequest();
  await loaded(await ForecastPage({ searchParams: Promise.resolve(params) }));
  return api.calls.slice(before);
}

/** Opens Areas and waits for every row; returns the requests it made. */
async function areasLoad(): Promise<string[]> {
  const before = api.calls.length;
  newRequest();
  await loaded(await AreasPage());
  return api.calls.slice(before);
}

const form = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [k, v] of Object.entries(fields)) data.set(k, v);
  return data;
};

/** A source file and every local file it imports, followed through their own imports. */
function filesImportedBy(start: URL): URL[] {
  const seen = new Map<string, URL>();
  const visit = (url: URL) => {
    if (seen.has(url.href)) return;
    seen.set(url.href, url);
    const source = readFileSync(url, "utf8");
    for (const [, spec] of source.matchAll(/from\s+["'](\.{1,2}\/[^"']+)["']/g)) {
      const next = [".ts", ".tsx", "/index.ts", "/index.tsx", ""]
        .map((ext) => new URL(`${spec}${ext}`, url))
        .find((candidate) => existsSync(candidate) && /\.tsx?$/.test(candidate.pathname));
      if (next) visit(next);
    }
  };
  visit(start);
  return [...seen.values()];
}

/** A saved area's Overview, which also asks for its AI summary. */
const FORECAST_PAGE_REQUESTS = 7;

describe("API requests per page and action (MEDI-487)", () => {
  // Every view asks for the saved areas and the forecast, for the header, the avalanche forecast,
  // for the danger beside the sub nav's Avalanche link (MEDI-706), and who is signed in, for the
  // account's units (MEDI-899) and the navigation's Admin item (MEDI-639). The rest is what it shows.
  const EVERY_VIEW = ["GET /areas", "GET /avalanche/forecast", "GET /me", "GET /weather/forecast"];
  it.each([
    ["overview", ["GET /areas/a1/summary", "GET /snow/season", "GET /snow/stations"]],
    ["charts", ["GET /chart-models", "GET /weather/probabilities"]],
    ["discussion", ["GET /weather/discussion"]],
    ["tomer", ["GET /areas/a1/video-summary"]],
    [
      "avalanche",
      ["GET /areas/a1/summary", "GET /avalanche/activity", "GET /avalanche/discussion"],
    ],
    ["snowpack", ["GET /places/around", "GET /snow/season", "GET /snow/stations"]],
    // The browser asks for the rest of the map: the next test.
    ["maps", ["GET /avalanche/zones"]],
    ["history", ["GET /history", "GET /weather/accuracy"]],
  ])(
    "GivenASavedUsCaicArea_WhenIts_%s_ViewOpens_ThenAsksOnlyForWhatItShowsEachOnce",
    async (view, own) => {
      api.save("Mesa Lakes");
      const calls = await forecastLoad({ ...point, area: "a1", view });
      expect(calls.sort()).toEqual([...EVERY_VIEW, ...own].sort());
      if (view === "overview") expect(calls).toHaveLength(FORECAST_PAGE_REQUESTS);
    },
  );

  it("GivenTheMapsView_WhenTheBrowserDrawsIt_ThenOneRequestEachForThePointTheStationsAndAPicture (MEDI-811)", async () => {
    const ask = (path: string) =>
      new NextRequest(`http://medi/forecast/maps${path}`, {
        headers: { cookie: "medi_session=token-1" },
      });
    const at = `latitude=${point.latitude}&longitude=${point.longitude}`;
    await snowPointRoute(ask(`/point?${at}`));
    await mapStationsRoute(ask(`/stations?${at}`));
    await snowTileRoute(ask("/snow/depth/7/25/48"), {
      params: Promise.resolve({ layer: "depth", z: "7", x: "25", y: "48" }),
    });
    await mapPlacesAction(point);
    expect(api.calls).toEqual([
      "GET /snow/map/point",
      "GET /snow/stations/map",
      "GET /snow/map/depth/7/25/48",
      "GET /places/around",
    ]);
  });

  it("GivenAnotherView_WhenChosenInTheSubNav_ThenThePageAloneStillAsksWhoIsSignedInOnce (MEDI-899)", async () => {
    api.save("Mesa Lakes");
    // Next.js renders the page and not the layout.
    await streamed(
      await ForecastPage({ searchParams: Promise.resolve({ ...point, view: "history" }) }),
    );
    expect(api.calls.sort()).toEqual(
      [...EVERY_VIEW, "GET /history", "GET /weather/accuracy"].sort(),
    );
  });

  it("GivenAnAreaWithThreeElevations_WhenChartsOpens_ThenEachForecastIsAskedForOnce (MEDI-653)", async () => {
    const elevations = [10536, 11500, 12000].map((feet) => ({ label: "", feet }));
    api.save("Mesa Lakes", { elevations, defaultElevationFeet: 11500 });
    const calls = await forecastLoad({ ...point, area: "a1", view: "charts" });
    expect(calls.filter((c) => c === "GET /weather/forecast")).toHaveLength(3);
    expect(calls).toHaveLength(8);
    api.calls.length = 0;
    const overview = await forecastLoad({ ...point, area: "a1" });
    expect(overview).toHaveLength(FORECAST_PAGE_REQUESTS);
  });

  it("GivenAChangeToTheChartsModels_WhenItIsSaved_ThenOneRequestAndThePageIsNotLoadedAgain (MEDI-428)", async () => {
    await saveChartModelsAction(["EcmwIfs"]);
    expect(api.calls).toEqual(["PUT /chart-models"]);
    expect(revalidated).toEqual([]);
  });

  it("GivenHistory_WhenSeasonIsPressed_ThenOneRequestAndThePageIsNotLoadedAgain (MEDI-701)", async () => {
    await historyAction(point, "America/Denver", "season");
    expect(api.calls).toEqual(["GET /history"]);
    expect(revalidated).toEqual([]);
  });

  it("GivenTryAgainForTheLikelyRange_WhenPressed_ThenOneRequestAndThePageIsNotLoadedAgain (MEDI-654)", async () => {
    await retryProbabilitiesAction(point, null);
    expect(api.calls).toEqual(["GET /weather/probabilities"]);
    expect(revalidated).toEqual([]);
  });

  it("GivenMakeDefault_WhenItIsSaved_ThenOneRequestAndTheForecastPageLoadsOnceMore (MEDI-653)", async () => {
    api.save("Mesa Lakes");
    expect((await setDefaultElevationAction("a1", 12000, "imperial")).saved).toBe(true);
    expect(api.calls).toEqual(["PATCH /areas/a1"]);
    expect(revalidated).toEqual(["/areas", "/forecast"]);
  });

  it("GivenMakeDefault_WhenItFails_ThenNothingIsReadAgain (MEDI-653)", async () => {
    api = countingApi({ "/areas/a1": () => reply({ code: "areas_unavailable" }, 503) });
    vi.stubGlobal("fetch", api.fetch);
    expect((await setDefaultElevationAction("a1", 12000, "imperial")).saved).toBe(false);
    expect(revalidated).toEqual([]);
  });

  it("GivenASavedCanadianArea_WhenItsSnowpackViewOpens_ThenEightRequests (MEDI-757)", async () => {
    const f = sampleForecast();
    api = countingApi({
      "/weather/forecast": () => reply({ ...f, point: { ...f.point, countryCode: "CA" } }),
    });
    vi.stubGlobal("fetch", api.fetch);
    api.save("Mesa Lakes");
    const calls = await forecastLoad({ ...point, area: "a1", view: "snowpack" });
    expect(calls).toHaveLength(8);
    // The sub nav needs the town forecast to know if there is a Discussion tab.
    expect(calls).toContain("GET /weather/town-forecast");
    expect(calls).not.toContain("GET /weather/discussion");
  });

  it("GivenASavedPointMediDoesntCover_WhenItsAvalancheViewOpens_ThenTwoCallsGoUnused_StillUnderTheLargestView (MEDI-945)", async () => {
    api = countingApi({ "/weather/forecast": () => reply({ code: "not_covered" }, 404) });
    vi.stubGlobal("fetch", api.fetch);
    api.save("Chamonix");
    // The page asks for the avalanche parts before the weather says that it doesn't cover the point.
    const overview = await forecastLoad({ ...point, area: "a1" });
    expect(overview.sort()).toEqual(EVERY_VIEW);
    const calls = await forecastLoad({ ...point, area: "a1", view: "avalanche" });
    expect(calls.sort()).toEqual([...EVERY_VIEW, "GET /avalanche/activity"].sort());
  });

  it("GivenASave_WhenItAnswers_ThenOneRequestAndTheForecastPageLoadsOnceMore", async () => {
    const before = api.calls.length;
    const state = await saveAreaAction(SAVE_IDLE, form({ name: "Mesa Lakes", ...point }));
    expect(state.status).toBe("saved");
    expect(api.calls.slice(before)).toEqual(["POST /areas"]);
    // Any revalidatePath in a server action makes Next.js render the current page again in the
    // action's answer: one more forecast page load, so 1 + 7 = 8 requests.
    expect(revalidated).toHaveLength(1);
  });

  it("GivenTheAddPlaceSheet_WhenItSavesASharedPlaceUnderATypedName_ThenFourRequests", async () => {
    const at = { latitude: 39.11539, longitude: -107.6584 };
    const before = api.calls.length;
    // The most the screen sends: the pin's elevation too, when it asks which place is meant.
    await sharedPlacesAction(at.latitude, at.longitude);
    await lookupPlaceAction(at.latitude, at.longitude);
    const save = await addPlaceAction({
      name: "Wolf Creek Pass",
      ...at,
      placeId: "p1",
      elevations: null,
    });
    expect(save.status).toBe("saved");
    // Done then opens the new area's forecast page: the current page is not rendered again.
    expect(revalidated).toEqual([]);
    expect(api.calls.slice(before)).toEqual([
      "GET /places/nearby",
      "GET /location/forecast-point",
      "GET /areas",
      "POST /areas",
    ]);
  });

  it("GivenNoAreas_WhenAreasOpens_ThenFourRequests_AndTheSameForTheSearchsMap (MEDI-845, MEDI-847)", async () => {
    const four = ["GET /areas", "GET /avalanche/zones", "GET /me", "GET /places/official"];
    const calls = await areasLoad();
    expect(calls.sort()).toEqual(four);
    const before = api.calls.length;
    newRequest();
    await loaded(await AreasPage({ searchParams: Promise.resolve({ place: "custom" }) }));
    expect(api.calls.slice(before).sort()).toEqual(four);
  });

  it("GivenASaveThenTheMostNearbyPlacesAdded_ThenFourteenRequests (MEDI-846)", async () => {
    const at = { latitude: 39.11539, longitude: -107.6584 };
    const before = api.calls.length;
    await sharedPlacesAction(at.latitude, at.longitude);
    await lookupPlaceAction(at.latitude, at.longitude);
    await addPlaceAction({ name: "Mesa Lakes", ...at, placeId: null, elevations: null });
    // The sheet asks for these once the save is done.
    await officialNearAction(at.latitude, at.longitude);
    expect(api.calls.slice(before)).toEqual([
      "GET /places/nearby",
      "GET /location/forecast-point",
      "GET /areas",
      "POST /areas",
      "GET /areas",
      "GET /places/official",
    ]);
    for (let i = 1; i <= MAX_NEARBY; i++) {
      const start = api.calls.length;
      const place = { placeId: `p${i}`, name: `Pass ${i}`, latitude: 39 + i / 10 };
      expect(await addNearbyAction({ ...place, longitude: -107 })).toEqual({ status: "added" });
      expect(api.calls.slice(start)).toEqual(["POST /areas"]);
    }
    expect(api.calls.slice(before)).toHaveLength(14);
    expect(revalidated).toEqual([]);
  });

  it("GivenARename_WhenItAnswers_ThenOneRequestAndTheForecastPageLoadsOnceMore", async () => {
    api.save("Mesa Lakes");
    const before = api.calls.length;
    expect(await renameAreaAction("a1", "Skyway")).toBe("done");
    expect(api.calls.slice(before)).toEqual(["PATCH /areas/a1"]);
    expect(revalidated).toHaveLength(1);
    // The action's answer already holds the page with the new name. A router refresh after it
    // would load every forecast request a second time (17 in all instead of 9). This repo has no
    // browser renderer for tests, so the guard reads the source of the controls and of every local
    // file they import, for any use of "refresh": router.refresh(), router["refresh"](), or a
    // destructured refresh, here or in a helper.
    const readers = filesImportedBy(new URL("./area-controls.tsx", import.meta.url));
    expect(readers.map((url) => url.pathname.split("/").pop())).toContain("areas.ts");
    for (const url of readers) {
      expect({ file: url.pathname, refresh: /refresh/i.test(readFileSync(url, "utf8")) }).toEqual({
        file: url.pathname,
        refresh: false,
      });
    }
  });

  it("GivenTwentyFiveAreas_WhenAreasOpens_ThenTheListOneGlanceEachWhoIsSignedInTheZonesAndTheOfficialPlaces", async () => {
    for (let i = 0; i < 25; i++) api.save(`Area ${i + 1}`);
    const calls = await areasLoad();
    expect(calls.filter((c) => c === "GET /areas")).toHaveLength(1);
    expect(calls.filter((c) => c.endsWith("/glance"))).toHaveLength(25);
    expect(calls.filter((c) => c === "GET /me")).toHaveLength(1);
    expect(calls.filter((c) => c === "GET /avalanche/zones")).toHaveLength(1);
    expect(calls.filter((c) => c === "GET /places/official")).toHaveLength(1);
    expect(calls).toHaveLength(29);
  });

  it("GivenTwentyFiveAreas_WhenAreasOpensWithoutJavaScript_ThenTheTablePageAsksTwentySeven", async () => {
    for (let i = 0; i < 25; i++) api.save(`Area ${i + 1}`);
    const before = api.calls.length;
    await loaded(await AreasTablePage());
    // The list, one glance per area and the owner check; with /areas itself, 56.
    expect(api.calls.slice(before)).toHaveLength(27);
    expect(api.calls.slice(before).filter((c) => c === "GET /me")).toHaveLength(1);
  });

  it("GivenSavedAreas_WhenAlertsOpens_ThenTheAreasTheirChoicesAndWhoIsSignedIn (MEDI-585)", async () => {
    for (let i = 0; i < 25; i++) api.save(`Area ${i + 1}`);
    await loaded(await NotificationsPage({ searchParams: Promise.resolve({}) }));
    expect(api.calls.sort()).toEqual(["GET /areas", "GET /areas/alert-choices", "GET /me"]);
  });

  it("GivenAChangedAlert_WhenItSaves_ThenOneRequestAndThePageIsNotLoadedAgain (MEDI-585)", async () => {
    const off = { email: false, phone: false };
    const choices = {
      daily: off,
      danger: { ...off, level: 4 as const },
      avalancheWarning: off,
      newForecast: off,
      snow: { ...off, inches: 6 },
      weatherWarning: off,
    };
    api = countingApi({
      "/areas/a1/alert-choices": () => reply({ areaId: "a1", choices }),
    });
    vi.stubGlobal("fetch", api.fetch);
    expect((await saveAlertsAction("a1", choices)).status).toBe("saved");
    expect(api.calls).toEqual(["PUT /areas/a1/alert-choices"]);
    expect(revalidated).toEqual([]);
  });

  it("GivenTheOtherUnits_WhenTheySave_ThenOneRequestAndThePageLoadsOnceMoreWithItsFooter (MEDI-901)", async () => {
    api = countingApi({ "/me/units": () => reply({ units: "metric" }) });
    vi.stubGlobal("fetch", api.fetch);
    expect(await saveUnitsAction("metric")).toEqual({ saved: true });
    expect(api.calls).toEqual(["PUT /me/units"]);
    expect(revalidated).toEqual(["/ layout"]);
  });

  it("GivenTheOtherUnits_WhenTheyDontSave_ThenNothingIsReadAgain (MEDI-901)", async () => {
    api = countingApi({ "/me/units": () => reply({ code: "units_unavailable" }, 503) });
    vi.stubGlobal("fetch", api.fetch);
    expect((await saveUnitsAction("metric")).saved).toBe(false);
    expect(revalidated).toEqual([]);
  });

  it("GivenNoSession_WhenUnitsAreChosen_ThenItGoesToSignInAndCallsNothing (MEDI-901)", async () => {
    session.token = null;
    await expect(saveUnitsAction("metric")).rejects.toMatchObject({
      digest: expect.stringContaining("/sign-in"),
    });
    expect(api.calls).toEqual([]);
  });

  it("GivenTheAreasMap_WhenTheUserClicksAPlace_ThenOneLocationLookup", async () => {
    const before = api.calls.length;
    await lookupPlaceAction(39.11539, -107.6584);
    expect(api.calls.slice(before)).toEqual(["GET /location/forecast-point"]);
  });

  it("GivenTheAvalanchesLayer_WhenTheMapStops_ThenOneRequestAndNoForecast (MEDI-695)", async () => {
    const before = api.calls.length;
    const query = "west=-109&south=37&east=-102&north=41&from=2026-12-01&to=2026-12-31";
    await avalanchesRoute(
      new NextRequest(`http://medi/areas/avalanches?${query}`, {
        headers: { cookie: "medi_session=token-1" },
      }),
    );
    expect(api.calls.slice(before)).toEqual(["GET /avalanche/map"]);
  });
});

describe("when the API answers 429 rate_limited (MEDI-487)", () => {
  const limited = () =>
    reply({ error: "too many requests", code: "rate_limited" }, 429, { "Retry-After": "40" });

  it("GivenTheLimitIsReached_WhenAreasOpens_ThenSaysTooManyRequestsAndWhenToTryAgain", async () => {
    vi.stubGlobal("fetch", countingApi({ "/areas": limited }).fetch);
    const text = plain(await streamed(await AreasPage()));
    expect(text).toContain("Too many requests");
    expect(text).toContain("Try again in 40 seconds");
    expect(text).toMatch(/Tried [\d:]+ [AP]M UTCRefresh/);
    expect(text).not.toContain("didn't load");
    expect(text).not.toContain("Where do you ride?");
  });

  it("GivenTheLimitIsReached_WhenAForecastOpens_ThenTheWeatherAndAvalancheSaySoAndWhenToTryAgain", async () => {
    vi.stubGlobal(
      "fetch",
      countingApi({ "/weather/forecast": limited, "/avalanche/forecast": limited }).fetch,
    );
    const text = plain(
      await streamed(await ForecastPage({ searchParams: Promise.resolve(point) })),
    );
    expect(text.split("Too many requests").length - 1).toBe(2);
    expect(text).toContain("Try again in 40 seconds");
    expect(text).toMatch(/Tried [\d:]+ [AP]M UTCRefresh/);
    expect(text).not.toContain("didn't load");
  });

  it("GivenEveryRequestIsLimited_WhenASavedAreasForecastOpens_ThenNoSectionSaysItDidntLoad", async () => {
    const all = countingApi();
    all.save("Mesa Lakes");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        // The saved areas answer, so the page asks for the AI summary too; every other call is 429.
        if (new URL(url).pathname === "/areas") return all.fetch(url, init);
        return limited();
      }),
    );
    const text = plain(
      await streamed(
        await ForecastPage({ searchParams: Promise.resolve({ ...point, area: "a1" }) }),
      ),
    );
    expect(text).toContain("Try again in 40 seconds");
    expect(text).not.toMatch(/didn't load|couldn't load|couldn't get it/i);
  });

  it("GivenEveryRequestIsLimited_WhenTheAreasStillList_ThenEachRowSaysTooManyRequests", async () => {
    const all = countingApi();
    all.save("Mesa Lakes");
    all.save("Skyway");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) =>
        new URL(url).pathname === "/areas" ? all.fetch(url, init) : limited(),
      ),
    );
    const text = plain(await streamed(await AreasPage()));
    // Each row, and the map's note that the zones were held back.
    expect(text.split("Try again in 40 seconds").length - 1).toBe(3);
    expect(text).not.toContain("Didn't load");
  });

  it("GivenNoRetryAfter_WhenAreasOpens_ThenSaysToTryAgainInAMinute", async () => {
    vi.stubGlobal(
      "fetch",
      countingApi({ "/areas": () => reply({ code: "rate_limited" }, 429) }).fetch,
    );
    expect(plain(await streamed(await AreasPage()))).toContain("Try again in a minute");
  });
});
