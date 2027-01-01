import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toModelNotes } from "./medi-api-client";

const kept = {
  id: "K7Q2M5XN",
  model: "EcmwIfs",
  modelName: "ECMWF",
  date: "2026-12-29",
  text: "secret <b>words</b>",
};
const note = { ...kept, createdAt: "2026-12-29T18:00:00Z" };
const list = {
  notes: [note],
  models: [{ id: "EcmwIfs", name: "ECMWF" }],
  timeZone: "America/Denver",
};
const draft = { model: "EcmwIfs", date: "2026-12-29", text: "secret <b>words</b>" };

function client(body: unknown, status = 200, headers: Record<string, string> = {}) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
    async () =>
      new Response(status === 204 ? null : typeof body === "string" ? body : JSON.stringify(body), {
        status,
        headers,
      }),
  );
  const log = vi.fn<(message: string) => void>();
  const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t", log });
  return { api, fetch, log };
}

describe("the model notes routes", () => {
  it("GivenAnswers_ThenEachCallsItsRouteAndKeepsWhatThePageShows", async () => {
    const read = client(list);
    expect(await read.api.getModelNotes("a1")).toEqual({
      ok: true,
      notes: { ...list, notes: [kept] },
    });
    expect(read.fetch.mock.calls[0]![0]).toBe("http://api:8080/areas/a1/model-notes");

    const add = client(note, 201);
    expect(await add.api.addModelNote("a1", draft)).toEqual({ ok: true, note: kept });
    const [url, init] = add.fetch.mock.calls[0]!;
    expect([init!.method, url]).toEqual(["POST", "http://api:8080/areas/a1/model-notes"]);
    expect(JSON.parse(String(init!.body))).toEqual(draft);

    const remove = client(null, 204);
    expect(await remove.api.deleteModelNote("a1", "K7Q2M5XN")).toEqual({ ok: true });
    const [path, sent] = remove.fetch.mock.calls[0]!;
    expect([sent!.method, path]).toEqual([
      "DELETE",
      "http://api:8080/areas/a1/model-notes/K7Q2M5XN",
    ]);
  });

  it.each(["invalid_text", "invalid_model", "invalid_date", "future_date", "note_limit"])(
    "GivenTheApiRefusesANoteWith_%s_ThenThatReason",
    async (code) => {
      const { api } = client({ code }, code === "note_limit" ? 409 : 400);
      expect(await api.addModelNote("a1", draft)).toEqual({ ok: false, failure: code });
    },
  );

  it("GivenAMissingArea_ThenNotFound_AndAnOddIdMakesNoCall", async () => {
    const { api, fetch } = client({ code: "not_found" }, 404);
    const gone = { ok: false, failure: "not_found" };
    expect(await api.addModelNote("a1", draft)).toEqual(gone);
    expect(await api.deleteModelNote("a1", "n1")).toEqual(gone);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(await api.addModelNote("../me", draft)).toEqual(gone);
    expect(await api.deleteModelNote("a1", "../../a2")).toEqual(gone);
    expect(await api.getModelNotes("a/b")).toEqual({ ok: false });
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("GivenAFailureOrAnOddBody_ThenUnavailable_AndNoLogHoldsTheText", async () => {
    for (const [body, status] of [
      [{ code: "notes_unavailable" }, 503],
      ["secret", 200],
      [{ notes: [{ ...note, date: "2026-02-30" }] }, 200],
    ] as const) {
      const { api, log } = client(body, status);
      expect(await api.getModelNotes("a1")).toEqual({ ok: false });
      expect(await api.addModelNote("a1", draft)).toEqual({ ok: false, failure: "unavailable" });
      expect(log).toHaveBeenCalledTimes(2);
      expect(log.mock.calls.flat().join()).not.toContain("secret");
    }
  });

  it("GivenTheRateLimitOrARefusedSession_ThenEachIsSaidAsSuch", async () => {
    const limited = client({ code: "rate_limited" }, 429, { "retry-after": "40" }).api;
    const answer = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };
    expect(await limited.getModelNotes("a1")).toEqual(answer);
    expect(await limited.addModelNote("a1", draft)).toEqual(answer);
    expect(await limited.deleteModelNote("a1", "n1")).toEqual(answer);
    const out = client({ code: "unauthenticated" }, 401).api;
    await expect(out.getModelNotes("a1")).rejects.toThrow(SignedOutError);
  });
});

describe("toModelNotes", () => {
  it.each([
    ["no time zone", { ...list, timeZone: undefined }],
    ["no list", { ...list, notes: undefined }],
    ["more than 100 notes", { ...list, notes: Array(101).fill(note) }],
    ["a text that isn't one", { ...list, notes: [{ ...note, text: 1 }] }],
    [
      "a text longer than the API allows",
      { ...list, notes: [{ ...note, text: "a".repeat(1001) }] },
    ],
    ["an odd id", { ...list, notes: [{ ...note, id: "../x" }] }],
    ["a model with no name", { ...list, models: [{ id: "EcmwIfs" }] }],
  ])("Given_%s_ThenTheAnswerIsUnreadable", (_name, body) => {
    expect(toModelNotes(body)).toBeUndefined();
  });
});
