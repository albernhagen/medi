import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toApiAreas } from "./medi-api-client";

const area = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "Mesa Lake Shore Trail",
  createdAt: "2026-12-26T09:00:00Z",
  // An area the API knows no elevations for yet (MEDI-348).
  elevations: [] as { label: string; feet: number }[],
};

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

const api = (respond: Fetch) => {
  const fetch = vi.fn<Fetch>(respond);
  const log = vi.fn();
  return {
    fetch,
    log,
    client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1", log }),
  };
};
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

describe("listAreas (GET /areas)", () => {
  it("GivenTheApiAnswers_WhenListing_ThenKeepsItsOrderAndSendsTheToken", async () => {
    const second = { ...area, id: "a2", name: "Skyway", placeName: "" };
    const { client, fetch } = api(() => reply({ areas: [area, second] }));
    expect(await client.listAreas()).toEqual({ ok: true, areas: [area, second] });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas");
    expect(init?.method).toBe("GET");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it.each([
    ["503", () => reply({ code: "areas_unavailable" }, 503)],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["not JSON", () => Promise.resolve(new Response("<html>"))],
    ["an odd area", () => reply({ areas: [{ ...area, latitude: "39" }] })],
  ])("GivenTheApiAnswers %s_WhenListing_ThenTheListDidntLoad", async (_name, respond) => {
    expect(await api(respond).client.listAreas()).toEqual({ ok: false });
  });

  it("GivenTheSessionEnded_WhenListing_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.listAreas()).rejects.toBeInstanceOf(SignedOutError);
  });

  it("GivenAnOfficialAndAnOwnPlace_WhenRead_ThenOnlyTheOfficialOneHasAPlaceId (MEDI-842)", () => {
    const official = { ...area, official: true, placeId: "wolf-creek-pass-co" };
    const own = { ...area, official: false, placeId: "" };
    // An API before MEDI-842 sends the id of a place that isn't an official one.
    const older = { ...area, placeId: "Hq2LmX8sVb1YcT9zP3kR" };
    expect(toApiAreas({ areas: [official, own, older] })).toEqual([
      { ...area, placeId: "wolf-creek-pass-co" },
      area,
      area,
    ]);
  });

  it("GivenUntrustedAreas_WhenRead_ThenEveryFieldIsChecked", () => {
    expect(toApiAreas({ areas: [] })).toEqual([]);
    expect(toApiAreas({ areas: [{ ...area, placeName: undefined }] })).toEqual([
      { ...area, placeName: "" },
    ]);
    for (const odd of [
      { ...area, id: "" },
      { ...area, name: "x".repeat(201) },
      { ...area, latitude: 91 },
      { ...area, longitude: -181 },
      { ...area, createdAt: "soon" },
      { ...area, placeName: 3 },
    ]) {
      expect(toApiAreas({ areas: [odd] })).toBeUndefined();
    }
    expect(toApiAreas({ areas: Array.from({ length: 101 }, () => area) })).toBeUndefined();
    expect(toApiAreas([area])).toBeUndefined();
  });
});

describe("createArea (POST /areas)", () => {
  const input = { name: "Mesa Lakes", latitude: 39.11539, longitude: -107.6584 };

  it("GivenANewArea_WhenCreated_ThenPostsItAsJsonAndReturnsTheArea", async () => {
    const { client, fetch } = api(() => reply(area, 201));
    expect(await client.createArea(input)).toEqual({ ok: true, area });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(String(init?.body))).toEqual(input);
    const headers = init?.headers as Record<string, string>;
    expect(headers["content-type"]).toBe("application/json");
    expect(headers.authorization).toBe("Bearer token-1");
  });

  it("GivenASharedPlaceAndElevations_WhenCreated_ThenPostsThemToo", async () => {
    const { client, fetch } = api(() => reply(area, 201));
    const elevations = [
      { label: "Pass", feet: null },
      { label: "Up", feet: 12518 },
    ];
    await client.createArea({ ...input, placeId: "p1", elevations });
    expect(JSON.parse(String(fetch.mock.calls[0]![1]?.body))).toEqual({
      ...input,
      placeId: "p1",
      elevations,
    });
  });

  it.each([
    [400, "invalid_name", "invalid_name"],
    [400, "invalid_point", "invalid_point"],
    [400, "place_not_found", "place_not_found"],
    [400, "too_many_elevations", "invalid_elevation"],
    [400, "invalid_elevation", "invalid_elevation"],
    [400, "invalid_elevation_label", "invalid_elevation"],
    [409, "area_limit", "area_limit"],
    [409, "place_already_saved", "place_already_saved"],
    [422, "not_covered", "not_covered"],
    [400, "invalid_request", "unavailable"],
    [409, "not_covered", "unavailable"],
    [502, undefined, "unavailable"],
    [503, "areas_unavailable", "unavailable"],
  ])("GivenTheApiAnswers %i %s_WhenCreating_ThenTheFailureIs %s", async (status, code, failure) => {
    const { client } = api(() => reply(code ? { code } : {}, status));
    expect(await client.createArea(input)).toEqual({ ok: false, failure });
  });

  it("GivenATimeoutOrAnOddAnswer_WhenCreating_ThenTheApiCouldntBeReached", async () => {
    const timeout = api(() => Promise.reject(new DOMException("timed out", "TimeoutError")));
    expect(await timeout.client.createArea(input)).toEqual({ ok: false, failure: "unavailable" });
    const odd = api(() => reply({ id: 1 }, 201));
    expect(await odd.client.createArea(input)).toEqual({ ok: false, failure: "unavailable" });
  });

  it("GivenNoApiUrl_WhenCreating_ThenCallsNothing", async () => {
    const fetch = vi.fn<Fetch>();
    const client = createMediApiClient({ baseUrl: undefined, fetch });
    expect(await client.createArea(input)).toEqual({ ok: false, failure: "unavailable" });
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheEmailLeftTheInviteList_WhenCreating_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "not_invited" }, 403));
    await expect(client.createArea(input)).rejects.toMatchObject({ reason: "not-invited" });
  });
});

describe("renameArea (PATCH /areas/{id})", () => {
  it("GivenANewName_WhenRenamed_ThenPatchesItAsJsonAndReturnsTheArea", async () => {
    const renamed = { ...area, name: "Skyway" };
    const { client, fetch } = api(() => reply(renamed));
    expect(await client.renameArea("a1", "Skyway")).toEqual({ ok: true, area: renamed });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1");
    expect(init?.method).toBe("PATCH");
    expect(JSON.parse(String(init?.body))).toEqual({ name: "Skyway" });
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it.each([
    [400, "invalid_name", "invalid_name"],
    [404, "not_found", "not_found"],
    [404, undefined, "unavailable"],
    [400, "invalid_request", "unavailable"],
    [502, undefined, "unavailable"],
    [503, "areas_unavailable", "unavailable"],
  ])("GivenTheApiAnswers %i %s_WhenRenaming_ThenTheFailureIs %s", async (status, code, failure) => {
    const { client } = api(() => reply(code ? { code } : {}, status));
    expect(await client.renameArea("a1", "Skyway")).toEqual({ ok: false, failure });
  });

  it("GivenATimeoutOrAnOddAnswer_WhenRenaming_ThenTheApiCouldntBeReached", async () => {
    const timeout = api(() => Promise.reject(new DOMException("timed out", "TimeoutError")));
    expect(await timeout.client.renameArea("a1", "x")).toEqual({
      ok: false,
      failure: "unavailable",
    });
    const odd = api(() => reply({ id: 1 }));
    expect(await odd.client.renameArea("a1", "x")).toEqual({ ok: false, failure: "unavailable" });
  });

  it("GivenAnIdThatChangesThePath_WhenRenamingOrDeleting_ThenCallsNothing", async () => {
    const { client, fetch } = api(() => reply(area));
    for (const id of ["..", "a/b", "", "a?x", "x".repeat(101)]) {
      expect(await client.renameArea(id, "x")).toEqual({ ok: false, failure: "not_found" });
      expect(await client.deleteArea(id)).toEqual({ ok: false, failure: "not_found" });
    }
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheSessionEnded_WhenRenaming_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.renameArea("a1", "x")).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("deleteArea (DELETE /areas/{id})", () => {
  it("GivenA204_WhenDeleted_ThenItWorkedWithNoBodyToRead", async () => {
    const { client, fetch } = api(() => Promise.resolve(new Response(null, { status: 204 })));
    expect(await client.deleteArea("a1")).toEqual({ ok: true });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1");
    expect(init?.method).toBe("DELETE");
  });

  it.each([
    [404, "not_found", "not_found"],
    [404, undefined, "unavailable"],
    [500, undefined, "unavailable"],
    [503, "areas_unavailable", "unavailable"],
  ])("GivenTheApiAnswers %i %s_WhenDeleting_ThenTheFailureIs %s", async (status, code, failure) => {
    const { client } = api(() => reply(code ? { code } : {}, status));
    expect(await client.deleteArea("a1")).toEqual({ ok: false, failure });
  });

  it("GivenATimeout_WhenDeleting_ThenTheApiCouldntBeReached", async () => {
    const { client } = api(() => Promise.reject(new DOMException("timed out", "TimeoutError")));
    expect(await client.deleteArea("a1")).toEqual({ ok: false, failure: "unavailable" });
  });
});

describe("elevations (MEDI-350)", () => {
  const elevations = [
    { label: "Pass", feet: 11018 },
    { label: "Ski line", feet: 12500 },
  ];

  it("GivenAnAreaWithElevations_WhenListed_ThenKeepsThem", async () => {
    const { client } = api(() => reply({ areas: [{ ...area, elevations }] }));
    expect(await client.listAreas()).toEqual({ ok: true, areas: [{ ...area, elevations }] });
  });

  it("GivenADefaultElevation_WhenListed_ThenKeepsItAndDropsAnOddOne", () => {
    const listed = (defaultElevationFeet: unknown) =>
      toApiAreas({ areas: [{ ...area, elevations, defaultElevationFeet }] })?.[0];
    expect(listed(12500)).toEqual({ ...area, elevations, defaultElevationFeet: 12500 });
    for (const odd of [null, "12500"]) expect(listed(odd)).toEqual({ ...area, elevations });
  });

  it("GivenAnOddElevation_WhenListed_ThenTheListIsUnreadable", () => {
    for (const odd of [
      [{ label: "Pass" }],
      [{ label: 1, feet: 2 }],
      [{ label: "x", feet: 30000 }],
      "x",
    ]) {
      expect(toApiAreas({ areas: [{ ...area, elevations: odd }] })).toBeUndefined();
    }
    expect(
      toApiAreas({ areas: [{ ...area, elevations: [...elevations, ...elevations] }] }),
    ).toBeUndefined();
  });

  it("GivenNewElevations_WhenSaved_ThenPutsTheWholeList", async () => {
    const { client, fetch } = api(() => reply({ ...area, elevations }));
    const sent = [
      { label: "Pass", feet: null },
      { label: "Ski line", feet: 12500 },
    ];
    expect(await client.setAreaElevations("a1", sent)).toEqual({
      ok: true,
      area: { ...area, elevations },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1/elevations");
    expect(init?.method).toBe("PUT");
    expect(JSON.parse(String(init?.body))).toEqual({ elevations: sent });
  });

  it.each([
    [400, "invalid_elevation", "invalid_elevation"],
    [400, "too_many_elevations", "too_many_elevations"],
    [400, "invalid_elevation_label", "invalid_elevation_label"],
    [404, "not_found", "not_found"],
    [409, "no_own_elevation", "no_own_elevation"],
    [400, "invalid_name", "unavailable"],
    [503, "areas_unavailable", "unavailable"],
  ])("GivenHttp%sCode%s_WhenSaved_Then%s", async (status, code, failure) => {
    const { client } = api(() => reply({ code }, status));
    expect(await client.setAreaElevations("a1", [])).toEqual({ ok: false, failure });
  });

  it("GivenAnIdThatIsntPlain_WhenSaved_ThenNoCall", async () => {
    const { client, fetch } = api(() => reply({}));
    expect(await client.setAreaElevations("../me", [])).toEqual({
      ok: false,
      failure: "not_found",
    });
    expect(fetch).not.toHaveBeenCalled();
  });
});

describe("setDefaultElevation (PATCH /areas/{id}, MEDI-653)", () => {
  it("GivenAnElevation_WhenSaved_ThenPatchesOnlyTheDefault", async () => {
    const saved = {
      ...area,
      elevations: [
        { label: "Pass", feet: 11018 },
        { label: "Ski line", feet: 12500 },
      ],
      defaultElevationFeet: 12500,
    };
    const { client, fetch } = api(() => reply(saved));
    expect(await client.setDefaultElevation("a1", 12500)).toEqual({ ok: true, area: saved });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1");
    expect(init?.method).toBe("PATCH");
    expect(JSON.parse(String(init?.body))).toEqual({ defaultElevationFeet: 12500 });
  });

  it.each([
    [400, "not_an_area_elevation", "not_an_area_elevation"],
    [400, "invalid_request", "unavailable"],
    [404, "not_found", "not_found"],
    [404, undefined, "unavailable"],
    [409, "no_own_elevation", "unavailable"],
    [503, "areas_unavailable", "unavailable"],
    [200, undefined, "unavailable"],
  ])("GivenHttp%sCode%s_WhenSaved_Then%s", async (status, code, failure) => {
    const { client } = api(() => reply(code ? { code } : {}, status));
    expect(await client.setDefaultElevation("a1", 12500)).toEqual({ ok: false, failure });
  });

  it("GivenATimeoutOrAnIdThatIsntPlain_WhenSaved_ThenNotSaved", async () => {
    const { client, fetch } = api(() =>
      Promise.reject(new DOMException("timed out", "TimeoutError")),
    );
    expect(await client.setDefaultElevation("a1", 12500)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    expect(await client.setDefaultElevation("../me", 12500)).toEqual({
      ok: false,
      failure: "not_found",
    });
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
