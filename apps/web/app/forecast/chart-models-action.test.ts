import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { accountMark } from "../shell/nav-slot";
import { saveChartModelsAction } from "./chart-models-action";
import { loadSavedModels } from "./load";

// The server action that saves the choice of models (MEDI-428), over a stand-in for the API.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => (session.token ? { value: session.token } : undefined) }),
}));

const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>();
const answer = (body: unknown, status = 200) =>
  fetch.mockImplementation(async () => new Response(JSON.stringify(body), { status }));

beforeEach(() => {
  session.token = "token-1";
  fetch.mockReset();
  answer({ hidden: ["EcmwIfs"] });
  vi.stubGlobal("fetch", fetch);
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("saveChartModelsAction", () => {
  it("GivenAList_ThenItIsSentOnceWithTheSessionsToken", async () => {
    vi.spyOn(Date, "now").mockReturnValue(1_000);
    // When it was stored, so the tab can tell an answer read before it from one read after.
    expect(await saveChartModelsAction(["EcmwIfs"])).toEqual({ savedAt: 1_000 });
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0]!;
    expect([init?.method, url, init?.body]).toEqual([
      "PUT",
      "http://api:8080/chart-models",
      '{"hidden":["EcmwIfs"]}',
    ]);
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it.each([
    [{ code: "rate_limited" }, 429, "failed"],
    [{ code: "chart_models_unavailable" }, 503, "failed"],
    // The charts stay: it never leaves for sign-in.
    [{ code: "unauthenticated" }, 401, "signed_out"],
    [{ code: "not_invited" }, 403, "signed_out"],
  ])("GivenTheApiAnswers_%j_%i_Then_%s", async (body, status, outcome) => {
    answer(body, status);
    expect(await saveChartModelsAction([])).toBe(outcome);
  });

  it("GivenNoSession_ThenItSaysSoAndNothingIsSent", async () => {
    session.token = null;
    expect(await saveChartModelsAction([])).toBe("signed_out");
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([[null], ["EcmwIfs"], [[1]], [["a b"]], [[""]], [Array(21).fill("EcmwIfs")]])(
    "GivenAnOddValue_%j_ThenNothingIsSent",
    async (value) => {
      expect(await saveChartModelsAction(value)).toBe("failed");
      expect(fetch).not.toHaveBeenCalled();
    },
  );
});

describe("loadSavedModels", () => {
  const point = { latitude: "37.9", longitude: "-107.7" };
  const claims = Buffer.from('{"sub":"user-a"}').toString("base64url");

  it("GivenASlowRead_ThenTheAnswerSaysWhoseItIsAndWhenItWasAsked", async () => {
    session.token = `x.${claims}.x`;
    const now = vi.spyOn(Date, "now").mockReturnValue(1_000);
    fetch.mockImplementation(async () => {
      // A save can end while the read is on its way.
      now.mockReturnValue(2_000);
      return new Response('{"hidden":null}');
    });
    expect(await loadSavedModels(point)).toEqual({
      hidden: null,
      account: accountMark(session.token),
      readAt: 1_000,
    });
  });
});
