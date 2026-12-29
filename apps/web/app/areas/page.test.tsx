import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastArea from "../@area/forecast/page";
import ForecastPage, { generateMetadata } from "../forecast/page";
import { sampleForecast } from "../forecast/sample";
import { addAreaAction, deleteAreaAction, renameAreaAction } from "./actions";
import { initialAddState } from "./areas";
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

const open = async (params: Record<string, string> = {}) =>
  renderToStaticMarkup(await AreasPage({ searchParams: Promise.resolve(params) }));
const form = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [k, v] of Object.entries(fields)) data.set(k, v);
  return data;
};

describe("AreasPage", () => {
  it("GivenNoAreas_WhenOpened_ThenShowsTheEmptyStateAndTheAddForm", async () => {
    const html = await open();
    expect(plain(html)).toContain("No areas yet");
    expect(html).toContain('<label for="area-name">Name</label>');
  });

  it("GivenANewArea_WhenAdded_ThenTheListShowsItAlsoAfterAReload", async () => {
    const state = await addAreaAction(
      initialAddState(),
      form({ name: "Mesa Lakes", latitude: "39.11539", longitude: "-107.6584" }),
    );
    expect(state.saved).toBe("Mesa Lakes");
    expect(revalidated).toEqual(["/areas"]);
    const html = await open();
    expect(html).toContain(
      'href="/forecast?latitude=39.11539&amp;longitude=-107.6584&amp;area=a1"',
    );
    expect(plain(html)).toContain("Mesa Lakes");
    expect(plain(html)).not.toContain("No areas yet");
  });

  it("GivenTheApiRefusesTheArea_WhenAdded_ThenKeepsWhatWasTypedAndRefreshesNothing", async () => {
    vi.stubGlobal("fetch", fakeApi({ create: () => reply({ code: "not_covered" }, 422) }));
    const typed = { name: "Paris", latitude: "48.85", longitude: "2.35" };
    const state = await addAreaAction(initialAddState(), form(typed));
    expect(state.input).toEqual(typed);
    expect(state.errors.point).toContain("US and Canada");
    expect(revalidated).toEqual([]);
  });

  it("GivenNoAnswerInTime_WhenAdded_ThenReadsTheListAgainAndDoesntSayItWasntSaved", async () => {
    const timeout = () => {
      throw new DOMException("timed out", "TimeoutError");
    };
    vi.stubGlobal("fetch", fakeApi({ create: timeout }));
    const typed = { name: "Mesa", latitude: "39.1", longitude: "-107.6" };
    const state = await addAreaAction(initialAddState(), form(typed));
    expect(state.input).toEqual(typed);
    expect(state.message).toContain("couldn't confirm");
    expect(state.message).not.toContain("wasn't saved");
    expect(revalidated).toEqual(["/areas"]);
  });

  it("GivenTheAreasCantBeRead_WhenOpened_ThenSaysSoWithoutTheEmptyState", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => reply({ code: "areas_unavailable" }, 503) }));
    const text = plain(await open());
    expect(text).toContain("Your areas didn&#x27;t load");
    expect(text).not.toContain("No areas yet");
  });

  it("GivenAPointInTheAddress_WhenOpened_ThenTheFormHasItFilledIn", async () => {
    const html = await open({ latitude: "39.2", longitude: "-107.6" });
    expect(html).toMatch(/id="area-latitude"[^>]*value="39.2"/);
    expect(html).toMatch(/id="area-longitude"[^>]*value="-107.6"/);
  });

  it("GivenASignedOutVisitor_WhenOpened_ThenGoesToSignInAndBackAndCallsNoApi", async () => {
    session.token = null;
    const error = await open().catch((e: unknown) => e);
    expect(redirectTarget(error)).toBe("/sign-in?next=%2Fareas");
    const withPoint = await open({ latitude: "39.2", longitude: "-107.6" }).catch((e) => e);
    expect(redirectTarget(withPoint)).toBe(
      `/sign-in?next=${encodeURIComponent("/areas?latitude=39.2&longitude=-107.6")}`,
    );
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheSessionExpired_WhenOpenedOrAdding_ThenGoesToSignIn", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => reply({ code: "unauthenticated" }, 401)),
    );
    expect(redirectTarget(await open().catch((e: unknown) => e))).toBe("/sign-in?next=%2Fareas");
    const adding = await addAreaAction(
      initialAddState(),
      form({ name: "Mesa", latitude: "39.1", longitude: "-107.6" }),
    ).catch((e: unknown) => e);
    expect(redirectTarget(adding)).toBe("/sign-in?next=%2Fareas");
  });
});

describe("renaming and deleting areas", () => {
  const add = (name: string) =>
    addAreaAction(initialAddState(), form({ name, latitude: "39.1", longitude: "-107.6" }));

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
    expect(plain(await open())).toContain("No areas yet");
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

describe("today's conditions in each row (MEDI-135)", () => {
  const streamed = async () => {
    const { prelude } = await prerender(await AreasPage({ searchParams: Promise.resolve({}) }));
    return new Response(prelude).text();
  };
  const glance = (weather: Record<string, unknown>, avalanche: Record<string, unknown>) =>
    reply({
      weather: { snow: null, noSnow: false, modelsDisagree: false, gustMph: null, ...weather },
      avalanche: { level: null, day: "", dayName: "", center: "", ...avalanche },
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

  it("GivenAnArea_WhenOpened_ThenItsRowShowsTodaysSnowWindAndDanger", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(1),
        glance: () =>
          glance(
            { status: "ok", snow: { low: 1, middle: 1.4, high: 1.8 }, gustMph: 34 },
            { status: "rated", level: 3, day: "tomorrow", dayName: "Saturday" },
          ),
      }),
    );
    const html = await streamed();
    const text = plain(html);
    expect(text).toContain("Snow today 1.4 in, gusts 34 mph");
    expect(text).toContain("Danger for Saturday: 3 Considerable");
    expect(html).toContain("danger-swatch-3");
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
    const text = plain(await streamed());
    expect(text.split("Avalanche warning in effect").length - 1).toBe(1);
  });

  it("GivenTheDailyLimitForEveryArea_WhenOpened_ThenSaysSoOnceAndStillShowsDanger", async () => {
    vi.stubGlobal(
      "fetch",
      fakeApi({
        list: () => listed(3),
        glance: () => glance({ status: "daily_limit" }, { status: "rated", level: 2 }),
      }),
    );
    const text = plain(await streamed());
    expect(text.split("used its weather data for the day").length - 1).toBe(1);
    expect(text.split("Danger on the forecast day: 2 Moderate").length - 1).toBe(3);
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
    const text = plain(html);
    expect(text).toContain("Today&#x27;s conditions didn&#x27;t load.");
    expect(text).toContain("Today&#x27;s snow and wind didn&#x27;t load.");
    expect(text).toContain("The avalanche forecast has expired.");
    expect(html).not.toContain("danger-swatch-");
  });

  it("GivenAreas_WhenOpenedWithoutStreaming_ThenEachRowReservesItsLine", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => listed(2), glance: () => new Promise(() => {}) }));
    const html = await open();
    expect(html.split('class="area-glance skeletons"').length - 1).toBe(2);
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

  it("GivenAPointThatIsntSaved_WhenTheForecastOpens_ThenOffersToSaveIt", async () => {
    const html = await forecastPage();
    expect(html).toContain(
      '<a href="/areas?latitude=39.2&amp;longitude=-107.6#area-name">Save this area</a>',
    );
  });

  it("GivenASavedPoint_WhenTheForecastOpens_ThenDoesntOfferIt", async () => {
    await addAreaAction(initialAddState(), form({ name: "Mesa", ...point }));
    expect(await forecastPage()).not.toContain("Save this area");
  });

  it("GivenTheAreasCantBeRead_WhenTheForecastOpens_ThenItShowsAsBeforeWithoutTheOffer", async () => {
    vi.stubGlobal("fetch", fakeApi({ list: () => reply({}, 503) }));
    const html = await forecastPage();
    expect(html).not.toContain("Save this area");
    expect(html).toContain("Snow, hour by hour");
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
    const area = await ForecastArea({ searchParams });
    const meta = await generateMetadata({ searchParams });
    return {
      html,
      heading: /<h1[^>]*>([^<]*)<\/h1>/.exec(html)?.[1],
      header: area?.props.area.name as string | undefined,
      title: meta.title,
    };
  };
  const save = (name: string, at = point) =>
    addAreaAction(initialAddState(), form({ name, ...at }));

  it("GivenASavedAreaOpenedFromTheAreasPage_WhenTheForecastOpens_ThenItsNameHeadsThePageAndTitle", async () => {
    await save("Red Mountain Pass");
    const shown = await opened({ ...point, area: "a1" });
    expect(shown.heading).toBe("Red Mountain Pass");
    expect(shown.header).toBe("Red Mountain Pass");
    expect(shown.title).toBe("Red Mountain Pass | Medi");
    // The place stays, once, in the quiet line under the heading.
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
    expect(shown.header).toBe("Red Mountain Pass");
    expect(shown.title).toBe("Red Mountain Pass | Medi");
    expect(shown.html).not.toContain("Save this area");
  });

  it("GivenTheLinkCarriesAnIdWhoseAreaIsAtAnotherPoint_WhenTheForecastOpens_ThenThePlaceHeadsItWithNoError", async () => {
    await save("Red Mountain Pass");
    const shown = await opened({ latitude: "39.3", longitude: "-107.6", area: "a1" });
    expect(shown.heading).toBe("Grand Mesa");
    expect(shown.header).toBe("Grand Mesa");
    expect(shown.title).toBe("Grand Mesa | Medi");
    // The heading and its line carry no error. (The fake API fails the AI summary, which has its
    // own message further down.)
    const head = shown.html.slice(0, shown.html.indexOf("</p>", shown.html.indexOf("head-facts")));
    expect(head).toContain("<h1>Grand Mesa</h1>");
    expect(head).not.toMatch(/role="alert"|didn|couldn/);
    expect(shown.html).toContain("Snow, hour by hour");
  });
});
