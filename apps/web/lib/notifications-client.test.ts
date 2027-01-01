import { describe, expect, it, vi } from "vitest";
import type { AlertChoices } from "../app/notifications/alerts";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

// The alert choices routes (MEDI-585), as docs/features/alert-choices.md has them.

const choices: AlertChoices = {
  daily: { email: true, phone: false },
  danger: { email: false, phone: true, level: 4 },
  avalancheWarning: { email: false, phone: true },
  newForecast: { email: false, phone: false },
  snow: { email: false, phone: false, inches: 6 },
  weatherWarning: { email: false, phone: false },
  newVideo: { email: true, phone: false },
  forecastAfterEmail: { email: true, phone: false },
};
const entry = { areaId: "a1", choices };

const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const api = (respond: () => Promise<Response>) => {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(respond);
  const client = createMediApiClient({
    baseUrl: "http://api:8080",
    fetch,
    token: "token-1",
    log: vi.fn(),
  });
  return { fetch, client };
};
/** The one request made: its method, address and body. */
const sent = ({ fetch }: ReturnType<typeof api>) => {
  expect(fetch).toHaveBeenCalledTimes(1);
  const [url, init] = fetch.mock.calls[0]!;
  expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  return [init?.method, url, init?.body === undefined ? null : JSON.parse(String(init.body))];
};
const limited = () => reply({ code: "rate_limited" }, 429, { "Retry-After": "40" });
const failures = [
  ["503", () => reply({ code: "areas_unavailable" }, 503)],
  ["400", () => reply({ code: "invalid_alert_type" }, 400)],
  ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ["not JSON", () => Promise.resolve(new Response("<html>"))],
] as const;
const oddLists = [
  ["no list", () => reply({})],
  ["an odd area id", () => reply({ areas: [{ ...entry, areaId: "../x" }] })],
  ["an area with an alert missing", () => reply({ areas: [{ areaId: "a1", choices: {} }] })],
] as const;

describe("getAlertChoices (GET /areas/alert-choices)", () => {
  it("GivenTheApiAnswers_ThenKeepsEachAreasChoicesByItsId", async () => {
    const call = api(() => reply({ areas: [entry, { ...entry, areaId: "a2" }] }));
    expect(await call.client.getAlertChoices()).toEqual({
      ok: true,
      choices: new Map([
        ["a1", choices],
        ["a2", choices],
      ]),
    });
    expect(sent(call)).toEqual(["GET", "http://api:8080/areas/alert-choices", null]);
  });

  it.each([...failures, ...oddLists])("Given %s_ThenTheyDidntLoad", async (_name, respond) => {
    expect(await api(respond).client.getAlertChoices()).toEqual({ ok: false });
  });

  it("GivenTheRateLimit_ThenSaysHowLongToWait", async () => {
    expect(await api(limited).client.getAlertChoices()).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenTheSessionEnded_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.getAlertChoices()).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("setAlertChoices (PUT /areas/{id}/alert-choices)", () => {
  it("GivenChoices_ThenSendsAllOfThemAndAnswersWithWhatIsSaved", async () => {
    const call = api(() => reply(entry));
    expect(await call.client.setAlertChoices("a1", choices)).toEqual({ ok: true, choices });
    expect(sent(call)).toEqual(["PUT", "http://api:8080/areas/a1/alert-choices", { choices }]);
  });

  it.each([...failures, ["an odd answer", () => reply({ areaId: "a1" })] as const])(
    "Given %s_ThenUnavailable",
    async (_name, respond) => {
      expect(await api(respond).client.setAlertChoices("a1", choices)).toEqual({
        ok: false,
        failure: "unavailable",
      });
    },
  );

  it("GivenTheAreaIsGoneOrTheRateLimit_ThenSaysWhich", async () => {
    const gone = api(() => reply({ code: "not_found" }, 404));
    expect(await gone.client.setAlertChoices("a1", choices)).toEqual({
      ok: false,
      failure: "not_found",
    });
    expect(await api(limited).client.setAlertChoices("a1", choices)).toMatchObject({
      failure: "rate_limited",
    });
  });

  it("GivenAnIdWithAPathInIt_ThenNothingIsSent", async () => {
    const call = api(() => reply(entry));
    expect(await call.client.setAlertChoices("..", choices)).toMatchObject({
      failure: "not_found",
    });
    expect(call.fetch).not.toHaveBeenCalled();
  });
});

describe("setAllAlertChoices (PUT /areas/alert-choices)", () => {
  it("GivenChoices_ThenSendsThemOnceAndAnswersWithEveryArea", async () => {
    const call = api(() => reply({ areas: [entry] }));
    expect(await call.client.setAllAlertChoices(choices)).toEqual({
      ok: true,
      choices: new Map([["a1", choices]]),
    });
    expect(sent(call)).toEqual(["PUT", "http://api:8080/areas/alert-choices", { choices }]);
  });

  it.each([...failures, ...oddLists])("Given %s_ThenNotConfirmed", async (_name, respond) => {
    expect(await api(respond).client.setAllAlertChoices(choices)).toEqual({ ok: false });
  });
});
