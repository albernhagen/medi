// The renewal rule, and proxy.ts applying it to a request and its response (MEDI-581, ADR-0223).
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { GET as searchPlaces } from "../app/search/places/route";
import { proxy } from "../proxy";
import {
  MAX_RENEWALS_PER_MINUTE,
  renewalBudget,
  renewedSession,
  type RenewalAnswer,
} from "./session-renewal";

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

const NOW = 1_800_000_000;
const REFRESH = "refresh-token-value";

/** An ID token that ends `inSeconds` from NOW; `name` tells two of them apart. */
function idToken(inSeconds: number, name = "t"): string {
  const part = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");
  return `${part({ alg: "RS256" })}.${part({ exp: NOW + inSeconds, name })}.sig`;
}

describe("renewedSession", () => {
  const renewed: RenewalAnswer = {
    kind: "renewed",
    tokens: { idToken: idToken(3600), refreshToken: "refresh-2" },
  };
  const run = async (
    session: string | undefined,
    refresh = REFRESH,
    answer: RenewalAnswer = renewed,
    mayRenew = () => true,
  ) => {
    const renew = vi.fn(async () => answer);
    const result = await renewedSession({ session, refresh }, { renew, mayRenew, nowSeconds: NOW });
    return { result, calls: renew.mock.calls.length };
  };

  it("GivenNoSessionOrOneAboutToEnd_WhenChecked_ThenRenewsItOnce", async () => {
    const session = { token: idToken(3600), maxAge: 3600, refreshToken: "refresh-2" };
    for (const old of [undefined, "", "garbage", idToken(-60), idToken(300)]) {
      expect(await run(old)).toEqual({ result: session, calls: 1 });
    }
  });

  it("GivenTimeLeftOrNoUsableRefreshToken_WhenChecked_ThenAsksNothing", async () => {
    expect(await run(idToken(301))).toEqual({ result: undefined, calls: 0 });
    expect(await run(undefined, "")).toEqual({ result: undefined, calls: 0 });
    expect(await run(undefined, "r".repeat(3000))).toEqual({ result: undefined, calls: 0 });
  });

  it("GivenARefusalOrAFailure_WhenChecked_ThenOnlyTheRefusalClearsTheSession", async () => {
    expect((await run(undefined, REFRESH, { kind: "refused" })).result).toBeNull();
    expect((await run(undefined, REFRESH, { kind: "unavailable" })).result).toBeUndefined();
    const ended: RenewalAnswer = {
      kind: "renewed",
      tokens: { idToken: idToken(-1), refreshToken: REFRESH },
    };
    expect((await run(undefined, REFRESH, ended)).result).toBeUndefined();
  });

  it("GivenNoCallsLeftThisMinute_WhenChecked_ThenAsksNothingAndKeepsTheCookies", async () => {
    const result = await run(undefined, REFRESH, renewed, () => false);
    expect(result).toEqual({ result: undefined, calls: 0 });
  });
});

describe("renewalBudget", () => {
  it("GivenAMinuteWithNoCallsLeft_WhenAsked_ThenSaysNoUntilTheNextMinuteAndLogsOnce", () => {
    const log = vi.fn();
    const mayRenew = renewalBudget(log);
    const minute = Math.floor(NOW / 60) * 60;
    const answers = Array.from({ length: MAX_RENEWALS_PER_MINUTE + 5 }, () => mayRenew(minute));
    expect(answers.filter(Boolean)).toHaveLength(MAX_RENEWALS_PER_MINUTE);
    expect(mayRenew(minute + 59)).toBe(false);
    expect(log).toHaveBeenCalledOnce();
    expect(mayRenew(minute + 60)).toBe(true);
  });
});

describe("proxy with a refresh cookie", () => {
  const ORIGIN = "https://medi.example";
  const FRESH = idToken(3600, "fresh");
  const refused = () => Response.json({ error: { message: "TOKEN_EXPIRED" } }, { status: 400 });
  const renews = () => Response.json({ id_token: FRESH, refresh_token: REFRESH });

  let logs: string[];

  beforeEach(() => {
    vi.useFakeTimers({ now: NOW * 1000, toFake: ["Date"] });
    logs = [];
    vi.spyOn(console, "error").mockImplementation((line: string) => void logs.push(line));
    vi.stubEnv("MEDI_PUBLIC_URL", ORIGIN);
    vi.stubEnv("MEDI_GOOGLE_CLIENTID", "client");
    vi.stubEnv("MEDI_GOOGLE_CLIENTSECRET", "secret");
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "web-key");
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.stubEnv("MEDI_API_AUDIENCE", "");
    vi.stubEnv("MEDI_APP_ENVIRONMENT", "");
    vi.stubEnv("FIREBASE_AUTH_EMULATOR_HOST", "");
  });

  afterEach(() => {
    for (const line of logs) expect(line).not.toMatch(/refresh-token-value|web-key|\.sig/);
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  /** Sends a request through the proxy; `google` answers the token endpoint. */
  async function send(
    path: string,
    google: () => Response | Promise<Response>,
    init: { session?: string; headers?: Record<string, string>; method?: string } = {},
  ) {
    const fetch = vi.fn<Fetch>(async () => google());
    vi.stubGlobal("fetch", fetch);
    const session = init.session ? `medi_session=${init.session}; ` : "";
    const response = await proxy(
      new NextRequest(`${ORIGIN}${path}`, {
        method: init.method ?? "GET",
        headers: { ...init.headers, cookie: `${session}medi_refresh=${REFRESH}` },
      }),
    );
    const cookies = response.headers.getSetCookie();
    return {
      response,
      location: response.headers.get("location"),
      session: cookies.find((c) => c.startsWith("medi_session=")),
      refresh: cookies.find((c) => c.startsWith("medi_refresh=")),
      /** The cookie header the page or action behind the proxy gets, when the proxy changed it. */
      forwarded: response.headers.get("x-middleware-request-cookie"),
      calls: fetch.mock.calls.map(([url]) => url),
    };
  }

  const TOKEN_URL = "https://securetoken.googleapis.com/v1/token?key=web-key";

  it("GivenTheSessionEnded_WhenAPageIsOpened_ThenThePageRunsWithANewSession", async () => {
    const r = await send("/areas", renews);
    expect(r.location).toBeNull();
    expect(r.calls).toEqual([TOKEN_URL]);
    expect(r.forwarded).toContain(`medi_session=${FRESH}`);
    expect(r.session).toMatch(/; Path=\/; .*Max-Age=3600; Secure; HttpOnly; SameSite=lax/i);
    expect(r.refresh).toMatch(
      /^medi_refresh=refresh-token-value; Path=\/; .*Max-Age=2595600; Secure; HttpOnly; SameSite=lax/i,
    );
  });

  it("GivenTheSessionEnded_WhenAServerActionIsSent_ThenTheActionRunsWithANewSession", async () => {
    const action = { method: "POST", headers: { "next-action": "abc" } };
    const r = await send("/areas", renews, action);
    expect(r.location).toBeNull();
    expect(r.forwarded).toContain(`medi_session=${FRESH}`);
    expect(r.session).toContain(FRESH);
    expect(r.refresh).toContain(REFRESH);
  });

  it("GivenTheSessionIsAboutToEnd_WhenAServerActionIsSent_ThenNextJsIsntToldToRenderThePageAgain (MEDI-665)", async () => {
    // With this header Next.js adds the page to the action's answer, and the open add-place sheet goes.
    const marker = "x-middleware-set-cookie";
    const action = { method: "POST", headers: { "next-action": "abc" }, session: idToken(120) };
    for (const google of [renews, refused]) {
      expect((await send("/forecast", google, action)).response.headers.has(marker)).toBe(false);
    }
    // A page load keeps it. If Next.js renames the header, this line fails.
    expect((await send("/areas", renews)).response.headers.has(marker)).toBe(true);
  });

  it("GivenTimeLeft_WhenAPageIsOpened_ThenNothingIsRenewed", async () => {
    const r = await send("/areas", renews, { session: idToken(1800) });
    expect([r.location, r.session, r.refresh, r.calls]).toEqual([null, undefined, undefined, []]);
  });

  it("GivenGoogleRefusesTheToken_WhenAPageIsOpened_ThenClearsBothCookiesAndKeepsThePageToComeBackTo", async () => {
    const path = "/forecast?latitude=39.1&longitude=-107.6";
    for (const session of [undefined, idToken(60)]) {
      const r = await send(path, refused, session ? { session } : {});
      expect(r.location).toBe(`${ORIGIN}/sign-in?next=${encodeURIComponent(path)}`);
      expect(r.session).toMatch(/^medi_session=; .*Max-Age=0/);
      expect(r.refresh).toMatch(/^medi_refresh=; .*Max-Age=0/);
    }
  });

  it("GivenGoogleRefusesTheToken_WhenAServerActionIsSent_ThenTheActionSeesNoSession", async () => {
    const r = await send("/areas", refused, {
      method: "POST",
      headers: { "next-action": "abc" },
      session: idToken(60),
    });
    expect(r.location).toBeNull();
    expect(r.forwarded).not.toMatch(/medi_session|medi_refresh/);
    expect(r.refresh).toMatch(/^medi_refresh=; .*Max-Age=0/);
  });

  it("GivenGoogleIsDown_WhenAPageIsOpened_ThenKeepsTheCookiesAndNeverLoops", async () => {
    const down = () => Promise.reject(new DOMException("slow", "TimeoutError"));
    const ended = await send("/areas", down);
    expect(ended.location).toBe(`${ORIGIN}/sign-in?next=%2Fareas`);
    expect([ended.session, ended.refresh]).toEqual([undefined, undefined]);
    expect(ended.calls).toHaveLength(1);
    // The sign-in page tries once more and then shows itself.
    const signIn = await send("/sign-in?next=%2Fareas", down);
    expect(signIn.location).toBeNull();
    expect(signIn.calls).toHaveLength(1);
    // A session with minutes left goes on.
    expect((await send("/areas", down, { session: idToken(60) })).location).toBeNull();
  });

  it("GivenAFloodOfMadeUpCookies_WhenSent_ThenGoogleGetsAtMostTheCapAndRealCookiesStay", async () => {
    vi.setSystemTime((NOW + 600) * 1000); // A minute no other test here uses.
    let calls = 0;
    const count = (answer: () => Response) => () => {
      calls += 1;
      return answer();
    };
    const flood = Array.from({ length: MAX_RENEWALS_PER_MINUTE + 50 }, () =>
      send("/areas", count(refused)),
    );
    await Promise.all(flood);
    expect(calls).toBe(MAX_RENEWALS_PER_MINUTE);
    // A real person in that minute keeps both cookies, and a session with minutes left goes on.
    const real = await send("/areas", count(renews), { session: idToken(660) });
    expect([real.location, real.session, real.refresh]).toEqual([null, undefined, undefined]);
    expect(calls).toBe(MAX_RENEWALS_PER_MINUTE);
    vi.setSystemTime((NOW + 660) * 1000);
    expect((await send("/areas", count(renews))).session).toContain(FRESH);
  });

  it("GivenSeveralRequestsAtOnce_WhenTheSessionEnded_ThenEachRenewsAndNoneSignsOut", async () => {
    const all = await Promise.all(
      ["/areas", "/search/places?q=ab", "/"].map((p) => send(p, renews)),
    );
    for (const r of all) {
      expect(r.location).toBeNull();
      expect(r.session).toContain(FRESH);
      expect(r.refresh).toContain(REFRESH);
    }
  });

  it("GivenARequestThatSetsTheSessionItself_WhenSent_ThenItIsNotRenewed", async () => {
    // A renewal here would put back the cookies that sign out is clearing.
    const signOut = await send("/sign-in", renews, { method: "POST" });
    const callback = await send("/sign-in/callback?code=x", renews);
    for (const r of [signOut, callback]) expect([r.calls, r.refresh]).toEqual([[], undefined]);
  });

  it("GivenTheLocalEmulator_WhenAPageIsOpened_ThenRenewsThereWithoutSecure", async () => {
    vi.stubEnv("MEDI_APP_ENVIRONMENT", "local");
    vi.stubEnv("FIREBASE_AUTH_EMULATOR_HOST", "localhost:9099");
    const r = await send("/areas", renews);
    expect(r.calls).toEqual([
      "http://localhost:9099/securetoken.googleapis.com/v1/token?key=demo-medi-key",
    ]);
    expect(r.refresh).toMatch(/HttpOnly/i);
    expect(r.refresh).not.toMatch(/Secure/i);
  });

  it("GivenNoSignInSettings_WhenAPageIsOpened_ThenGoesToSignInWithoutACall", async () => {
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "");
    const r = await send("/areas", renews);
    expect([r.location, r.calls]).toEqual([`${ORIGIN}/sign-in?next=%2Fareas`, []]);
  });

  it("GivenTheEmailLeftTheInviteList_WhenTheSessionRenews_ThenTheApiStillRefusesTheRequest", async () => {
    const { forwarded } = await send("/search/places?q=red", renews);
    const api = vi.fn<Fetch>(async () => Response.json({ code: "not_invited" }, { status: 403 }));
    vi.stubGlobal("fetch", api);
    const response = await searchPlaces(
      new NextRequest(`${ORIGIN}/search/places?q=red`, { headers: { cookie: forwarded! } }),
    );
    expect(response.status).toBe(401);
    expect(await response.text()).not.toContain(REFRESH);
    // The API got the renewed ID token, and never the refresh token.
    const sent = JSON.stringify(api.mock.calls);
    expect(sent).toContain(`Bearer ${FRESH}`);
    expect(sent).not.toContain(REFRESH);
  });
});

describe("the refresh cookie's readers", () => {
  it("GivenTheWebAppsCode_WhenSearched_ThenOnlyTheProxyReadsTheRefreshCookie", () => {
    const root = join(import.meta.dirname, "..");
    const files = ["app", "components", "lib"].flatMap((dir) =>
      readdirSync(join(root, dir), { recursive: true, encoding: "utf8" }).map((f) => join(dir, f)),
    );
    const readers = [...files, "proxy.ts"].filter(
      (file) =>
        /\.tsx?$/.test(file) &&
        !file.includes(".test.") &&
        /REFRESH_COOKIE\b|medi_refresh/.test(readFileSync(join(root, file), "utf8")),
    );
    expect(readers.sort()).toEqual([join("lib", "session-renewal.ts"), "proxy.ts"]);
  });
});
