import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";
import { searchFromBrowser } from "./places-client";

const pass = {
  name: "Red Mountain Pass",
  kind: "pass",
  region: "San Juan County, Colorado, United States",
  latitude: 37.8986,
  longitude: -107.7123,
  official: false,
};

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

describe("searchPlaces (GET /places/search, from the web server)", () => {
  const api = (respond: Fetch) => {
    const fetch = vi.fn<Fetch>(respond);
    const log = vi.fn();
    return {
      fetch,
      log,
      client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1", log }),
    };
  };

  it("GivenTheApiAnswers_WhenSearching_ThenSendsTheQueryAndTokenAndReturnsThePlaces", async () => {
    const { client, fetch } = api(() => reply({ places: [pass] }));
    expect(await client.searchPlaces("red mountain")).toEqual({ ok: true, places: [pass] });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/places/search?q=red+mountain");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it("GivenOnlyOfficialPlacesCouldBeRead_WhenSearching_ThenSaysTheMapIsUnavailable", async () => {
    const molas = { ...pass, name: "Molas Pass", official: true };
    const { client } = api(() =>
      reply({ places: [{ ...molas, placeId: "molas-pass-co" }], mapUnavailable: true }),
    );
    const found = { ok: true, places: [molas], mapUnavailable: true };
    expect(await client.searchPlaces("molas")).toEqual(found);
    // The same answer, on from the web server to the browser.
    expect(await searchFromBrowser(() => reply(found), "molas")).toEqual(found);
  });

  it("GivenTheRateLimit_WhenSearching_ThenSaysSo", async () => {
    const { client } = api(() => reply({ code: "rate_limited" }, 429));
    expect(await client.searchPlaces("red")).toEqual({ ok: false, failure: "rate_limited" });
  });

  it.each([
    ["503", () => reply({ code: "search_unavailable" }, 503)],
    ["400", () => reply({ code: "invalid_query" }, 400)],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["not JSON", () => Promise.resolve(new Response("<html>"))],
    ["an odd place", () => reply({ places: [{ ...pass, latitude: "37" }] })],
  ])("GivenTheApiAnswers %s_WhenSearching_ThenTheSearchDidntWork", async (_name, respond) => {
    const { client, log } = api(respond);
    expect(await client.searchPlaces("red")).toEqual({ ok: false, failure: "unavailable" });
    for (const [line] of log.mock.calls) expect(line).not.toContain("red");
  });

  it("GivenTheSessionEnded_WhenSearching_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.searchPlaces("red")).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("searchFromBrowser (GET /search/places, Medi's own route)", () => {
  it("GivenTheRouteAnswers_WhenSearching_ThenAsksOnlyMediAndReturnsThePlaces", async () => {
    const fetch = vi.fn<Fetch>(() => reply({ ok: true, places: [pass] }));
    expect(await searchFromBrowser(fetch, "red mountain")).toEqual({ ok: true, places: [pass] });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("/search/places?q=red+mountain");
    expect(init?.credentials).toBe("same-origin");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenEachFailure_WhenSearching_ThenRateLimitSignedOutAndUnavailableStayApart", async () => {
    const answer = (body: unknown, status = 200) =>
      searchFromBrowser(() => reply(body, status), "red");
    expect(await answer({ ok: false, failure: "rate_limited" })).toEqual({
      ok: false,
      failure: "rate_limited",
    });
    expect(await answer({ ok: false, failure: "signed_out" }, 401)).toEqual({
      ok: false,
      failure: "signed_out",
    });
    for (const odd of [
      answer({ ok: false, failure: "unavailable" }),
      answer({ ok: true, places: [{ ...pass, name: "" }] }),
      answer(null),
      answer({}, 500),
      searchFromBrowser(() => Promise.resolve(new Response("<html>")), "red"),
      searchFromBrowser(() => Promise.reject(new TypeError("offline")), "red"),
    ]) {
      expect(await odd).toEqual({ ok: false, failure: "unavailable" });
    }
  });

  it("GivenTheUserTypedOn_WhenTheSearchIsDropped_ThenItEndsWithoutAnAnswer", async () => {
    const controller = new AbortController();
    controller.abort();
    const fetch = vi.fn<Fetch>((_url, init) =>
      init?.signal?.aborted ? Promise.reject(new DOMException("aborted", "AbortError")) : reply({}),
    );
    expect(await searchFromBrowser(fetch, "red", controller.signal)).toEqual({
      ok: false,
      failure: "unavailable",
    });
  });
});
