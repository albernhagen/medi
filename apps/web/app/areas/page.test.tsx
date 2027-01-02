import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastPage, { generateMetadata } from "../forecast/page";
import { sampleForecast } from "../forecast/sample";
import { placeHref } from "../search/places";
import {
  addNearbyAction,
  addPlaceAction,
  deleteAreaAction,
  lookupPlaceAction,
  officialNearAction,
  renameAreaAction,
  saveAreaAction,
  sharedPlacesAction,
} from "./actions";
import { SAVE_IDLE } from "./areas";
import AreasPage from "./page";

// The page and the action read the session cookie through next/headers and refresh the list
// through next/cache, which need a Next.js request. Tests set the cookie's token here.
const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
const revalidated = vi.hoisted(() => [] as string[]);
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/cache", () => ({ revalidatePath: (path: string) => revalidated.push(path) }));
// A saved area's forecast page has Rename and Delete (MEDI-317), which use the app router.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

const plain = (html: string) => html.split(/<[^>]*>/).join("");
/** Where a Next.js redirect() error sends the browser. */
const redirectTarget = (error: unknown) =>
  String((error as { digest?: unknown }).digest ?? "").split(";")[2];
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

/** A fake API whose GET and POST /areas share one list, as Firestore would. */
function fakeApi(options: {
  list?: () => Promise<Response>;
  create?: () => Promise<Response>;
  change?: () => Promise<Response>;
  glance?: (id: string) => Promise<Response>;
  official?: () => Promise<Response>;
}) {
  const stored: Record<string, unknown>[] = [];
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = new URL(url).pathname;
    const glanceOf = /^\/areas\/([^/]+)\/glance$/.exec(path)?.[1];
    if (glanceOf) return options.glance ? options.glance(glanceOf) : reply({}, 502);
    if (path === "/areas" && init?.method === "POST") {
      if (options.create) return options.create();
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      const area = { id: `a${stored.length + 1}`, placeName: "", ...body };
      stored.push({ ...area, createdAt: "2026-12-26T09:00:00Z" });
      return reply(stored.at(-1), 201);
    }
    const id = path.startsWith("/areas/") ? path.slice(7) : "";
    const at = stored.findIndex((a) => a.id === id);
    if (id && init?.method === "PATCH") {
      if (options.change) return options.change();
      if (at < 0) return reply({ code: "not_found" }, 404);
      const { name } = JSON.parse(String(init.body)) as { name: string };
      stored[at] = { ...stored[at], name };
      return reply(stored[at]);
    }
    if (id && init?.method === "DELETE") {
      if (options.change) return options.change();
      if (at < 0) return reply({ code: "not_found" }, 404);
      stored.splice(at, 1);
      return Promise.resolve(new Response(null, { status: 204 }));
    }
    if (path === "/areas") return options.list ? options.list() : reply({ areas: stored });
    if (path === "/places/official" && options.official) return options.official();
    if (path === "/weather/forecast") return reply(sampleForecast());
    return reply({}, 502);
  });
}

let fetch = fakeApi({});
beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  fetch = fakeApi({});
  vi.stubGlobal("fetch", fetch);
  revalidated.length = 0;
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const open = async () => renderToStaticMarkup(await AreasPage());
const form = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [k, v] of Object.entries(fields)) data.set(k, v);
  return data;
};

describe("AreasPage", () => {
  describe("with no areas (MEDI-845)", () => {
    const pass = {
      id: "red-mountain-pass-co",
      name: "Red Mountain Pass",
      alsoCalled: [],
      kind: "pass",
      latitude: 37.898,
      longitude: -107.713,
      elevationFeet: 11018,
      region: "San Juans",
      state: "Colorado",
      country: "US",
    };
    const withList = () => {
      fetch = fakeApi({ official: () => reply({ places: [pass] }) });
      vi.stubGlobal("fetch", fetch);
    };
    const asked = (path: string) =>
      fetch.mock.calls.filter(([url]) => new URL(url).pathname === path).length;
    const openAt = async (params: Record<string, string>) =>
      renderToStaticMarkup(await AreasPage({ searchParams: Promise.resolve(params) }));

    it("GivenTheOfficialList_WhenOpened_ThenItsPlacesAndAFilterInPlaceOfTheSearch", async () => {
      withList();
      const html = await open();
      expect(plain(html)).toContain("Where do you ride?");
      expect(plain(html)).toContain("Red Mountain Pass Pass, 11,018 ft");
      expect(html.match(/<input /g)).toHaveLength(1);
      expect(plain(html)).toContain("Filter by name");
      expect(plain(html)).not.toContain("Find a place");
      expect(html).toContain('href="/areas?place=custom"');
    });

    it("GivenTheListCantBeRead_WhenOpened_ThenTheSearchAndOneSentence", async () => {
      const html = await open();
      expect(plain(html)).toContain("Medi&#x27;s list of places didn&#x27;t load");
      expect(html).toMatch(/<label for="[^"]+">Find a place<\/label>/);
      expect(html.match(/<input /g)).toHaveLength(1);
      expect(plain(html)).not.toContain("Filter by name");
      expect(plain(html)).not.toContain("Back to");
      expect(html).not.toMatch(/latitude|longitude/i);
    });

    it("GivenTheRateLimit_WhenOpened_ThenTheSentenceSaysWhenToTryAgain", async () => {
      const limited = new Response(JSON.stringify({ code: "rate_limited" }), {
        status: 429,
        headers: { "Retry-After": "40" },
      });
      vi.stubGlobal("fetch", fakeApi({ official: async () => limited }));
      const text = plain(await open());
      expect(text).toContain("Try again in 40 seconds.");
      expect(text).not.toContain("didn&#x27;t load");
      expect(text).toContain("Find a place");
    });

    it.each([
      ["Somewhere else", { place: "custom" }],
      ["See on the map, with its point", { latitude: "37.9", longitude: "-107.7" }],
    ])("Given %s_ThenTheSearchAndTheMap_AndNoList", async (_from, params) => {
      withList();
      const html = await openAt(params);
      expect(plain(html)).toContain("Find a place");
      expect(plain(html)).toContain("Or press any spot on the map below to save it.");
      expect(html).toContain(
        '<a class="button-quiet" href="/areas">Back to Medi&#x27;s list of places</a>',
      );
      expect(plain(html)).not.toContain("Filter by name");
      // For the map's open dots (MEDI-847).
      expect(asked("/places/official")).toBe(1);
    });

    it("GivenAnArea_WhenOpened_ThenNoList", async () => {
      withList();
      await saveAreaAction(
        SAVE_IDLE,
        form({ name: "Mesa Lakes", latitude: "39.11539", longitude: "-107.6584" }),
      );
      const html = await openAt({ place: "custom" });
      expect(plain(html)).toContain("Mesa Lakes");
      expect(plain(html)).not.toMatch(/Where do you ride|Back to Medi|Filter by name/);
    });
  });

  it("GivenAnAreaSavedFromAForecast_WhenOpened_ThenTheListShowsIt", async () => {
    const state = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa Lakes", latitude: "39.11539", longitude: "-107.6584" }),
    );
    expect(state).toEqual({ status: "saved", name: "Mesa Lakes" });
    expect(revalidated).toEqual(["/areas"]);
    const html = await open();
    expect(html).toContain(
      'href="/forecast?latitude=39.11539&amp;longitude=-107.6584&amp;area=a1"',
    );
    expect(plain(html)).toContain("Mesa Lakes");
    expect(plain(html)).not.toContain("Where do you ride?");
  });

  it("GivenTheApiRefusesTheArea_WhenSaved_ThenSaysWhyAndRefreshesNothing", async () => {
    vi.stubGlobal("fetch", fakeApi({ create: () => reply({ code: "not_covered" }, 422) }));
    const state = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Paris", latitude: "48.85", longitude: "2.35" }),
    );
    expect(state.status).toBe("failed");
    expect(state.status === "failed" && state.message).toContain("US and Canada");
    expect(revalidated).toEqual([]);
  });

  it("GivenNoAnswerInTime_WhenSaved_ThenReadsTheListAgainAndDoesntSayItWasntSaved", async () => {
    const timeout = () => {
      throw new DOMException("timed out", "TimeoutError");
    };
    vi.stubGlobal("fetch", fakeApi({ create: timeout }));
    const state = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa", latitude: "39.1", longitude: "-107.6" }),
    );
    // Unconfirmed, not failed: the form then drops its button and never says it wasn't saved.
    expect(state).toEqual({ status: "unconfirmed" });
    expect(revalidated).toEqual(["/areas"]);
  });

  it("GivenTheAreasCantBeRead_WhenOpened_ThenSaysSoWithoutTheEmptyState", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => reply({ code: "areas_unavailable" }, 503) }));
    const text = plain(await open());
    expect(text).toContain("Your areas didn&#x27;t load");
    expect(text).not.toContain("Where do you ride?");
  });

  it("GivenASignedOutVisitor_WhenOpened_ThenGoesToSignInAndBackAndCallsNoApi", async () => {
    session.token = null;
    const error = await open().catch((e: unknown) => e);
    expect(redirectTarget(error)).toBe("/sign-in?next=%2Fareas");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheSessionExpired_WhenOpenedOrSaving_ThenGoesToSignInAndBackToTheSamePage", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => reply({ code: "unauthenticated" }, 401)),
    );
    expect(redirectTarget(await open().catch((e: unknown) => e))).toBe("/sign-in?next=%2Fareas");
    const saving = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa", latitude: "39.1", longitude: "-107.6" }),
    ).catch((e: unknown) => e);
    expect(redirectTarget(saving)).toBe(
      `/sign-in?next=${encodeURIComponent("/forecast?latitude=39.1&longitude=-107.6")}`,
    );
    // A point typed another way ("39.10", "+", a space) comes back as posted, encoded, so the
    // return path is still accepted and opens the same forecast.
    const odd = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa", latitude: "39.10", longitude: " -107.60" }),
    ).catch((e: unknown) => e);
    const next = new URL(redirectTarget(odd)!, "http://medi.invalid").searchParams.get("next");
    expect(next).toBe("/forecast?latitude=39.10&longitude=+-107.60");
    expect(new URL(next!, "http://medi.invalid").searchParams.get("longitude")).toBe(" -107.60");
  });
});

describe("the Areas map (MEDI-323)", () => {
  it("GivenAPointInTheAddress_ThenTheMapOpensOnIt_AndABadOneIsIgnored (MEDI-693)", async () => {
    const viewOf = async (params?: Record<string, string>) => {
      const props = params ? { searchParams: Promise.resolve(params) } : {};
      const { prelude } = await prerender(await AreasPage(props));
      return /viewBox="([^"]+)" role|class="zone-map[^]*?viewBox="([^"]+)"/.exec(
        await new Response(prelude).text(),
      )?.[0];
    };
    const usual = await viewOf();
    expect(usual).toBeTruthy();
    expect(await viewOf({ latitude: "39.8", longitude: "-105.78" })).not.toBe(usual);
    expect(await viewOf({ latitude: "x", longitude: "-105.78" })).toBe(usual);
  });

  const streamedText = async () => {
    const { prelude } = await prerender(await AreasPage());
    return new Response(prelude).text();
  };
  const zonesBody = {
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        id: "2690",
        geometry: {
          type: "MultiPolygon",
          coordinates: [
            [
              [
                [-108, 39],
                [-107, 39],
                [-107, 40],
                [-108, 39],
              ],
            ],
          ],
        },
        properties: { center: "CAIC", zone: "Grand Mesa", danger: 2, link: "", validUntil: null },
      },
    ],
    sources: [],
  };
  const withZones = (zones: () => Promise<Response>) => {
    const base = fakeApi({});
    return vi.fn(async (url: string, init?: RequestInit) =>
      new URL(url).pathname === "/avalanche/zones" ? zones() : base(url, init),
    );
  };

  it("GivenTheZones_WhenAreasOpens_ThenTheMapFillsEachZoneByDangerWithTheKey", async () => {
    vi.stubGlobal(
      "fetch",
      withZones(() => reply(zonesBody)),
    );
    const html = await streamedText();
    expect(html).toContain('class="map-zone danger-2"');
    expect(plain(html)).toContain("2 Moderate");
    expect(plain(html)).toContain("5 Extreme");
  });

  it("GivenTheZonesFail_WhenAreasOpens_ThenTheMapStillShowsThePinsAndSaysTheDangerIsUnavailable", async () => {
    vi.stubGlobal(
      "fetch",
      withZones(() => reply({ code: "source_unavailable" }, 503)),
    );
    await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa Lakes", latitude: "39.1", longitude: "-107.6" }),
    );
    const html = await streamedText();
    expect(html).toContain('aria-label="Mesa Lakes: mark its row"');
    expect(html).not.toContain("<path");
    expect(plain(html).replaceAll("&#x27;", "'")).toContain(
      "Avalanche danger isn't available right now",
    );
  });

  describe("the official places (MEDI-847)", () => {
    const official = (id: string, name: string, latitude: number) => ({
      ...{ id, name, latitude, longitude: -107.7, alsoCalled: [], kind: "pass" },
      ...{ elevationFeet: 11018, region: "San Juans", state: "Colorado", country: "US" },
    });
    const list = () =>
      reply({
        places: [official("red-co", "Red Pass", 37.9), official("molas-co", "Molas", 37.7)],
      });
    const area = {
      ...{ id: "a1", name: "My pass", latitude: 37.9, longitude: -107.7, placeName: "" },
      ...{ createdAt: "2026-12-26T09:00:00Z", official: true, placeId: "red-co" },
    };
    const areas = () => reply({ areas: [area] });
    const dots = (html: string) =>
      [...html.matchAll(/aria-label="([^"]+): see this place"/g)].map(([, about]) => about);

    it("GivenAnAreaOnOne_WhenAreasOpens_ThenTheOthersAreOpenDots", async () => {
      vi.stubGlobal("fetch", fakeApi({ list: areas, official: list }));
      const html = await streamedText();
      expect(html).toContain('aria-label="My pass: mark its row"');
      expect(dots(html)).toEqual(["Molas, Pass, 11,018 ft"]);
    });

    it.each([
      ["fails", () => reply({}, 502)],
      ["can't be reached", () => Promise.reject(new Error("no answer"))],
      ["is held back by the rate limit", () => reply({ code: "rate_limited" }, 429)],
      ["is odd", () => reply({ places: [{ id: "x" }] })],
    ])("GivenAListThat %s_ThenTheUsersAreasAndNoError", async (_how, answer) => {
      vi.stubGlobal("fetch", fakeApi({ list: areas, official: answer }));
      const html = await streamedText();
      expect(html).toContain('aria-label="My pass: mark its row"');
      expect(dots(html)).toEqual([]);
      expect(plain(html)).not.toMatch(/list of places|too many requests|open dots/i);
    });

    it("GivenTheAreasDidntLoad_ThenNoDots: a saved place would show as new", async () => {
      vi.stubGlobal("fetch", fakeApi({ list: () => reply({}, 503), official: list }));
      expect(dots(await streamedText())).toEqual([]);
    });
  });

  it("GivenAClickedPlace_WhenSaved_ThenTheAddAreaActionSavesItAndTheMapShowsItsPin", async () => {
    // The card's Save posts the same form as the forecast page's "Save this area".
    const state = await saveAreaAction(
      SAVE_IDLE,
      form({ name: "Mesa Lakes", latitude: "39.5", longitude: "-107.5" }),
    );
    expect(state).toEqual({ status: "saved", name: "Mesa Lakes" });
    expect(revalidated).toEqual(["/areas"]);
    expect(await streamedText()).toContain("Mesa Lakes: mark its row");
  });

  it("GivenAnOddPoint_WhenLookedUp_ThenCallsNoApi", async () => {
    fetch.mockClear();
    expect(await lookupPlaceAction(Number.NaN, 200)).toEqual({ ok: false, failure: "unavailable" });
    expect(await lookupPlaceAction("39", "-107")).toEqual({ ok: false, failure: "unavailable" });
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheSessionExpired_WhenLookingUp_ThenGoesToSignInAndBackToAreas", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => reply({ code: "unauthenticated" }, 401)),
    );
    const error = await lookupPlaceAction(39.1, -107.6).catch((e: unknown) => e);
    expect(redirectTarget(error)).toBe("/sign-in?next=%2Fareas");
  });
});

describe("the add-place sheet's actions (MEDI-349)", () => {
  const at = { latitude: 39.1, longitude: -107.6 };
  const input = { name: "Mesa Lakes", ...at, placeId: null, elevations: null };
  const molas = { placeId: "molas-pass-co", name: "Molas Pass", latitude: 39.2, longitude: -107.6 };

  it("GivenThePlaceThenANearbyOne_WhenSaved_ThenBothAreAreasAndThePageIsLeftAsItIs", async () => {
    expect(await addPlaceAction(input)).toEqual({
      status: "saved",
      name: "Mesa Lakes",
      href: "/forecast?latitude=39.1&longitude=-107.6&area=a1",
      ...at,
    });
    expect(await addNearbyAction(molas)).toEqual({ status: "added" });
    // Any revalidatePath renders the page again, which takes the sheet away.
    expect(revalidated).toEqual([]);
    const text = plain(await open());
    expect(text).toContain("Mesa Lakes");
    expect(text).toContain("Molas Pass");
  });

  it("GivenAnOfficialPlaceNearTheSavedArea_ThenItIsOfferedUntilTheUserHasIt (MEDI-846)", async () => {
    const pass = { ...molas, id: molas.placeId, kind: "pass", elevationFeet: 10_910 };
    const near = { ...pass, alsoCalled: [], distanceMiles: 6.9 };
    fetch = fakeApi({ official: () => reply({ places: [near] }) });
    vi.stubGlobal("fetch", fetch);
    await addPlaceAction(input);
    const offered = async () =>
      (await officialNearAction(at.latitude, at.longitude)).map((place) => place.name);
    expect(await offered()).toEqual(["Molas Pass"]);
    await addNearbyAction(molas);
    expect(await offered()).toEqual([]);
  });

  it("GivenTheApiRefuses_WhenSaved_ThenSaysWhyAndLeavesThePageAsItIs", async () => {
    vi.stubGlobal("fetch", fakeApi({ create: () => reply({ code: "area_limit" }, 409) }));
    expect(await addPlaceAction(input)).toMatchObject({ status: "failed" });
    expect(revalidated).toEqual([]);
  });

  it("GivenOddInput_ThenCallsNoApi", async () => {
    fetch.mockClear();
    expect(await addPlaceAction({ ...input, latitude: 91 })).toMatchObject({ status: "failed" });
    expect(await addNearbyAction({ ...molas, latitude: 91 })).toMatchObject({ status: "failed" });
    expect(await sharedPlacesAction("39", null)).toEqual({ ok: false });
    expect(await addNearbyAction({ ...molas, placeId: "../me" })).toMatchObject({
      status: "failed",
    });
    expect(await officialNearAction(Number.NaN, -107)).toEqual([]);
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["the shared places", () => sharedPlacesAction(at.latitude, at.longitude)],
    ["the official places near it", () => officialNearAction(at.latitude, at.longitude)],
    ["the save", () => addPlaceAction(input)],
    ["a nearby place's Add", () => addNearbyAction({ ...molas, ...at })],
  ])("GivenNoSession_WhenAskingFor %s_ThenGoesToSignInAndBackToTheForecast", async (_name, ask) => {
    session.token = null;
    const error = await ask().catch((e: unknown) => e);
    const back = new URLSearchParams(redirectTarget(error)!.split("?")[1]).get("next");
    expect(back).toBe("/forecast?latitude=39.1&longitude=-107.6");
  });
});

describe("renaming and deleting areas", () => {
  const add = (name: string) =>
    saveAreaAction(SAVE_IDLE, form({ name, latitude: "39.1", longitude: "-107.6" }));

  it("GivenARename_WhenSaved_ThenTheNewNameShowsAfterAReload", async () => {
    await add("Mesa Lakes");
    revalidated.length = 0;
    expect(await renameAreaAction("a1", " Skyway ")).toBe("done");
    expect(revalidated).toEqual(["/areas"]);
    const text = plain(await open());
    expect(text).toContain("Skyway");
    expect(text).not.toContain("Mesa Lakes");
  });

  it("GivenARefusedName_WhenRenamed_ThenCallsNoApiAndRefreshesNothing", async () => {
    await add("Mesa Lakes");
    revalidated.length = 0;
    fetch.mockClear();
    expect(await renameAreaAction("a1", "   ")).toBe("refused");
    expect(fetch).not.toHaveBeenCalled();
    expect(revalidated).toEqual([]);
  });

  it("GivenADelete_WhenConfirmed_ThenTheAreaIsGoneAfterAReload", async () => {
    await add("Mesa Lakes");
    expect(await deleteAreaAction("a1")).toBe("done");
    expect(revalidated.at(-1)).toBe("/areas");
    expect(plain(await open())).toContain("Where do you ride?");
  });

  it("GivenTheAreaIsAlreadyGone_WhenRenamedOrDeleted_ThenRefreshesTheListAndSaysGone", async () => {
    expect(await renameAreaAction("zz", "Skyway")).toBe("gone");
    expect(await deleteAreaAction("zz")).toBe("gone");
    expect(revalidated).toEqual(["/areas", "/areas"]);
  });

  it("GivenNoAnswerInTime_WhenRenamedOrDeleted_ThenReadsTheListAgainAndIsUnconfirmed", async () => {
    await add("Mesa Lakes");
    revalidated.length = 0;
    const timeout = () => {
      throw new DOMException("timed out", "TimeoutError");
    };
    vi.stubGlobal("fetch", fakeApi({ change: timeout }));
    expect(await renameAreaAction("a1", "Skyway")).toBe("unconfirmed");
    expect(await deleteAreaAction("a1")).toBe("unconfirmed");
    vi.stubGlobal("fetch", fakeApi({ change: () => reply({ code: "areas_unavailable" }, 503) }));
    expect(await deleteAreaAction("a1")).toBe("unconfirmed");
    expect(revalidated).toEqual(["/areas", "/areas", "/areas"]);
  });

  it("GivenTheSessionExpired_WhenDeleting_ThenGoesToSignIn", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => reply({ code: "unauthenticated" }, 401)),
    );
    const error = await deleteAreaAction("a1").catch((e: unknown) => e);
    expect(redirectTarget(error)).toBe("/sign-in?next=%2Fareas");
  });
});

describe("the comparison table (MEDI-318)", () => {
  const streamed = async () => {
    const { prelude } = await prerender(await AreasPage());
    return new Response(prelude).text();
  };
  const glance = (weather: Record<string, unknown>, avalanche: Record<string, unknown>) =>
    reply({
      elevationFeet: 10318,
      station: null,
      weather: { snow: null, noSnow: false, modelsDisagree: false, gustMph: null, ...weather },
      avalanche: {
        level: null,
        day: "",
        dayName: "",
        center: "",
        centerShortName: "",
        warning: false,
        today: null,
        tomorrow: null,
        problems: [],
        ...avalanche,
      },
    });
  const listed = (count: number) =>
    reply({
      areas: Array.from({ length: count }, (_, i) => ({
        id: `a${i + 1}`,
        name: `Area ${i + 1}`,
        latitude: 39.1,
        longitude: -107.6,
        placeName: "",
        createdAt: "2026-12-26T09:00:00Z",
      })),
    });

  it("GivenAnArea_WhenOpened_ThenItsRowShowsSnowAndDangerFromTheGlance", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(1),
        glance: () =>
          glance(
            {
              status: "ok",
              next7d: { average: 9.8, likelyLow: 8, likelyHigh: 11.5, modelsSplit: true },
            },
            { status: "rated", level: 3, today: { above: 3, near: 3, below: 2 } },
          ),
      }),
    );
    const html = await streamed();
    const text = plain(html);
    expect(text).toContain("10″");
    expect(text).toContain("likely 8–12″");
    expect(text).toContain("Models split");
    expect(text).toContain("Today 3 Considerable");
    expect(html).toContain("danger-swatch-3");
    expect(text).toContain("1 of 25 areas.");
  });

  it("GivenAWarningInOneArea_WhenOpened_ThenOnlyThatRowSaysSo", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(2),
        glance: (id) =>
          glance({ status: "daily_limit" }, { status: "rated", level: 3, warning: id === "a1" }),
      }),
    );
    const table = /<table[^]*<\/table>/.exec(await streamed())?.[0] ?? "";
    expect(plain(table).split("Avalanche warning").length - 1).toBe(1);
  });

  it("GivenTheDailyLimitForEveryArea_WhenOpened_ThenSaysSoOnceAndStillShowsDanger", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(3),
        glance: () =>
          glance(
            { status: "daily_limit" },
            { status: "rated", level: 2, today: { above: 2, near: 2, below: 1 } },
          ),
      }),
    );
    const text = plain(await streamed());
    expect(text.split("used its weather data for the day").length - 1).toBe(1);
    // Once in the danger column and once under the name, of which a table shows one.
    expect(text.split("Today 2 Moderate").length - 1).toBe(6);
  });

  it("GivenOneAreaFailsAndAnotherIsExpired_WhenOpened_ThenEachSaysWhichWithNoDangerColour", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(2),
        glance: (id) =>
          id === "a1"
            ? reply({ code: "areas_unavailable" }, 503)
            : glance({ status: "failed" }, { status: "expired", level: 3 }),
      }),
    );
    const html = await streamed();
    const failed = /<tr role="row" class="area-failed">.*?<\/tr>/.exec(html)?.[0] ?? "";
    expect(plain(failed)).toContain("Area 1");
    expect(failed.split("Didn&#x27;t load").length - 1).toBe(14);
    expect(plain(html)).toContain("No new avalanche forecast yet.");
    expect(html).not.toContain("danger-swatch-");
  });

  it("GivenAreas_WhenOpenedWithoutStreaming_ThenEachRowIsAPlaceholder", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => listed(2), glance: () => new Promise(() => {}) }));
    const html = await open();
    expect(html.split('<tr role="row" class="area-loading">').length - 1).toBe(2);
  });
});

describe("ForecastPage and Save this area", () => {
  const point = { latitude: "39.2", longitude: "-107.6" };
  const streamed = async (node: ReactNode) => {
    const { prelude } = await prerender(node);
    return new Response(prelude).text();
  };
  const forecastPage = async () =>
    streamed(await ForecastPage({ searchParams: Promise.resolve(point) }));

  it("GivenAPointThatIsntSaved_WhenTheForecastOpens_ThenOffersToSaveItInOneStepWithThePlaceName", async () => {
    const html = await forecastPage();
    const saveForm = /<form [^>]*class="save-area"[^]*?<\/form>/.exec(html)?.[0] ?? "";
    expect(saveForm).toContain('<button type="submit">Save this area</button>');
    // What the button posts: the place's name and the point, none of them a field to fill in.
    const posted = Object.fromEntries(
      [...saveForm.matchAll(/<input type="hidden" name="(\w+)" value="([^"]*)"\/>/g)].map((m) => [
        m[1],
        m[2],
      ]),
    );
    expect(posted).toEqual({ name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" });
    expect(html).not.toMatch(/<input (?![^>]*type="hidden")[^>]*(latitude|longitude)/i);
    expect(html).not.toMatch(/<label[^>]*>(Latitude|Longitude)/);
    // Pressing it saves the area under the place's name; the page then offers it no more.
    expect(await saveAreaAction(SAVE_IDLE, form(posted))).toEqual({
      status: "saved",
      name: "Grand Mesa",
    });
    const after = await forecastPage();
    expect(after).not.toContain("Save this area");
    expect(/<h1[^>]*>([^<]*)<\/h1>/.exec(after)?.[1]).toBe("Grand Mesa");
  });

  it("GivenASavedPoint_WhenTheForecastOpens_ThenDoesntOfferIt", async () => {
    await saveAreaAction(SAVE_IDLE, form({ name: "Mesa", ...point }));
    expect(await forecastPage()).not.toContain("Save this area");
  });

  it("GivenTheAreasCantBeRead_WhenTheForecastOpens_ThenItShowsAsBeforeWithoutTheOffer", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => reply({}, 503) }));
    const html = await forecastPage();
    expect(html).not.toContain("Save this area");
    expect(plain(html)).not.toMatch(/Rename|Delete/);
    expect(html).toContain("Next storm");
  });
});

describe("ForecastPage Rename and Delete for a saved area (MEDI-317)", () => {
  const point = { latitude: "39.2", longitude: "-107.6" };
  const header = async (params: Record<string, string>) => {
    const { prelude } = await prerender(
      await ForecastPage({ searchParams: Promise.resolve(params) }),
    );
    const html = await new Response(prelude).text();
    return /<header class="forecast-head">[^]*?<\/header>/.exec(html)?.[0] ?? "";
  };

  it("GivenASavedArea_WhenItsForecastOpens_ThenRenameAndDeleteNamingItSitByTheHeading", async () => {
    await saveAreaAction(SAVE_IDLE, form({ name: "Red Mountain Pass", ...point }));
    const head = await header({ ...point, area: "a1" });
    expect(head).toContain("<h1>Red Mountain Pass</h1>");
    expect(plain(head)).toContain("Rename Red Mountain Pass");
    expect(plain(head)).toContain("Delete Red Mountain Pass");
    expect(head).not.toContain("Save this area");
  });

  it("GivenAPointThatIsntSaved_WhenTheForecastOpens_ThenThereIsNoRenameOrDelete", async () => {
    await saveAreaAction(SAVE_IDLE, form({ name: "Elsewhere", latitude: "40", longitude: "-105" }));
    const head = await header({ ...point, area: "a1" });
    expect(head).toContain("Save this area");
    expect(plain(head)).not.toMatch(/Rename|Delete/);
  });

  it("GivenADeleteFromTheForecastPage_WhenDone_ThenTheAreasPageNoLongerListsIt", async () => {
    await saveAreaAction(SAVE_IDLE, form({ name: "Red Mountain Pass", ...point }));
    revalidated.length = 0;
    expect(await deleteAreaAction("a1")).toBe("done");
    expect(revalidated).toEqual(["/areas"]);
    expect(plain(await open())).not.toContain("Red Mountain Pass");
  });
});

describe("ForecastPage heading for a saved area (MEDI-280)", () => {
  // The fake API's forecast is always Grand Mesa's sample, whatever the point; the saved area's
  // point is what the link must match.
  const point = { latitude: "39.2", longitude: "-107.6" };
  const opened = async (params: Record<string, string>) => {
    const searchParams = Promise.resolve(params);
    const { prelude } = await prerender(await ForecastPage({ searchParams }));
    const html = await new Response(prelude).text();
    const meta = await generateMetadata({ searchParams });
    return {
      html,
      heading: /<h1[^>]*>([^<]*)<\/h1>/.exec(html)?.[1],
      title: meta.title,
    };
  };
  const save = (name: string, at = point) => saveAreaAction(SAVE_IDLE, form({ name, ...at }));

  it("GivenASavedAreaOpenedFromTheAreasPage_WhenTheForecastOpens_ThenItsNameHeadsThePageAndTitle", async () => {
    await save("Red Mountain Pass");
    const shown = await opened({ ...point, area: "a1" });
    expect(shown.heading).toBe("Red Mountain Pass");
    expect(shown.title).toBe("Red Mountain Pass | Medi");
    // The place stays, once, inside Manage.
    expect(
      plain(shown.html).split("Grand Mesa, Mesa County, Colorado, United States"),
    ).toHaveLength(2);
  });

  it("GivenAnOldLinkWithNoId_WhenItsPointIsSaved_ThenTheSavedNameStillShows", async () => {
    await save("Red Mountain Pass");
    expect((await opened(point)).heading).toBe("Red Mountain Pass");
  });

  it.each([
    ["an unknown or another user's id", "not-mine"],
    ["an id that can't be one", "../a1"],
  ])("GivenTheLinkCarries %s_WhenItsPointIsSaved_ThenTheSavedNameStillShows", async (_n, area) => {
    // The point decides, as it does for the AI summary and "Save this area", so the heading
    // never disagrees with them.
    await save("Red Mountain Pass");
    const shown = await opened({ ...point, area });
    expect(shown.heading).toBe("Red Mountain Pass");
    expect(shown.title).toBe("Red Mountain Pass | Medi");
    expect(shown.html).not.toContain("Save this area");
  });

  it("GivenTheLinkCarriesAnIdWhoseAreaIsAtAnotherPoint_WhenTheForecastOpens_ThenThePlaceHeadsItWithNoError", async () => {
    await save("Red Mountain Pass");
    const shown = await opened({ latitude: "39.3", longitude: "-107.6", area: "a1" });
    expect(shown.heading).toBe("Grand Mesa");
    expect(shown.title).toBe("Grand Mesa | Medi");
    // The heading and its line carry no error. (The fake API fails the AI summary, which has its
    // own message further down.)
    const head = shown.html.slice(0, shown.html.indexOf("</p>", shown.html.indexOf("head-facts")));
    expect(head).toContain("<h1>Grand Mesa</h1>");
    expect(head).not.toMatch(/role="alert"|didn|couldn/);
    expect(shown.html).toContain("Next storm");
  });
});

describe("ForecastPage opened from a search result (MEDI-488)", () => {
  // The fake API's lookup always answers "Grand Mesa, Mesa County, Colorado, United States", which
  // stands in for the road a pass is looked up as.
  const point = { latitude: "39.2", longitude: "-107.6" };
  const wolfCreek = {
    name: "Wolf Creek Pass",
    kind: "pass" as const,
    region: "Mineral County, Colorado, United States",
    latitude: 39.2,
    longitude: -107.6,
    official: false,
  };
  const picked = Object.fromEntries(new URLSearchParams(placeHref(wolfCreek).split("?")[1]));
  const opened = async (params: Record<string, string | string[]>) => {
    const searchParams = Promise.resolve(params);
    const { prelude } = await prerender(await ForecastPage({ searchParams }));
    const html = await new Response(prelude).text();
    const { title } = await generateMetadata({ searchParams });
    return {
      html,
      heading: /<h1[^>]*>([^<]*)<\/h1>/.exec(html)?.[1],
      title,
      posted: Object.fromEntries(
        [...html.matchAll(/<input type="hidden" name="(\w+)" value="([^"]*)"\/>/g)].map((m) => [
          m[1]!,
          m[2]!,
        ]),
      ),
    };
  };

  it("GivenAPickedPass_WhenTheForecastOpens_ThenItsNameIsTheHeadingAndTitle", async () => {
    const shown = await opened(picked);
    expect(shown.heading).toBe("Wolf Creek Pass");
    expect(shown.title).toBe("Wolf Creek Pass | Medi");
    // The lookup's address stays, once, in the footer.
    expect(
      plain(shown.html).split("Grand Mesa, Mesa County, Colorado, United States"),
    ).toHaveLength(2);
  });

  it("GivenAPickedPass_WhenSaved_ThenTheAreaHasItsNameWithNoRename", async () => {
    const { posted } = await opened(picked);
    expect(posted).toEqual({ name: "Wolf Creek Pass", ...point });
    expect(await saveAreaAction(SAVE_IDLE, form(posted))).toEqual({
      status: "saved",
      name: "Wolf Creek Pass",
    });
    expect((await opened(point)).heading).toBe("Wolf Creek Pass");
  });

  it("GivenALink_WhenTheForecastOpens_ThenTheSaveSheetIsToldWhetherItsNameWasPicked", async () => {
    const pickedFor = async (params: Record<string, string>) => {
      const page = await ForecastPage({ searchParams: Promise.resolve(params) });
      // The page is inside the elevation choices (MEDI-653).
      return page.props.children.props.children.props.saveArea.props.picked as boolean;
    };
    expect(await pickedFor(picked)).toBe(true);
    expect(await pickedFor(point)).toBe(false);
    expect(await pickedFor({ ...point, name: " " })).toBe(false);
  });

  it("GivenThePointIsASavedArea_WhenTheLinkHasAnotherName_ThenTheSavedNameWins", async () => {
    await saveAreaAction(SAVE_IDLE, form({ name: "Our pass", ...point }));
    const shown = await opened(picked);
    expect([shown.heading, shown.title]).toEqual(["Our pass", "Our pass | Medi"]);
  });

  it.each([
    ["no name", undefined],
    ["a blank name", "   "],
    ["a name over 60 characters", "x".repeat(61)],
    ["a name with a control character", "Wolf\u0007Creek"],
    ["a name with a line break", "Wolf\nCreek"],
  ])("GivenTheLinkCarries %s_ThenTheLookupsNameShowsAndIsSaved", async (_name, name) => {
    const shown = await opened(name === undefined ? point : { ...point, name });
    expect(shown.heading).toBe("Grand Mesa");
    expect(shown.title).toBe("Grand Mesa | Medi");
    expect(shown.posted.name).toBe("Grand Mesa");
  });

  it("GivenMarkupInTheLinksName_WhenTheForecastOpens_ThenItShowsAsPlainText", async () => {
    const shown = await opened({ ...point, name: "<img src=x onerror=alert(1)>" });
    expect(shown.heading).toBe("&lt;img src=x onerror=alert(1)&gt;");
    expect(shown.html).not.toContain("<img src=x");
    // Next.js escapes the title when it writes the tag; Medi passes it on as text.
    expect(shown.title).toBe("<img src=x onerror=alert(1)> | Medi");
  });
});

describe("the account's units (MEDI-899)", () => {
  const point = { latitude: "39.2", longitude: "-107.6" };
  const likely = (average: number) => ({
    average,
    likelyLow: average - 3,
    likelyHigh: average + 3,
  });
  const snow = { ...likely(9.2), modelsSplit: false };
  const day = {
    date: "2026-12-30",
    high: likely(21),
    low: likely(9),
    sky: { word: "Cloudy", agree: 3, models: 4 },
    gust: { ...likely(32), peaksAt: "2026-12-30T14:00:00-07:00", windFromDeg: 270 },
    wind: likely(12),
    freezing: likely(9420),
  };
  /** A glance with a value in every column, an elevation besides the default, and good snow. */
  const fullGlance = {
    elevationFeet: 10318,
    weather: {
      status: "ok",
      ...{ next24h: snow, next3d: snow, next7d: snow, next14d: { ...snow, models: 3 } },
      days: [day, day, day],
    },
    avalanche: {
      status: "rated",
      level: 2,
      centerShortName: "CAIC",
      today: { above: 2, near: 2, below: 1 },
      tomorrow: { above: 2, near: 2, below: 1 },
    },
    station: {
      ...{ name: "Mesa Lakes", distanceMiles: 2, date: "2026-12-30" },
      ...{ newSnow24hInches: 4, depthInches: 30 },
    },
    snowpack: {
      ...{ percentOfNormal: 124, waterInches: 11.8, normalInches: 9.5, percentOfPeak: 47 },
      ...{ date: "2026-12-29", stationName: "Park Reservoir", distanceMiles: 4.2, source: {} },
    },
    elevations: [
      { label: "Place", feet: 10318, default: true, next7d: snow },
      { label: "Ski line", feet: 12500, next7d: snow },
    ],
    goodSnow: {
      reason: "the API's own sentence, which Medi doesn't show",
      ...{ averageInches: 9.2, lastDay: "Friday" },
    },
  };
  /** The API's answers with GET /me saying `units`, or `me` in its place. */
  const answering = (units: unknown, me = () => reply({ email: "friend@example.com", units })) => {
    const list = () => {
      const elevations = [10318, 12500].map((feet) => ({ label: "", feet }));
      const at = { latitude: 39.2, longitude: -107.6, placeName: "" };
      const area = { id: "a1", name: "Mesa", ...at, createdAt: "2026-12-26T09:00:00Z", elevations };
      return reply({ areas: [area] });
    };
    const api = fakeApi({ list, glance: () => reply(fullGlance) });
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) =>
      new URL(url).pathname === "/me" ? me() : api(url, init),
    );
  };
  const areasText = async () => {
    const { prelude } = await prerender(await AreasPage(), { progressiveChunkSize: Infinity });
    return plain(await new Response(prelude).text());
  };

  it("GivenMetric_WhenAreasOpens_ThenNothingOnThePageIsInInchesFeetMilesOrMph", async () => {
    answering("metric");
    const text = await areasText();
    for (const words of [
      "23 cm23 centimetres",
      "high -6 degrees Celsius, low -13 degrees Celsius",
      "gusts 51 km/h W, 2 PMgusts 51 kilometres an hour from the west, 2 PM",
      "2,850 m2,850 metres",
      "3,145 m, CAIC3,145 metres, CAIC",
      "Park Reservoir, 6.8 kmPark Reservoir, 6.8 kilometres",
      "300 mm water",
      "Good snow 23 cm of dry snow by Friday, light wind",
    ]) {
      expect(text).toContain(words);
    }
    expect(text).not.toMatch(/″|\d ?(ft|mph|mi|miles?|inch(es)?|°F|feet)\b|°F|the API's own/);
  });

  it("GivenInches_WhenAreasOpens_ThenTheWordsItHadBefore", async () => {
    answering("imperial");
    const text = await areasText();
    for (const words of [
      "9″9 inches",
      "high 21°F, low 9°F",
      "gusts 32 mph W, 2 PM",
      "9,400 ft",
      "10,318 ft, CAIC",
      "Park Reservoir, 4.2 mi",
      "11.8″ water",
      "Good snow 9″ of dry snow by Friday, light wind",
    ]) {
      expect(text).toContain(words);
    }
    expect(text).not.toMatch(/\d (cm|mm|m|km|km\/h)\b|metres|Celsius/);
  });

  it.each([
    ["the API can't say who it is", () => reply({ code: "keys_unavailable" }, 503)],
    ["the call fails", () => Promise.reject(new Error("down"))],
    [
      "the units are ones Medi doesn't know",
      () => reply({ email: "a@example.com", units: "furlongs" }),
    ],
  ])("GivenTheUnitsCantBeRead: %s_WhenAreasOpens_ThenInches", async (_why, me) => {
    answering("metric", me);
    const text = await areasText();
    expect(text).toContain("9″9 inches");
    expect(text).not.toContain("23 cm");
  });

  it("GivenMetric_WhenAForecastOpens_ThenSavingAndEditingAnAreaFollowItToo", async () => {
    const parts = async (searchParams: Record<string, string>) =>
      // Inside the units (MEDI-898) and the elevation choices (MEDI-653).
      (await ForecastPage({ searchParams: Promise.resolve(searchParams) })).props.children.props
        .children.props;
    answering("metric");
    expect((await parts(point)).manage.props.units).toBe("metric");
    expect((await parts({ ...point, latitude: "40" })).saveArea.props.units).toBe("metric");
    expect((await parts({ ...point, view: "snowpack" })).nearby.props.point.units).toBe("metric");
    // The rest, such as the map and the add-place sheet, reads them from the context round the page.
    const page = await ForecastPage({ searchParams: Promise.resolve(point) });
    expect(page.props.units).toBe("metric");
    answering("imperial");
    expect((await parts(point)).manage.props.units).toBe("imperial");
  });
});

describe("the Areas page and the owner (MEDI-639)", () => {
  it("GivenTheOwner_WhenAreasOpens_ThenThePageHasNoAdminLink", async () => {
    const api = fakeApi({});
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) =>
      new URL(url).pathname === "/me"
        ? reply({ uid: "u", email: "owner@example.com", owner: true })
        : api(url, init),
    );
    const { prelude } = await prerender(await AreasPage());
    const html = await new Response(prelude).text();
    // The link is in the navigation, in the root layout.
    expect(html).not.toContain('href="/admin"');
  });
});
