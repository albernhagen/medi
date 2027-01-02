import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NO_FILTERS, queryParams } from "../app/areas/avalanche-layer";
import {
  avalanche,
  fieldReport,
  fieldReports,
  groupedBody,
  mapBody,
  MAP_SOURCES,
} from "../app/areas/avalanche-sample";
import { GET } from "../app/areas/avalanches/route";
import { avalanchesFromBrowser } from "./avalanche-map-client";
import {
  AVALANCHE_MAP_MAX,
  AVALANCHE_MAP_MAX_GROUPS,
  createMediApiClient,
  SignedOutError,
  toAvalancheMap,
} from "./medi-api-client";

const query = {
  ...{ west: -109.1, south: 36.9, east: -102, north: 41.1 },
  ...{ from: "2026-12-01", to: "2026-12-31" },
  ...NO_FILTERS,
  trigger: "person",
};
const SENT =
  "west=-109.1&south=36.9&east=-102&north=41.1&from=2026-12-01&to=2026-12-31&trigger=person";
type Call = (url: string, init?: RequestInit) => Promise<Response>;
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const limited = () => json({ code: "rate_limited" }, 429, { "retry-after": "40" });
const LIMITED = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };

describe("getAvalancheMap", () => {
  const client = (respond: Call, log = vi.fn()) => {
    const fetch = vi.fn<Call>(respond);
    return {
      fetch,
      log,
      api: createMediApiClient({ baseUrl: "http://api", fetch, token: "t", log }),
    };
  };

  it("GivenTheApiAnswers_ThenAsksForTheBoxDaysAndFilters_AndKeepsTheTextAsItIs", async () => {
    const text = "<img src=x onerror=alert(1)>\nTwo of us";
    const { fetch, api } = client(() => json(mapBody([avalanche({ text })])));
    const result = await api.getAvalancheMap(query);
    expect(fetch.mock.calls[0]![0]).toBe(`http://api/avalanche/map?${SENT}`);
    expect(result).toEqual({
      ok: true,
      map: {
        grouped: false,
        avalanches: [avalanche({ text })],
        groups: [],
        summary: {
          avalanches: 1,
          rose: [{ aspect: "N", elevation: "nearTreeline", count: 1 }],
          months: [{ month: 12, count: 1 }],
        },
        sources: MAP_SOURCES,
      },
    });
  });

  it("GivenAFailure_ThenSaysWhich", async () => {
    expect(await client(limited).api.getAvalancheMap(query)).toEqual(LIMITED);
    for (const answer of [
      () => json({ code: "store_unavailable" }, 503),
      () => json({ error: "the box is too large" }, 400),
      () => json({ grouped: "odd" }),
      () => Promise.reject(new DOMException("t", "TimeoutError")),
    ]) {
      expect(await client(answer).api.getAvalancheMap(query)).toEqual({ ok: false });
    }
    const refused = client(() => json({ code: "unauthenticated" }, 401)).api;
    await expect(refused.getAvalancheMap(query)).rejects.toBeInstanceOf(SignedOutError);
  });

  it("GivenTheCallerDropsTheRequest_ThenTheCallStopsAndNoFailureIsLogged", async () => {
    const stop = new AbortController();
    const { api, log } = client(
      (_url, init) =>
        new Promise((_resolve, reject) =>
          init!.signal!.addEventListener("abort", () =>
            reject(new DOMException("a", "AbortError")),
          ),
        ),
    );
    const asked = api.getAvalancheMap(query, stop.signal);
    stop.abort();
    expect(await asked).toEqual({ ok: false });
    expect(log).not.toHaveBeenCalled();
  });
});

describe("toAvalancheMap", () => {
  it("GivenAGroupedAnswer_ThenItsGroupsAndCounts", () => {
    const map = toAvalancheMap(groupedBody())!;
    expect(map.groups[0]).toEqual({ latitude: 39.1, longitude: -106.3, count: 1204 });
    expect(map.summary.avalanches).toBe(1236);
  });

  it("GivenOddAvalanches_ThenOnlyThoseAreLeftOut", () => {
    const map = toAvalancheMap(
      mapBody([
        avalanche(),
        avalanche({ id: "r2.1", url: "javascript:alert(1)" }),
        avalanche({ id: "r3.1", latitude: 91 }),
        avalanche({ id: "r4.1", date: "yesterday" }),
        avalanche({ id: "r5.1", size: 9 }),
        avalanche({ id: "r6.1", text: "x".repeat(1_004) }),
      ]),
    )!;
    expect(map.avalanches.map((a) => a.id)).toEqual(["r1.1"]);
  });

  it.each([
    ["not an object", "x"],
    [
      "too many avalanches",
      mapBody(Array.from({ length: AVALANCHE_MAP_MAX + 1 }, () => avalanche())),
    ],
    [
      "too many groups",
      {
        ...groupedBody(),
        groups: Array(AVALANCHE_MAP_MAX_GROUPS + 1).fill(groupedBody().groups[0]),
      },
    ],
    ["a group with no point", { ...groupedBody(), groups: [{ count: 2 }] }],
    [
      "a 13th month",
      { ...mapBody(), summary: { ...mapBody().summary, months: [{ month: 13, count: 1 }] } },
    ],
    [
      "a source with no https link",
      mapBody([], { sources: [{ ...MAP_SOURCES[0], url: "http://x" }] }),
    ],
  ])("Given_%s_ThenUndefined", (_name, body) => {
    expect(toAvalancheMap(body)).toBeUndefined();
  });
});

describe("the field reports of an answer (MEDI-813)", () => {
  const withReports = (change: object) =>
    toAvalancheMap(mapBody([], { fieldReports: { ...fieldReports(), ...change } }));

  it("GivenReports_ThenTheyAreKeptWithTheirTextAsItIs_AndOneOnItsAvalanche", () => {
    const text = "<img src=x onerror=alert(1)>";
    const own = fieldReport({ id: "r1", text, approximateLocation: true, cracking: true });
    const map = toAvalancheMap(
      mapBody([avalanche({ fieldReport: own })], { fieldReports: fieldReports() }),
    )!;
    expect(map.fieldReports).toEqual(fieldReports());
    expect(map.avalanches[0]!.fieldReport).toEqual(own);
    expect(toAvalancheMap(mapBody())).not.toHaveProperty("fieldReports");
  });

  it("GivenOddReports_ThenOnlyThoseAreLeftOut_AndAnOddOneNeverTakesItsAvalancheAway", () => {
    const odd = [
      fieldReport({ id: "a", url: "javascript:alert(1)" }),
      fieldReport({ id: "b", latitude: 91 }),
      fieldReport({ id: "c", date: "yesterday" }),
      fieldReport({ id: "d", text: "x".repeat(504) }),
    ];
    expect(withReports({ reports: [...odd, fieldReport()] })!.fieldReports!.reports).toEqual([
      fieldReport(),
    ]);
    const map = toAvalancheMap(mapBody([avalanche({ fieldReport: odd[0]! })]))!;
    expect(map.avalanches).toEqual([avalanche()]);
  });

  it("GivenGroups_ThenTheirSigns_AndAnOddEnvelopeMakesTheWholeAnswerUndefined", () => {
    const group = { latitude: 39.1, longitude: -106.3, count: 700, unstable: 12 };
    const grouped = { grouped: true, count: 700, reports: [], groups: [group] };
    expect(withReports(grouped)!.fieldReports).toEqual(grouped);
    for (const change of [
      { groups: [{ ...group, unstable: "12" }] },
      { count: -1 },
      { grouped: "no" },
      { reports: Array(AVALANCHE_MAP_MAX + 1).fill(fieldReport()) },
    ]) {
      expect(withReports(change)).toBeUndefined();
    }
  });
});

describe("GET /areas/avalanches", () => {
  const ask = (search: string, token: string | null = "t") =>
    GET(
      new NextRequest(`http://medi/areas/avalanches?${search}`, {
        headers: token ? { cookie: `medi_session=${token}` } : {},
      }),
    );
  const api = vi.fn<Call>();
  beforeEach(() => {
    vi.stubEnv("MEDI_API_URL", "http://api");
    vi.spyOn(console, "error").mockImplementation(() => {});
    api.mockReset().mockImplementation(() => json(mapBody()));
    vi.stubGlobal("fetch", api);
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("GivenASessionAndAQuery_ThenOneApiRequestWithTheToken_AndNoCacheMayKeepIt", async () => {
    const response = await ask(SENT);
    expect(response.status).toBe(200);
    expect(response.headers.get("cache-control")).toBe("private, no-store");
    expect(await response.json()).toMatchObject({ ok: true, map: { summary: { avalanches: 1 } } });
    expect(api).toHaveBeenCalledTimes(1);
    const [url, init] = api.mock.calls[0]!;
    expect(url).toBe(`http://api/avalanche/map?${SENT}`);
    expect(init!.headers).toMatchObject({ authorization: "Bearer t" });
  });

  it("GivenFieldReportsAreAskedFor_ThenSoIsTheApi_AndElseNot (MEDI-813)", async () => {
    await ask(SENT);
    expect(api.mock.calls[0]![0]).not.toContain("include");
    for (const include of ["reports", "onlyReports"]) {
      api.mockClear();
      await ask(`${SENT}&include=${include}`);
      expect(api.mock.calls[0]![0]).toBe(`http://api/avalanche/map?${SENT}&include=${include}`);
    }
  });

  it("GivenNoSessionOrAnOddQuery_ThenTheApiIsNotAsked", async () => {
    expect((await ask(`${SENT}&include=photos`)).status).toBe(400);
    expect((await ask(SENT, null)).status).toBe(401);
    expect((await ask(`${SENT}&size=99`)).status).toBe(400);
    expect((await ask("")).status).toBe(400);
    expect(api).not.toHaveBeenCalled();
  });

  it("GivenARefusedSessionOrTheLimit_ThenTheBrowserHearsWhich", async () => {
    api.mockImplementation(() => json({ code: "unauthenticated" }, 401));
    expect((await ask(SENT)).status).toBe(401);
    api.mockImplementation(limited);
    expect(await (await ask(SENT)).json()).toEqual(LIMITED);
  });
});

describe("avalanchesFromBrowser", () => {
  const ask = (respond: Call) => {
    const fetch = vi.fn<Call>(respond);
    const search = queryParams(query).toString();
    return { fetch, result: avalanchesFromBrowser(fetch, search, new AbortController().signal) };
  };

  it("GivenMedisRouteAnswers_ThenTheAnswerOrWhyNot", async () => {
    const map = toAvalancheMap(mapBody());
    const { fetch, result } = ask(() => json({ ok: true, map }));
    expect(await result).toEqual({ ok: true, map });
    expect(fetch.mock.calls[0]![0]).toBe(`/areas/avalanches?${SENT}`);
    expect(await ask(() => json(LIMITED)).result).toEqual(LIMITED);
    expect(await ask(() => json({ ok: false }, 401)).result).toBe("signed_out");
    const toSignIn = Object.defineProperty(new Response("<html>"), "redirected", { value: true });
    expect(await ask(() => Promise.resolve(toSignIn)).result).toBe("signed_out");
    for (const odd of [
      () => json({ ok: false }),
      () => json({ ok: false }, 400),
      () => json({ ok: true }),
      () => json(null),
      () => Promise.resolve(new Response("<html>")),
      () => Promise.reject(new Error("offline")),
    ]) {
      expect(await ask(odd).result).toEqual({ ok: false });
    }
  });
});
