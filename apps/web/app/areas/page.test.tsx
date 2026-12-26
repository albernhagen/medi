import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastPage from "../forecast/page";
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
}) {
  const stored: Record<string, unknown>[] = [];
  return vi.fn(async (url: string, init?: RequestInit) => {
    const path = new URL(url).pathname;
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
    expect(html).toContain('href="/forecast?latitude=39.11539&amp;longitude=-107.6584"');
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
