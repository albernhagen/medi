// "Try again" for the likely range and its "How to read this" (MEDI-654), run on the stand-in for the
// DOM in fake-dom.ts: one request for one press, the rest of the charts left alone, and the explainer
// open the first time only.
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { retryProbabilitiesAction } from "./actions";
import { EXPLAINED_KEY, keepExplained, wasExplained } from "./hour-by-hour";
import type { ProbabilityResult } from "./probabilities";
import { probabilityPanel } from "./probability-panel";
import { sampleForecast, sampleFourteenDays, sampleProbabilities } from "./sample";
import { StreamedSnowField } from "./streamed-snow-field";
import { buildForecastView } from "./view";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));

const forecast = sampleForecast();
const sample = buildForecastView(forecast, new Date("2026-02-20T00:30:00Z"));
const good: ProbabilityResult = { ok: true, probabilities: sampleProbabilities(forecast) };
const bad: ProbabilityResult = { ok: false, failure: "unavailable" };

const FAILED = "Couldn't load the likely range.";
const LOADING = "Loading the likely range.";

let page = {} as FakePage;
let answers: ((result: ProbabilityResult | null) => void)[] = [];
let lose: () => void = () => {};
const retry = vi.fn(
  () =>
    new Promise<ProbabilityResult | null>((resolve, reject) => {
      answers.push(resolve);
      lose = () => reject(new Error("lost"));
    }),
);
const answer = (result: ProbabilityResult | null) => act(async () => answers.at(-1)!(result));

/** The page's own field, with the answer the page came with. */
const show = (sent: ProbabilityResult | null, elevation = 11018, view = sample) =>
  act(async () =>
    page.root.render(
      <StreamedSnowField
        hourly={view.hourly}
        days={view.fieldDays}
        start={35}
        elevation={elevation}
        zone={view.timeZone}
        panel={Promise.resolve(probabilityPanel(sent, view.hourly.times))}
        retry={retry}
      />,
    ),
  );
const text = () => page.container.textContent;
const tags = (name: string) => page.container.all((n) => n.nodeName === name);
const button = () => tags("button").find((n) => n.textContent === "Try again");
const byType = (type: string) =>
  tags("input").filter(
    (n) => ((n as unknown as { type?: string }).type ?? n.attributes.get("type")) === type,
  );
const stake = () => byType("range")[0]!;
const hour = () => stake().attributes.get("aria-valuetext");
const lines = () =>
  tags("path")
    .filter((n) => (n.attributes.get("class") ?? "").startsWith("line model-"))
    .map((n) => n.attributes.get("d"));
const ofClass = (name: string) =>
  page.container.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name));

/** A device that keeps what the page stores, or whose storage throws. */
const device = (store: Map<string, string> | null) => {
  const refuse = () => {
    throw new Error("storage is off");
  };
  vi.stubGlobal("localStorage", {
    getItem: store ? (key: string) => store.get(key) ?? null : refuse,
    setItem: store ? (key: string, value: string) => void store.set(key, value) : refuse,
  });
};

beforeEach(async () => {
  answers = [];
  retry.mockClear();
  page = await mountOnFakeDom();
  device(new Map());
  // A phone.
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
    addEventListener() {},
    removeEventListener() {},
  }));
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("Try again for the likely range (MEDI-654)", () => {
  it("GivenTheRangeFailed_WhenPressedAgainAndAgainWhileItRuns_ThenItAsksOnceAndShowsItIsLoading", async () => {
    await show(bad);
    expect(text()).toContain(FAILED);
    expect(retry).not.toHaveBeenCalled();
    await page.send("input", Object.assign(stake(), { value: "30" }));
    const [before, drawn] = [hour(), lines()];
    expect(drawn.length).toBeGreaterThan(0);

    await page.press(button()!);
    expect(text()).toContain(LOADING);
    expect(text()).not.toContain(FAILED);
    expect(button()!.attributes.get("aria-disabled")).toBe("true");
    await page.press(button()!);
    await page.press(button()!);
    expect(retry).toHaveBeenCalledTimes(1);
    expect(hour()).toBe(before);
    expect(lines()).toEqual(drawn);

    await answer(good);
    expect(button()).toBeUndefined();
    expect(text()).not.toContain(LOADING);
    expect(text()).toContain("Most likely");
    expect(ofClass("band-outer").length).toBeGreaterThan(0);
    expect(hour()).toBe(before);
    // The focus the button had goes to the range's checkbox.
    const { activeElement } = document as unknown as { activeElement: FakeNode };
    expect(activeElement.parentNode?.textContent).toBe("Show the likely range");
  });

  it("GivenTwoPressesAtOnce_WhenThePageHasNotDrawnBetweenThem_ThenItAsksOnce", async () => {
    await show(bad);
    const pressed = button()!;
    await act(async () => {
      void page.press(pressed);
      void page.press(pressed);
    });
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("GivenARetryThatFails_ThenTheErrorIsBackAndNothingIsAskedUntilTheNextPress", async () => {
    await show(bad);
    await page.press(button()!);
    await answer({ ok: false, failure: "daily_limit" });
    expect(text()).toContain(`${FAILED} Medi has used all of today's weather data calls`);
    expect(button()!.attributes.get("aria-disabled")).toBe("false");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(retry).toHaveBeenCalledTimes(1);
    // One that never reaches the server is an error too.
    await page.press(button()!);
    expect(retry).toHaveBeenCalledTimes(2);
    await act(async () => lose());
    expect(text()).toContain(FAILED);
    await page.press(button()!);
    await answer(good);
    expect(retry).toHaveBeenCalledTimes(3);
    expect(text()).toContain("Most likely");
  });

  it("GivenARetryStillRunning_WhenThePageMovesToAnotherElevation_ThenItsAnswerIsDropped", async () => {
    await show(bad);
    await page.press(button()!);
    const late = answers[0]!;
    await show(bad, 12500);
    expect(text()).toContain(FAILED);
    expect(text()).not.toContain(LOADING);
    // The new elevation has its own "Try again", and the first answer doesn't end it.
    await page.press(button()!);
    expect(retry).toHaveBeenCalledTimes(2);
    await act(async () => late(good));
    expect(text()).toContain(LOADING);
    expect(text()).not.toContain("Most likely");
    await answer(good);
    expect(text()).toContain("Most likely");
  });

  it("GivenFourteenDays_WhenARetryWorks_ThenTheChartsAndEveryDaysChancesAreIn", async () => {
    const forecast = sampleFourteenDays();
    await show(bad, 11018, buildForecastView(forecast, new Date("2026-12-28T12:00:00Z")));
    await page.press(byType("radio")[2]!);
    expect(ofClass("chance-rows")).toHaveLength(0);
    expect(ofClass("band-outer")).toHaveLength(0);
    await page.press(button()!);
    const probabilities = structuredClone(sampleProbabilities(forecast));
    for (const day of probabilities.combined.daily) day.snow[0] = { ...day.snow[0]!, chance: 22 };
    await answer({ ok: true, probabilities });
    const inch = ofClass("chance-cells")[0]!.all((n) => n.nodeName === "li");
    expect(inch).toHaveLength(14);
    for (const cell of inch.slice(7, 13)) expect(cell.textContent).toMatch(/: 2222%$/);
    expect(ofClass("band-outer").length).toBeGreaterThan(0);
  });
});

describe("How to read this, by the first chart with the range (MEDI-654)", () => {
  const explainer = () =>
    tags("details").find((n) => n.textContent.includes("Medi collects 82 of those runs."));
  const isOpen = () => explainer()!.attributes.has("open");
  /** The press a browser sends: it opens or closes the element, then says so. */
  const toggle = async (open: boolean) => {
    const node = Object.assign(explainer()!, { open });
    const heard = node.listeners.filter((l) => l.type === "toggle");
    await act(async () => heard.forEach((l) => l.listener({ type: "toggle", target: node })));
  };

  it("GivenAPhone_WhenThePageIsOpenedFirstAndThenAgain_ThenItIsOpenOnceAndClosedAfter", async () => {
    const store = new Map<string, string>();
    device(store);
    // Nothing is explained while the range isn't there.
    await show(bad);
    expect(explainer()).toBeUndefined();
    expect(store.has(EXPLAINED_KEY)).toBe(false);
    await page.press(button()!);
    await answer(good);
    expect(isOpen()).toBe(true);
    await act(async () => page.root.render(null));
    await show(good);
    expect(isOpen()).toBe(false);
  });

  it("GivenStorageThatThrows_WhenOpened_ThenItStartsOpenAndStillClosesAndOpens", async () => {
    device(null);
    expect(wasExplained(localStorage)).toBe(false);
    expect(() => keepExplained(localStorage)).not.toThrow();
    expect(wasExplained(null)).toBe(false);
    await show(good);
    expect(isOpen()).toBe(true);
    await toggle(false);
    expect(isOpen()).toBe(false);
    await toggle(true);
    expect(isOpen()).toBe(true);
  });
});

describe("retryProbabilitiesAction", () => {
  const input = { latitude: "39.11539", longitude: "-107.6584" };
  let fetched: string[] = [];
  let status = 200;
  beforeEach(() => {
    session.token = "token-1";
    status = 200;
    fetched = [];
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string) => {
        fetched.push(url.replace("http://api:8080", ""));
        const { times, dates, models, combined } = sampleProbabilities(forecast);
        const answers = { hourly: { times }, daily: { dates }, models, combined };
        const body = status === 200 ? answers : { code: "unauthenticated" };
        return Promise.resolve(new Response(JSON.stringify(body), { status }));
      }),
    );
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
  });

  it("GivenThePagesPointAndElevation_WhenAsked_ThenItMakesOneCallForThem", async () => {
    expect(await retryProbabilitiesAction(input, 12500)).toMatchObject({ ok: true });
    expect(await retryProbabilitiesAction(input, null)).toMatchObject({ ok: true });
    expect(fetched).toHaveLength(2);
    expect(fetched[0]).toMatch(/^\/weather\/probabilities\?.*elevationFeet=12500/);
    expect(fetched[1]).not.toContain("elevationFeet");
  });

  it.each([12.5, -1e9, "12500", undefined, {}])(
    "GivenAnElevationThatCantBeOne (%s)_WhenAsked_ThenItMakesNoCall",
    async (elevation) => {
      expect(await retryProbabilitiesAction(input, elevation)).toEqual({
        ok: false,
        failure: "unavailable",
      });
      expect(fetched).toEqual([]);
    },
  );

  it("GivenABadPoint_WhenAsked_ThenItMakesNoCall", async () => {
    const nowhere = { latitude: "north", longitude: "0" };
    expect(await retryProbabilitiesAction(nowhere, null)).toBeNull();
    expect(fetched).toEqual([]);
  });

  it("GivenTheSessionEnded_WhenAsked_ThenItGoesToSignInAndBack", async () => {
    status = 401;
    await expect(retryProbabilitiesAction(input, null)).rejects.toMatchObject({
      digest: expect.stringContaining("/sign-in"),
    });
    session.token = null;
    fetched = [];
    await expect(retryProbabilitiesAction(input, null)).rejects.toMatchObject({
      digest: expect.stringContaining("/sign-in"),
    });
    expect(fetched).toEqual([]);
  });
});
