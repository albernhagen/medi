import { readFileSync } from "node:fs";
import { join } from "node:path";
import { runInNewContext } from "node:vm";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AREA_LIMIT } from "../app/areas/areas";

// The pages public/sw.js keeps for when there is no connection (MEDI-651, ADR-0334): the script itself,
// run as the browser runs it, on stand-ins for the network, the browser's store and the clock. Making
// the copy is in kept-pages.test.ts, and all of it in a browser in e2e/offline-pages.spec.ts.

const SITE = "https://medi.example.com";
const SCRIPT = readFileSync(join(import.meta.dirname, "../public/sw.js"), "utf8");
const CSS = "/_next/static/chunks/a.css";
const FONT = "/_next/static/media/sofia.woff2";
/** 6:55 PM on a Tuesday in Denver. */
const LOADED = Date.parse("2026-12-30T01:55:00Z");
const POINT = { latitude: 39.05, longitude: -107.98, feet: 9800 };
const FORECAST = "/forecast?latitude=39.05&longitude=-107.98&area=a1";

type Answer = Response | Error | Promise<Response>;

/** One cache, with the parts of the browser's Cache the worker uses. */
class Store {
  entries = new Map<string, Response>();
  path = (request: string | Request) =>
    typeof request === "string" ? request : new URL(request.url).pathname;
  async match(request: string | Request) {
    return this.entries.get(this.path(request))?.clone();
  }
  async put(request: string | Request, response: Response) {
    this.entries.set(this.path(request), response);
  }
  async delete(request: string | Request) {
    return this.entries.delete(this.path(request));
  }
  async keys() {
    return [...this.entries.keys()].map((path) => new Request(`${SITE}${path}`));
  }
}

const page = (account: string, body = "live", headers = {}) =>
  new Response(body, { headers: { "x-medi-account": account, ...headers } });

/** An answer as the browser hands it over: with the address it came from. */
function from(path: string, response: Response, type = "basic") {
  Object.defineProperties(response, {
    url: { value: `${SITE}${path}` },
    type: { value: type },
  });
  return response;
}

function browser() {
  const stores = new Map<string, Store>();
  const handlers = new Map<string, (event: object) => void>();
  const asked: string[] = [];
  const told: unknown[] = [];
  let network: (path: string) => Answer = () => new Error("offline");
  const caches = {
    has: async (name: string) => stores.has(name),
    open: async (name: string) => {
      if (!stores.has(name)) stores.set(name, new Store());
      return stores.get(name)!;
    },
    delete: async (name: string) => stores.delete(name),
    keys: async () => [...stores.keys()],
    match: async (request: string, { cacheName }: { cacheName: string }) =>
      stores.get(cacheName)?.match(request),
  };
  const files: Record<string, string> = { [CSS]: `@font-face{src:url(../media/sofia.woff2)}` };
  const self = {
    location: { origin: SITE },
    clients: {
      matchAll: async () => [{ postMessage: (message: unknown) => told.push(message) }],
      claim: async () => {},
    },
    skipWaiting: async () => {},
    addEventListener: (type: string, handler: (event: object) => void) =>
      handlers.set(type, handler),
  };
  runInNewContext(SCRIPT, {
    self,
    caches,
    URL,
    Request,
    Response,
    Date,
    Intl,
    AbortSignal,
    crypto,
    setTimeout: (...args: Parameters<typeof setTimeout>) => setTimeout(...args),
    fetch: async (request: string | Request) => {
      const { pathname, search } = new URL(
        typeof request === "string" ? request : request.url,
        SITE,
      );
      asked.push(pathname + search);
      if (pathname in files || pathname === FONT) return new Response(files[pathname] ?? "font");
      const answer = await network(pathname + search);
      if (answer instanceof Error) throw answer;
      return answer.url ? answer : from(pathname + search, answer);
    },
  });

  /** Sends the worker an event. `done` is all the work it asked the browser to wait for. */
  const send = (type: string, event: object) => {
    const waits: Promise<unknown>[] = [];
    let response: Promise<Response> | undefined;
    handlers.get(type)!({
      ...event,
      waitUntil: (work: Promise<unknown>) => waits.push(work),
      respondWith: (work: Promise<Response>) => (response = work),
    });
    return { response, done: () => Promise.all(waits) };
  };
  const request = (path: string, init: object) => ({
    request: Object.assign(new Request(`${SITE}${path}`), {}, init) as Request,
  });
  const navigation = (path: string) => {
    const { request: asking } = request(path, {});
    Object.defineProperty(asking, "mode", { value: "navigate" });
    return { request: asking };
  };
  return {
    asked,
    told,
    stores,
    send,
    setNetwork: (next: (path: string) => Answer) => (network = next),
    /** Opens a page, as a link or the app's icon does. */
    open: async (path: string) => {
      const { response } = send("fetch", navigation(path));
      return (await response)!;
    },
    opening: (path: string) => send("fetch", navigation(path)).response!,
    refresh: async (path: string) =>
      send("fetch", { request: new Request(`${SITE}${path}`, { headers: { rsc: "1" } }) }).response,
    message: (data: object, ports: object[] = [], origin = SITE) =>
      send("message", { data, ports, origin }).done(),
    /** The kept pages' keys, without the app's files. */
    kept: () =>
      [...(stores.get("medi-kept-1")?.entries.keys() ?? [])]
        .filter((key) => /^\/kept\/(areas|forecast)/.test(key))
        .sort(),
  };
}

const PART = {
  until: "2026-12-31T00:00:00Z",
  current: '<b data-valid-until="2026-12-31T00:00:00Z">4 High</b>',
  after: "<b>No new avalanche forecast since Tue, Dec 29.</b>",
};
const copy = (facts: object, text: string) => ({
  facts: { loadedAt: LOADED, ...facts },
  html: `<html><body><!--medi-kept-banner--><p>${text}</p><!--medi-kept-part-0--></body></html>`,
  parts: [PART],
  styles: [CSS],
});
const areasPage = (text = "areas copy", facts = {}) => copy(facts, text);
const forecastPage = (area = "a1", facts = {}, text = `${area} copy`) =>
  copy({ area, views: ["overview"], ...POINT, ...facts }, text);

let app: ReturnType<typeof browser>;
const keep = (kept: object | null, { account = "ann", areas = null as string[] | null } = {}) =>
  app.message({ type: "loaded", account, page: kept, areas });

beforeEach(() => {
  vi.useFakeTimers({ now: LOADED + 60 * 60 * 1000 });
  vi.stubEnv("TZ", "America/Denver");
  app = browser();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
});

describe("a page opened with no connection", () => {
  it("GivenAKeptCopy_ThenItShowsUnderABannerWithItsLoadTime", async () => {
    await keep(areasPage());
    await keep(forecastPage());
    for (const [path, text] of [
      ["/areas", "areas copy"],
      ["/", "areas copy"],
      [FORECAST, "a1 copy"],
      ["/forecast", "a1 copy"],
    ]) {
      const response = await app.open(path!);
      expect(response.status).toBe(200);
      const html = await response.text();
      expect(html.replace(/<time [^>]*>/, "")).toContain(
        "No connection. Showing the forecast loaded Tue 6:55 PM</time>.",
      );
      expect(html).toContain(text);
      expect(html).toContain("4 High");
      expect(response.headers.get("cache-control")).toBe("no-store");
      // Only the worker's one script runs, whatever the copy holds.
      const nonce = /<script nonce="([\w-]{36})">/.exec(html)![1];
      expect(response.headers.get("content-security-policy")).toContain(
        `default-src 'none'; script-src 'nonce-${nonce}';`,
      );
    }
  });

  it("GivenItsStylesAndFonts_ThenTheKeptOnesAnswer", async () => {
    await keep(areasPage());
    app.asked.length = 0;
    for (const path of [CSS, FONT]) {
      const { response } = app.send("fetch", { request: new Request(`${SITE}${path}`) });
      expect((await response)!.status).toBe(200);
    }
    expect(app.asked).toEqual([]);
  });

  it("GivenTheForecastsTimeHasPassed_ThenNoDangerAndTheSentenceInItsPlace", async () => {
    await keep(areasPage());
    vi.setSystemTime(Date.parse(PART.until));
    const html = await (await app.open("/areas")).text();
    expect(html).toContain("No new avalanche forecast since Tue, Dec 29.");
    expect(html).not.toContain("4 High");
    expect(html).not.toMatch(/expired/i);
    // A day later, "Today" on the page is another day.
    expect(html).toContain("“Today” on it is Tue, Dec 29.");
  });

  it("GivenAPartInsideAnother_ThenEachGoesAtItsOwnTime", async () => {
    const outer = { ...PART, until: "2027-01-02T00:00:00Z", current: "<!--medi-kept-part-0-->!" };
    const html = "<html><body><!--medi-kept-banner--><!--medi-kept-part-1--></body></html>";
    await keep({ ...areasPage(), html, parts: [PART, outer] });
    vi.setSystemTime(Date.parse("2027-01-01T00:00:00Z"));
    expect(await (await app.open("/areas")).text()).toContain(`${PART.after}!`);
  });

  it("GivenACopySixDaysOld_ThenTheBannerHasTheDate_AndAfterThirtyDaysThereIsNone", async () => {
    await keep(areasPage());
    vi.setSystemTime(LOADED + 7 * 24 * 60 * 60 * 1000);
    expect(await (await app.open("/areas")).text()).toContain("Tue, Dec 29, 6:55 PM");
    vi.setSystemTime(LOADED + 30 * 24 * 60 * 60 * 1000);
    expect((await app.open("/areas")).status).toBe(503);
  });

  it("GivenNoCopy_ThenMedisPageSaysSo", async () => {
    await keep(forecastPage());
    for (const path of [
      "/areas",
      "/notifications",
      "/forecast?latitude=40&longitude=-105",
      `${FORECAST}&view=charts`,
      `${FORECAST}&elevation=8000`,
    ]) {
      const response = await app.open(path);
      expect(response.status).toBe(503);
      expect(await response.text()).toContain("was not loaded on this device before");
    }
  });

  it("GivenSeveralViews_ThenTheOneAsked_AndAnyOneWhenNoneIsNamed", async () => {
    await keep(forecastPage("a1", { views: ["charts", "weather"] }, "charts copy"));
    for (const path of [FORECAST, `${FORECAST}&view=weather`, `${FORECAST}&elevation=9800`]) {
      expect(await (await app.open(path)).text()).toContain("charts copy");
    }
    await keep(forecastPage());
    expect(await (await app.open(FORECAST)).text()).toContain("a1 copy");
    expect(await (await app.open(`${FORECAST}&view=charts`)).text()).toContain("charts copy");
  });

  it("GivenTwoAreasAtOnePoint_ThenTheLinksOwn", async () => {
    await keep(forecastPage("a1"));
    await keep(forecastPage("a2", { loadedAt: LOADED + 1 }));
    expect(await (await app.open(FORECAST)).text()).toContain("a1 copy");
  });
});

describe("a page opened with a connection", () => {
  it("GivenAnAnswerWithin5Seconds_ThenItShowsAndNeverTheCopy", async () => {
    await keep(areasPage());
    app.setNetwork(
      () =>
        new Promise((resolve) => setTimeout(() => resolve(page("ann", "from the network")), 4_900)),
    );
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(4_900);
    expect(await (await opening).text()).toBe("from the network");
    // An answer that says something went wrong is still the network's.
    app.setNetwork(() => new Response("busy", { status: 503 }));
    expect(await (await app.open("/areas")).text()).toBe("busy");
  });

  it("GivenNoAnswerIn5Seconds_ThenTheCopy_ElseItKeepsWaiting", async () => {
    await keep(areasPage());
    app.setNetwork(
      () => new Promise((resolve) => setTimeout(() => resolve(page("ann", "late")), 60_000)),
    );
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(5_000);
    expect(await (await opening).text()).toContain("Slow connection. Showing the forecast loaded");
    const other = app.opening(FORECAST);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(await (await other).text()).toBe("late");
  });

  it("GivenASlowNetworkThatThenFails_AndNoCopy_ThenMedisPage", async () => {
    app.setNetwork(
      () => new Promise((_, reject) => setTimeout(reject, 9_000, new Error("cut off"))),
    );
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(9_000);
    expect((await opening).status).toBe(503);
  });

  it("GivenAnyAnswer_ThenOneRequestAndNothingIsKeptFromIt", async () => {
    app.setNetwork(() => page("ann"));
    await app.open("/areas");
    await app.refresh("/areas?_rsc=1");
    expect(app.asked).toEqual(["/areas", "/areas?_rsc=1"]);
    expect(app.stores.size).toBe(0);
  });

  it("GivenGooglesSignInRoutesOrAnotherMethod_ThenTheWorkerStaysOut", () => {
    for (const path of ["/sign-in/google", "/sign-in/callback?code=1", "/search/places?q=a"]) {
      expect(app.send("fetch", { request: new Request(`${SITE}${path}`) }).response).toBe(
        undefined,
      );
    }
    const post = new Request(`${SITE}/areas`, { method: "POST" });
    expect(app.send("fetch", { request: post }).response).toBe(undefined);
  });
});

describe("whose pages are kept", () => {
  beforeEach(async () => {
    await keep(areasPage());
    await keep(forecastPage());
    expect(app.kept()).toEqual(["/kept/areas", "/kept/forecast/a1/overview"]);
  });

  it("GivenSignOut_ThenAllIsDeleted_AndAPageStillLoadingIsNotKept", async () => {
    const replies: unknown[] = [];
    await app.message({ type: "forget" }, [{ postMessage: (m: unknown) => replies.push(m) }]);
    expect(replies).toEqual(["done"]);
    expect(app.told).toEqual(["medi-kept-pages-gone"]);
    expect([...app.stores.get("medi-kept-1")!.entries.keys()]).toEqual(["/kept/session"]);
    await keep(areasPage());
    expect(app.kept()).toEqual([]);
    expect((await app.open("/areas")).status).toBe(503);
  });

  it("GivenAnAnswerAskedForBeforeSignOut_ThenItDoesntBringTheAccountBack", async () => {
    let answer: (response: Response) => void = () => {};
    app.setNetwork(() => new Promise((resolve) => (answer = resolve)));
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(0);
    await app.message({ type: "forget" });
    answer(page("ann"));
    await opening;
    await keep(areasPage());
    expect(app.kept()).toEqual([]);
  });

  it.each([
    ["no session", "/areas", "none"],
    ["another account", "/areas", "bob"],
    ["a session the API refused", "/sign-in?next=%2Fareas", "ann"],
    ["someone sent to sign-in with a reason", "/sign-in?status=not-invited", "ann"],
    ["a reason, whatever a renewal said", "/sign-in?status=not-invited&next=%2Fareas", "unknown"],
  ])("Given%s_WhenAPageOrItsDataLoads_ThenAllIsDeletedFirst", async (_name, path, account) => {
    app.setNetwork(() => page(account));
    await app.open(path);
    expect(app.kept()).toEqual([]);
    app = browser();
    await keep(areasPage());
    // Refresh, answered with the page it was sent on to.
    app.setNetwork(() => from(path, page(account)));
    await app.refresh("/areas?_rsc=1");
    expect(app.kept()).toEqual([]);
  });

  it("GivenTheSameAccount_OrAnAnswerThatDoesntSay_ThenTheyStay", async () => {
    for (const answer of [
      page("ann"),
      new Response("bad gateway", { status: 502 }),
      from("/areas", new Response(), "opaqueredirect"),
      // Firebase didn't renew the session this time: it may go on.
      page("unknown"),
      from("/sign-in?next=%2Fareas", page("unknown")),
      // It did a moment later, on the way to sign-in.
      from("/sign-in?next=%2Fareas", page("ann", "live", { "x-medi-renewed": "1" })),
    ]) {
      app.setNetwork(() => answer);
      await app.open("/areas");
    }
    app.setNetwork(() => page("ann"));
    await app.open("/sign-in");
    expect(app.kept()).toHaveLength(2);
  });

  it("GivenAnotherAccountSignedIn_ThenOnlyItsOwnPagesAreKept", async () => {
    app.setNetwork(() => page("bob"));
    await app.open("/areas");
    await keep(areasPage("ann's late copy"));
    expect(app.kept()).toEqual([]);
    await keep(areasPage(), { account: "bob" });
    expect(app.kept()).toEqual(["/kept/areas"]);
  });

  it("GivenALateAnswerForAnotherSession_AfterACopyShowed_ThenTheCopyIsToldToGo", async () => {
    app.setNetwork(() => new Promise((resolve) => setTimeout(() => resolve(page("none")), 8_000)));
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(5_000);
    expect(await (await opening).text()).toContain("areas copy");
    await vi.advanceTimersByTimeAsync(3_000);
    expect(app.kept()).toEqual([]);
    expect(app.told).toEqual(["medi-kept-pages-gone"]);
  });

  const redirect = () => from("/areas", new Response(), "opaqueredirect");
  /** What Next.js sends when the API refuses the session after the page's first part has gone out. */
  const inPage = (to: string) => `<main>Loading</main><script>"NEXT_REDIRECT;replace;${to};307;"`;
  /** Opens Areas with its first answer after 8 seconds, and any later one at once. */
  const openLate = async (first: Response, then: () => Response = () => new Response()) => {
    let asked = 0;
    app.setNetwork(() =>
      asked++ ? then() : new Promise((resolve) => setTimeout(() => resolve(first), 8_000)),
    );
    app.asked.length = 0;
    const opening = app.opening("/areas");
    await vi.advanceTimersByTimeAsync(5_000);
    expect(await (await opening).text()).toContain("areas copy");
    await vi.advanceTimersByTimeAsync(3_000);
  };

  it.each([
    ["no session", redirect, () => from("/sign-in?next=%2Fareas", page("none"))],
    ["a session the API refused", redirect, () => from("/sign-in?next=%2Fareas", page("ann"))],
    [
      "a refusal after the page began",
      () => page("ann", inPage("/sign-in?status=not-invited\\u0026next=%2Fareas")),
      undefined,
    ],
    [
      "a redirect, then that",
      redirect,
      () => from("/areas", page("ann", inPage("/sign-in?next=%2Fareas"))),
    ],
  ])("GivenALateAnswerThatLeadsToSignInFor %s_ThenTheCopiesGo", async (_name, first, then) => {
    await openLate(first(), then);
    expect(app.kept()).toEqual([]);
    expect(app.told).toEqual(["medi-kept-pages-gone"]);
  });

  it("GivenALateRedirectThatIsNotToSignIn_OrAFailedRenewal_ThenTheCopiesStay", async () => {
    await openLate(redirect(), () => from("/areas", page("ann")));
    expect(app.asked).toEqual(["/areas", "/areas"]);
    await openLate(redirect(), () => from("/sign-in?next=%2Fareas", page("unknown")));
    // An ordinary late page is not asked for again.
    await openLate(page("ann"));
    expect(app.asked).toEqual(["/areas"]);
    expect(app.kept()).toHaveLength(2);
    expect(app.told).toEqual([]);
  });
});

describe("what stays in the store", () => {
  it("GivenAnAreaWasDeleted_WhenAreasLoads_ThenItsForecastGoes", async () => {
    await keep(forecastPage("a1"));
    await keep(forecastPage("a1", { views: ["charts"] }));
    await keep(forecastPage("a2"));
    await keep(areasPage(), { areas: ["a2"] });
    expect(app.kept()).toEqual(["/kept/areas", "/kept/forecast/a2/overview"]);
    // From a browser tab, which keeps nothing itself.
    await keep(null, { areas: [] });
    expect(app.kept()).toEqual(["/kept/areas"]);
  });

  it("GivenMoreForecastsThanAreasAPersonCanSave_ThenTheOldestGoes", async () => {
    for (let n = 0; n <= AREA_LIMIT; n++) {
      await keep(forecastPage(`a${n}`, { loadedAt: LOADED + n }));
    }
    expect(app.kept()).toHaveLength(AREA_LIMIT);
    expect(app.kept()).not.toContain("/kept/forecast/a0/overview");
  });

  it("GivenStylesThatDontLoad_ThenTheEarlierCopyStays", async () => {
    await keep(areasPage("first"));
    await keep({ ...areasPage("second"), styles: ["/_next/static/missing.css"] });
    expect(app.asked).toContain("/_next/static/missing.css");
    expect(await (await app.open("/areas")).text()).toContain("first");
  });

  it.each([
    "/areas",
    "/areas?a=/_next/static/a.css",
    "/_next/static/../../sign-out.css",
    "/_next/static/chunks/a.js",
    "//evil.example/_next/static/a.css",
    "https://evil.example/_next/static/a.css",
  ])("GivenAStyleThatIsNotABuiltFile (%s)_ThenItIsNotAskedFor_AndNothingIsKept", async (path) => {
    app.setNetwork(() => new Response("answer"));
    await keep({ ...areasPage(), styles: [path] });
    expect(app.asked).toEqual([]);
    expect(app.kept()).toEqual([]);
  });

  it("GivenAMessageFromAnotherSite_ThenItIsLeftAlone", async () => {
    const other = "https://evil.example";
    const message = { type: "loaded", account: "ann", page: areasPage(), areas: null };
    await app.message(message, [], other);
    expect(app.stores.size).toBe(0);
    await keep(areasPage());
    await app.message({ type: "forget" }, [], other);
    expect(app.kept()).toEqual(["/kept/areas"]);
  });

  it("GivenFilesNoPageNeedsAnyMore_ThenTheyGo", async () => {
    await keep(areasPage());
    expect(app.stores.get("medi-kept-1")!.entries.has(CSS)).toBe(true);
    await keep({ ...areasPage(), styles: [] });
    expect(app.stores.get("medi-kept-1")!.entries.has(CSS)).toBe(false);
  });

  it("GivenAnOlderWorkersStore_WhenThisOneStarts_ThenItIsDeleted", async () => {
    app.stores.set("medi-kept-0", new Store());
    app.stores.set("other", new Store());
    await app.send("activate", {}).done();
    expect([...app.stores.keys()]).toEqual(["other"]);
  });

  it("GivenABrowserTabWithNothingKept_ThenNoStoreIsMade", async () => {
    await keep(null, { areas: ["a1"] });
    expect(app.stores.size).toBe(0);
  });
});
