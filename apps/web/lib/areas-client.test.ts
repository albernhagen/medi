import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toApiAreas } from "./medi-api-client";

const area = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "Mesa Lake Shore Trail",
  createdAt: "2026-12-26T09:00:00Z",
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

  it.each([
    [400, "invalid_name", "invalid_name"],
    [400, "invalid_point", "invalid_point"],
    [409, "area_limit", "area_limit"],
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
