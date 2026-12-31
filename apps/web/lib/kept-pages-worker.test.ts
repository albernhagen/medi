import { readFileSync } from "node:fs";
import { join } from "node:path";
import { runInNewContext } from "node:vm";
import { describe, expect, it } from "vitest";
import { AREA_LIMIT } from "../app/areas/areas";
import { ACCOUNT_HEADER, KEPT_FILES, KEPT_PAGES, NO_ACCOUNT } from "./kept-pages";

// The pages public/sw.js keeps (MEDI-651, ADR-0328). The real script runs on stand-ins for the
// browser's stores, network and clock. The browser test is e2e/kept-pages.spec.ts.

const SITE = "https://medi.example.com";
const SCRIPT = readFileSync(join(import.meta.dirname, "../public/sw.js"), "utf8");

/** The browser's CacheStorage: named stores of answers by address. */
class Stores {
  stores = new Map<string, Map<string, Response>>();
  constructor(private download: (url: string) => Promise<Response>) {}
  has = async (name: string) => this.stores.has(name);
  delete = async (name: string) => this.stores.delete(name);
  open = async (name: string) => {
    if (!this.stores.has(name)) this.stores.set(name, new Map());
    const entries = this.stores.get(name)!;
    const at = (key: string | { url: string }) => (typeof key === "string" ? key : key.url);
    return {
      keys: async () => [...entries.keys()].map((url) => ({ url })),
      match: async (key: string | { url: string }) => entries.get(at(key))?.clone(),
      delete: async (key: string | { url: string }) => entries.delete(at(key)),
      put: async (key: string | { url: string }, response: Response) => {
        const body = await response.arrayBuffer();
        entries.set(at(key), new Response(body, { headers: response.headers }));
      },
      add: async (url: string) => {
        const response = await this.download(url);
        if (!response.ok) throw new TypeError("not ok");
        entries.set(url, response);
      },
    };
  };
}

type Answer = () => Promise<Response>;
interface Ask {
  method?: string;
  mode?: string;
  headers?: Record<string, string>;
}

const FILE = "/_next/static/chunks/app.js";
const html = (words: string, body = "") =>
  `<!DOCTYPE html><html lang="en"><head><script src="${FILE}"></script></head><body>${body}` +
  `<span hidden="" data-medi-keep="${words}"></span></body></html>`;

function page(body: string, account: string | null = "ann", init: ResponseInit = {}): Response {
  const headers = new Headers({
    "content-type": "text/html; charset=utf-8",
    "content-security-policy": "script-src 'nonce-1'",
    ...(account ? { [ACCOUNT_HEADER]: account } : {}),
  });
  return new Response(body, { headers, ...init });
}

const forecastPath = (id: string, more = "") =>
  `/forecast?latitude=39.1&longitude=-107.6${more}&area=${id}`;

/** The worker as the installed app starts it, unless `on` is false. */
function worker({ on = true } = {}) {
  const asked: string[] = [];
  const answers = new Map<string, Answer>();
  const handlers = new Map<string, (event: object) => void>();
  const timers: (() => void)[] = [];
  const network = async (url: string): Promise<Response> => {
    const path = url.slice(SITE.length);
    asked.push(path);
    if (path.startsWith("/_next/") && !answers.has(path)) return new Response("script");
    const answer = answers.get(path);
    if (!answer) throw new TypeError("Failed to fetch");
    return answer();
  };
  const caches = new Stores(network);
  if (on) caches.stores.set(KEPT_FILES, new Map());
  let time = Date.parse("2026-12-30T01:55:00Z");
  const self = {
    location: { origin: SITE },
    skipWaiting: async () => {},
    clients: { claim: async () => {} },
    addEventListener: (type: string, handler: (event: object) => void) =>
      handlers.set(type, handler),
  };
  runInNewContext(SCRIPT, {
    self,
    URL,
    URLSearchParams,
    Headers,
    Response: Object.assign(
      function (body: BodyInit, init: ResponseInit) {
        return new Response(body, init);
      },
      { redirect: (url: string, status: number) => Response.redirect(url, status) },
    ),
    caches,
    fetch: (request: { url: string }) => network(request.url),
    setTimeout: (done: () => void) => timers.push(done),
    Date: { now: () => time },
  });

  /** One request: its answer, and the work the browser waits for after it. */
  const ask = (path: string, { method = "GET", mode = "navigate", headers = {} }: Ask = {}) => {
    const waits: Promise<unknown>[] = [];
    let answer: Promise<Response> | undefined;
    const request = { url: `${SITE}${path}`, method, mode, headers: new Headers(headers) };
    handlers.get("fetch")!({
      request,
      waitUntil: (work: Promise<unknown>) => waits.push(work),
      respondWith: (response: Promise<Response>) => (answer = response),
    });
    const settled = async () => {
      await answer?.catch(() => {});
      while (waits.length > 0) await waits.shift();
    };
    return { answer, settled };
  };
  /** Loads a page and waits until it is kept or not. */
  const load = async (path: string, response?: Response | Answer, how?: Ask) => {
    if (response)
      answers.set(path, typeof response === "function" ? response : async () => response.clone());
    const asking = ask(path, how);
    const text = await (await asking.answer)?.text();
    await asking.settled();
    return text;
  };
  const offline = () => answers.clear();
  const kept = () =>
    [...(caches.stores.get(KEPT_PAGES)?.keys() ?? [])].map((url) => url.slice(SITE.length)).sort();
  /** Time passes until the network counts as slow. */
  const slow = async () => {
    await new Promise((done) => setImmediate(done));
    timers.splice(0).forEach((done) => done());
  };
  const wait = (ms: number) => (time += ms);
  return { ask, load, asked, answers, offline, kept, slow, wait, caches, timers };
}

const AREAS_PAGE = html("areas a1 a2", "all areas");

describe("a kept page", () => {
  it("GivenNoSignal_WhenAreasOpens_ThenTheLastLoadedCopyShowsWithItsLoadTime", async () => {
    const { load, offline } = worker();
    await load("/areas", page(AREAS_PAGE));
    offline();
    const text = await load("/areas");
    expect(text).toContain("all areas");
    expect(text).toContain(`<html data-kept="${Date.parse("2026-12-30T01:55:00Z")}" lang="en">`);
  });

  it("GivenItsScriptsNeedANonce_WhenShown_ThenItHasItsOwnPolicyAndNoneOfTheWorkersNotes", async () => {
    const { load, ask, offline } = worker();
    await load("/areas", page(AREAS_PAGE));
    offline();
    const shown = (await ask("/areas").answer)!;
    expect(shown.headers.get("content-security-policy")).toBe("script-src 'nonce-1'");
    expect([...shown.headers.keys()]).toEqual(["content-security-policy", "content-type"]);
  });

  it("GivenTheNetworkAnswers_WhenOpened_ThenItsPageShowsAndNeverTheKeptOne", async () => {
    const { load } = worker();
    await load("/areas", page(AREAS_PAGE));
    const text = await load("/areas", page(html("areas a1 a2", "newer")));
    expect(text).toContain("newer");
    expect(text).not.toContain("data-kept=");
  });

  it("GivenAServerError_WhenOpened_ThenTheErrorShowsAndTheCopyStays", async () => {
    const { load, offline } = worker();
    await load("/areas", page(AREAS_PAGE));
    expect(await load("/areas", page("down", null, { status: 503 }))).toBe("down");
    offline();
    expect(await load("/areas")).toContain("all areas");
  });

  it("GivenNoAnswerIn5Seconds_ThenTheKeptCopyShowsAsSlow_AndTheLateAnswerIsKeptWithNoSecondRequest", async () => {
    const { load, ask, answers, asked, slow, offline } = worker();
    await load("/areas", page(AREAS_PAGE));
    let arrive: (response: Response) => void = () => {};
    answers.set("/areas", () => new Promise((done) => (arrive = done)));
    asked.length = 0;
    const { answer, settled } = ask("/areas");
    await slow();
    const text = await (await answer!).text();
    expect(text).toMatch(/<html data-kept="\d+" data-kept-slow="" lang/);
    arrive(page(html("areas a1", "late")));
    await settled();
    expect(asked).toEqual(["/areas"]);
    offline();
    expect(await load("/areas")).toContain("late");
  });

  it("GivenAForecastLoadedInOneView_WhenAnotherIsOpenedOffline_ThenGoesToTheKeptOnesAddress", async () => {
    const { load, ask, asked, offline } = worker();
    const path = forecastPath("a1", "&view=avalanche");
    await load(path, page(html("forecast a1", "one")));
    offline();
    const moved = (await ask(forecastPath("a1")).answer)!;
    expect(moved.status).toBe(302);
    expect(moved.headers.get("location")).toBe(`${SITE}${path}#`);
    asked.length = 0;
    expect(await load(path)).toContain("one");
    // The person opened one page, so Medi asks for one.
    expect(asked).toEqual([]);
  });

  it.each([
    ["its point alone", "/forecast?latitude=39.1&longitude=-107.6"],
    ["no place, as online", "/forecast"],
  ])("GivenAKeptForecast_WhenOpenedOfflineBy %s_ThenItIsFound", async (_name, path) => {
    const { load, ask, offline } = worker();
    await load(forecastPath("a1"), page(html("forecast a1")));
    offline();
    const { headers } = (await ask(path).answer)!;
    expect(headers.get("location")).toBe(`${SITE}${forecastPath("a1")}#`);
  });

  it("GivenOneAreasForecast_WhenAnotherAreaIsOpenedOffline_ThenItDoesntStandIn", async () => {
    const { load, offline } = worker();
    await load(forecastPath("a1"), page(html("forecast a1", "one")));
    offline();
    for (const path of [forecastPath("a2"), "/forecast?latitude=40&longitude=-107.6"]) {
      expect(await load(path)).toContain("wasn't loaded on this device before");
    }
  });
});

describe("a page with no kept copy", () => {
  it("GivenNoSignal_ThenMediSaysItWasntLoadedHere", async () => {
    const { ask } = worker();
    const shown = (await ask("/areas").answer)!;
    expect(await shown.text()).toContain("This page wasn't loaded on this device before");
    expect(shown.headers.get("content-security-policy")).toContain("default-src 'none'");
  });

  it("GivenAPageMediNeverKeeps_WhenThereIsNoSignal_ThenItOnlySaysItNeedsAConnection", async () => {
    const text = await worker().load("/notifications");
    expect(text).toContain("Medi can't show this page without a connection.");
    expect(text).not.toContain("wasn't loaded");
  });

  it("GivenASlowNetwork_ThenItWaitsForTheAnswer", async () => {
    const { ask, answers, slow } = worker();
    let arrive: (response: Response) => void = () => {};
    answers.set("/areas", () => new Promise((done) => (arrive = done)));
    const { answer } = ask("/areas");
    let shown = false;
    void answer!.then(() => (shown = true));
    await slow();
    await new Promise((done) => setImmediate(done));
    expect(shown).toBe(false);
    arrive(page(AREAS_PAGE));
    expect(await (await answer!).text()).toContain("all areas");
  });

  it("GivenASlowNetwork_WhenItFailsInTheEnd_ThenMediSaysItWasntLoadedHere", async () => {
    const { ask, answers, slow } = worker();
    let fail: (error: Error) => void = () => {};
    answers.set("/areas", () => new Promise((_done, refuse) => (fail = refuse)));
    const { answer } = ask("/areas");
    await slow();
    fail(new TypeError("Failed to fetch"));
    expect(await (await answer!).text()).toContain("wasn't loaded on this device before");
  });
});

describe("what is kept", () => {
  it("GivenAPage_WhenItLoads_ThenOnlyItAndItsMissingFilesAreAskedFor", async () => {
    const { load, asked } = worker();
    await load("/areas", page(AREAS_PAGE));
    await load("/areas");
    expect(asked).toEqual(["/areas", FILE, "/areas"]);
  });

  it("GivenABrowserWhereTheInstalledAppNeverOpened_ThenNothingIsKept", async () => {
    const { load, caches } = worker({ on: false });
    await load("/areas", page(AREAS_PAGE));
    await load(FILE, undefined, { mode: "no-cors" });
    expect(caches.stores.size).toBe(0);
  });

  it.each<[string, () => Response]>([
    ["has no mark, as when the list or the forecast didn't load", () => page("<html></html>")],
    ["is cut off", () => page(html("areas a1").replace("</html>", ""))],
    [
      "breaks off",
      () => {
        const body = new ReadableStream({
          start(stream) {
            stream.enqueue(new TextEncoder().encode(html("areas a1")));
            stream.error(new Error("connection lost"));
          },
        });
        return page(body as unknown as string);
      },
    ],
    ["has rows that all failed", () => page(html("areas-failed a1 a2"))],
    ["is a redirect", () => Response.redirect(`${SITE}/welcome`, 307)],
    ["is an error", () => page(html("areas a1"), "ann", { status: 500 })],
    ["came without an account", () => page(html("areas a1"), null)],
  ])("GivenAKeptCopy_WhenTheNextPage %s_ThenTheCopyStays", async (_name, next) => {
    const { load, ask, answers, offline } = worker();
    await load("/areas", page(AREAS_PAGE));
    answers.set("/areas", async () => next());
    await ask("/areas").settled();
    offline();
    expect(await load("/areas")).toContain("all areas");
  });

  it("GivenAScriptThatDoesntLoad_ThenThePageThatNeedsItIsntKept", async () => {
    const { load, answers, kept } = worker();
    answers.set(FILE, async () => new Response("gone", { status: 404 }));
    await load("/areas", page(AREAS_PAGE));
    expect(kept()).toEqual([]);
  });

  it("GivenADeletedArea_WhenAreasLoads_ThenItsForecastIsDeleted", async () => {
    const { load, kept } = worker();
    for (const id of ["a1", "a2"]) await load(forecastPath(id), page(html(`forecast ${id}`)));
    await load("/areas", page(html("areas a2")));
    expect(kept()).toEqual(["/areas", "/forecast?area=a2"]);
  });

  it("GivenADeletedArea_WhenTheRouterLoadsAreasData_ThenItsForecastIsDeleted", async () => {
    const { load, kept } = worker();
    for (const id of ["a1", "a2"]) await load(forecastPath(id), page(html(`forecast ${id}`)));
    const data = page('5:["$","span",null,{"hidden":true,"data-medi-keep":"areas a2"}]', "ann", {
      headers: { "content-type": "text/x-component", [ACCOUNT_HEADER]: "ann" },
    });
    await load("/areas?_rsc=1", data, { mode: "cors", headers: { rsc: "1" } });
    expect(kept()).toEqual(["/forecast?area=a2"]);
  });

  it("GivenMoreForecastsThanAreasAPersonMayHave_ThenTheOldestGo", async () => {
    const { load, kept, wait } = worker();
    for (let i = 0; i <= AREA_LIMIT; i++) {
      await load(forecastPath(`a${i}`), page(html(`forecast a${i}`)));
      wait(1000);
    }
    expect(kept()).toHaveLength(AREA_LIMIT);
    expect(kept()).not.toContain("/forecast?area=a0");
  });

  it("GivenManyOldFiles_WhenAPageIsKept_ThenItsOwnStayAndOnlyTheNewestOthers", async () => {
    const { load, caches } = worker();
    await load("/areas", page(AREAS_PAGE));
    for (let i = 0; i < 80; i++) {
      await load(`/_next/static/chunks/old${i}.js`, undefined, { mode: "no-cors" });
    }
    await load("/areas");
    const files = [...caches.stores.get(KEPT_FILES)!.keys()];
    expect(files).toContain(`${SITE}${FILE}`);
    expect(files).toHaveLength(61);
    expect(files).toContain(`${SITE}/_next/static/chunks/old79.js`);
  });
});

describe("when the session changes", () => {
  const withKept = async () => {
    const it = worker();
    await it.load("/areas", page(AREAS_PAGE));
    await it.load(forecastPath("a1"), page(html("forecast a1")));
    expect(it.kept()).toHaveLength(2);
    return it;
  };

  it.each<[string, string, Ask]>([
    ["signs out", "/sign-in", { method: "POST", mode: "cors" }],
    ["is sent to sign in", "/sign-in?next=%2Fareas", {}],
    ["is sent there by the router", "/sign-in?next=%2Fareas&_rsc=1", { mode: "cors" }],
    ["isn't invited any more", "/sign-in?status=not-invited", {}],
    ["starts a new sign-in", "/sign-in/google", {}],
    ["comes back from Google", "/sign-in/callback?code=1", {}],
  ])("GivenKeptPages_WhenThePerson %s_ThenAllAreDeleted_EvenOffline", async (_name, path, how) => {
    const { ask, kept } = await withKept();
    const { settled } = ask(path, { headers: { rsc: "1" }, ...how });
    await settled();
    expect(kept()).toEqual([]);
  });

  /** A page's redirect as a worker gets it: a type, and nothing else. */
  const redirect = () =>
    Object.defineProperties(new Response(null), {
      type: { value: "opaqueredirect" },
      status: { value: 0 },
      ok: { value: false },
      clone: { value: redirect },
    });

  it.each(["/areas", forecastPath("a1")])(
    "GivenAKeptPageShownForASlowNetwork_WhenTheLateAnswerFor %s SendsToSignIn_ThenAllAreDeleted",
    async (path) => {
      const { ask, answers, slow, kept, asked } = await withKept();
      let arrive: (response: Response) => void = () => {};
      answers.set(path, () => new Promise((done) => (arrive = done)));
      asked.length = 0;
      const { answer, settled } = ask(path);
      await slow();
      expect(await (await answer!).text()).toContain("data-kept-slow");
      arrive(redirect());
      await settled();
      expect(kept()).toEqual([]);
      expect(asked).toEqual([path]);
    },
  );

  it("GivenAPageThatRedirectsElsewhere_WhenItsAnswerComes_ThenTheKeptPagesStay", async () => {
    const { ask, answers, kept } = await withKept();
    answers.set("/search?q=39.1,-107.6", async () => redirect());
    await ask("/search?q=39.1,-107.6").settled();
    expect(kept()).toHaveLength(2);
  });

  it("GivenASignedInPerson_WhenTheyOpenTheAccountPage_ThenTheirPagesStay", async () => {
    const { load, kept } = await withKept();
    await load("/sign-in", page("Signed in"));
    expect(kept()).toHaveLength(2);
  });

  it.each([
    ["another account", "bob"],
    ["no session", NO_ACCOUNT],
  ])("GivenAPageFor %s_ThenTheEarlierOnesAreGoneBeforeItShows", async (_name, account) => {
    const { ask, answers, kept } = await withKept();
    answers.set("/notifications", async () => page("theirs", account));
    await ask("/notifications").answer;
    expect(kept()).toEqual([]);
  });

  it("GivenAnotherAccount_WhenItsFirstPageLoads_ThenOnlyThatOneIsKept", async () => {
    const { load, kept, offline } = await withKept();
    await load("/areas", page(html("areas b1", "theirs"), "bob"));
    expect(kept()).toEqual(["/areas"]);
    offline();
    expect(await load("/areas")).toContain("theirs");
  });

  it("GivenAPageStillLoading_WhenThePersonSignsOut_ThenItIsntKept", async () => {
    const { ask, answers, kept } = await withKept();
    let arrive: (response: Response) => void = () => {};
    answers.set("/areas", () => new Promise((done) => (arrive = done)));
    const loading = ask("/areas");
    await ask("/sign-in", { method: "POST", mode: "cors" }).settled();
    arrive(page(AREAS_PAGE));
    await loading.settled();
    expect(kept()).toEqual([]);
  });
});

it("GivenAnythingElse_ThenTheWorkerLeavesItToTheBrowser", () => {
  const { ask } = worker();
  expect(ask("/areas", { method: "POST" }).answer).toBeUndefined();
  expect(ask("/search/places?q=a", { mode: "cors" }).answer).toBeUndefined();
  expect(ask("/icon.svg", { method: "HEAD", mode: "cors" }).answer).toBeUndefined();
  expect(ask("/sign-in/google").answer).toBeUndefined();
});
