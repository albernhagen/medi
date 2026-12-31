import { existsSync, readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastPage from "../forecast/page";
import { sampleAvalancheBody, sampleForecast } from "../forecast/sample";
import {
  addPlaceAction,
  lookupPlaceAction,
  placesAroundAction,
  renameAreaAction,
  saveAreaAction,
  sharedPlacesAction,
} from "./actions";
import { SAVE_IDLE } from "./areas";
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
}));
vi.mock("next/cache", () => ({ revalidatePath: (path: string) => revalidated.push(path) }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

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
        // As in the API, an area on a shared place takes that place's name.
        ...(body.placeId ? { name: "US 160" } : {}),
        createdAt: "2026-12-26T09:00:00Z",
      });
      return reply(stored.at(-1), 201);
    }
    if (path.startsWith("/areas/") && method === "PATCH") {
      const at = stored.findIndex((a) => a.id === path.slice(7));
      const { name } = JSON.parse(String(init?.body)) as { name: string };
      stored[at] = { ...stored[at], name };
      return reply(stored[at]);
    }
    if (path === "/areas") return reply({ areas: stored });
    if (path === "/weather/forecast") return reply(sampleForecast());
    if (path === "/avalanche/forecast") return reply(sampleAvalancheBody());
    return reply({}, 502);
  });
  const save = (name: string) => {
    stored.push({
      id: `a${stored.length + 1}`,
      name,
      latitude: Number(point.latitude),
      longitude: Number(point.longitude),
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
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
  revalidated.length = 0;
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** Opens the forecast page and waits for every part to stream in; returns the requests it made. */
async function forecastLoad(params: Record<string, string> = point): Promise<string[]> {
  const before = api.calls.length;
  await streamed(await ForecastPage({ searchParams: Promise.resolve(params) }));
  return api.calls.slice(before);
}

/** Opens Areas and waits for every row; returns the requests it made. */
async function areasLoad(): Promise<string[]> {
  const before = api.calls.length;
  await streamed(await AreasPage());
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

/** The forecast page's own requests: a saved area also asks for its AI summary and Chris Tomer's video summary. */
const FORECAST_PAGE_REQUESTS = 6;

describe("API requests per page and action (MEDI-487)", () => {
  // Every view asks for the saved areas and the forecast, for the header, and the avalanche forecast,
  // for the danger beside the sub nav's Avalanche link (MEDI-706). The rest is what it shows.
  const EVERY_VIEW = ["GET /areas", "GET /avalanche/forecast", "GET /weather/forecast"];
  it.each([
    ["overview", ["GET /areas/a1/summary", "GET /snow/season", "GET /snow/stations"]],
    [
      "weather",
      ["GET /areas/a1/video-summary", "GET /weather/discussion", "GET /weather/probabilities"],
    ],
    ["avalanche", ["GET /avalanche/discussion"]],
    [
      "snowpack",
      ["GET /avalanche/zones", "GET /places/around", "GET /snow/season", "GET /snow/stations"],
    ],
    ["history", ["GET /weather/accuracy"]],
  ])(
    "GivenASavedUsCaicArea_WhenIts_%s_ViewOpens_ThenAsksOnlyForWhatItShowsEachOnce",
    async (view, own) => {
      api.save("Mesa Lakes");
      const calls = await forecastLoad({ ...point, area: "a1", view });
      expect(calls.sort()).toEqual([...EVERY_VIEW, ...own].sort());
      if (view === "overview") expect(calls).toHaveLength(FORECAST_PAGE_REQUESTS);
    },
  );

  it("GivenASave_WhenItAnswers_ThenOneRequestAndTheForecastPageLoadsOnceMore", async () => {
    const before = api.calls.length;
    const state = await saveAreaAction(SAVE_IDLE, form({ name: "Mesa Lakes", ...point }));
    expect(state.status).toBe("saved");
    expect(api.calls.slice(before)).toEqual(["POST /areas"]);
    // Any revalidatePath in a server action makes Next.js render the current page again in the
    // action's answer: one more forecast page load, so 1 + 6 = 7 requests.
    expect(revalidated).toHaveLength(1);
  });

  it("GivenTheAddPlaceSheet_WhenItSavesASharedPlaceUnderATypedName_ThenFiveRequestsAndTheNewForecast", async () => {
    const at = { latitude: 39.11539, longitude: -107.6584 };
    const before = api.calls.length;
    // The most the screen sends: the pin's elevation too, when it asks which place is meant.
    await sharedPlacesAction(at.latitude, at.longitude);
    await lookupPlaceAction(at.latitude, at.longitude);
    const save = addPlaceAction({
      name: "Wolf Creek Pass",
      ...at,
      placeId: "p1",
      elevations: null,
      nearby: [],
    });
    await expect(save).rejects.toThrow("NEXT_REDIRECT");
    expect(api.calls.slice(before)).toEqual([
      "GET /places/nearby",
      "GET /location/forecast-point",
      "GET /areas",
      "POST /areas",
      "PATCH /areas/a1",
    ]);
  });

  // No screen sends nearby places since MEDI-664; the save still takes them for a follow-up.
  it("GivenTheSaveWithFiveNearbyPlaces_ThenFifteenRequestsAndTheNewForecast", async () => {
    const at = { latitude: 39.11539, longitude: -107.6584 };
    const before = api.calls.length;
    await sharedPlacesAction(at.latitude, at.longitude);
    await placesAroundAction(at.latitude, at.longitude);
    await lookupPlaceAction(at.latitude, at.longitude);
    const nearby = [1, 2, 3, 4, 5].map((i) => ({
      name: `Peak ${i}`,
      kind: "peak" as const,
      latitude: 39 + i / 10,
      longitude: -107,
    }));
    const save = addPlaceAction({
      name: "Mesa Lakes",
      ...at,
      placeId: null,
      elevations: null,
      nearby,
    });
    // It goes to the new area's forecast, whose requests take the place of this page's.
    await expect(save).rejects.toThrow("NEXT_REDIRECT");
    const calls = api.calls.slice(before);
    expect(calls.slice(0, 3)).toEqual([
      "GET /places/nearby",
      "GET /places/around",
      "GET /location/forecast-point",
    ]);
    expect(calls.filter((c) => c === "GET /areas")).toHaveLength(1);
    expect(calls.filter((c) => c === "GET /places/nearby")).toHaveLength(1 + 5);
    expect(calls.filter((c) => c === "POST /areas")).toHaveLength(6);
    expect(calls).toHaveLength(15);
  });

  it("GivenARename_WhenItAnswers_ThenOneRequestAndTheForecastPageLoadsOnceMore", async () => {
    api.save("Mesa Lakes");
    const before = api.calls.length;
    expect(await renameAreaAction("a1", "Skyway")).toBe("done");
    expect(api.calls.slice(before)).toEqual(["PATCH /areas/a1"]);
    expect(revalidated).toHaveLength(1);
    // The action's answer already holds the page with the new name. A router refresh after it
    // would load every forecast request a second time (13 in all instead of 7). This repo has no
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

  it("GivenTwentyFiveAreas_WhenAreasOpens_ThenTheListOneGlanceEachWhoIsSignedInAndTheZones", async () => {
    for (let i = 0; i < 25; i++) api.save(`Area ${i + 1}`);
    const calls = await areasLoad();
    expect(calls.filter((c) => c === "GET /areas")).toHaveLength(1);
    expect(calls.filter((c) => c.endsWith("/glance"))).toHaveLength(25);
    expect(calls.filter((c) => c === "GET /me")).toHaveLength(1);
    expect(calls.filter((c) => c === "GET /avalanche/zones")).toHaveLength(1);
    expect(calls).toHaveLength(28);
  });

  it("GivenTheAreasMap_WhenTheUserClicksAPlace_ThenOneLocationLookup", async () => {
    const before = api.calls.length;
    await lookupPlaceAction(39.11539, -107.6584);
    expect(api.calls.slice(before)).toEqual(["GET /location/forecast-point"]);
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
