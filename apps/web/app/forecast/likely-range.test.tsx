// The likely range's words, its explainer and its retry (MEDI-654). The presses run on the stand-in for
// the DOM in fake-dom.ts.
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { likelyRangeAction } from "./actions";
import { SnowField, type ProbabilityPanel } from "./charts";
import { ForecastScreen } from "./forecast-screen";
import { EXPLAINED_KEY } from "./hour-by-hour";
import { rangeExplainer, type ApiProbabilities, type ProbabilityResult } from "./probabilities";
import { probabilityPanel } from "./probability-panel";
import { sampleForecast, sampleProbabilities } from "./sample";
import { StreamedSnowField } from "./streamed-snow-field";
import { buildForecastView } from "./view";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const forecast = sampleForecast();
const NOW = new Date("2026-02-20T00:30:00Z");
const view = buildForecastView(forecast, NOW);
const { times } = view.hourly;
const answer: ProbabilityResult = { ok: true, probabilities: sampleProbabilities(forecast) };
const lost: ProbabilityResult = { ok: false, failure: "unavailable" };
const ready = probabilityPanel(answer, times);

/** The sample with a station factor, which adds the adjusted rows, their chart and their note. */
function adjusted(): ApiProbabilities {
  const api = structuredClone(sampleProbabilities(forecast));
  api.adjustment = { stationName: "Red Mountain Pass" };
  api.models[0]!.adjustmentFactor = 1.3;
  for (const model of [...api.models, api.combined]) {
    for (const day of model.daily) day.adjustedSnow = day.snow;
    model.hourly.adjustedSnowTotal = model.hourly.snowTotal;
  }
  return api;
}

/** All a reader sees or hears: the text, and the attributes that hold words. */
const words = (html: string) =>
  [
    html.replace(/<[^>]*>/g, " "),
    ...[...html.matchAll(/(?:aria-label|aria-valuetext|title|alt|data-text)="([^"]*)"/g)].map(
      (m) => m[1],
    ),
  ]
    .join(" ")
    .replaceAll("&#x27;", "'");

describe("the words around the likely range", () => {
  const draw = (panel: ProbabilityPanel, choices = {}) =>
    renderToStaticMarkup(
      <SnowField
        hourly={view.hourly}
        days={view.fieldDays}
        start={35}
        startAsPhone={false}
        startClosed={[]}
        probabilities={panel}
        startChoices={choices}
        elevation={view.elevation}
        onRetryRange={() => {}}
      />,
    );
  const withoutGusts = adjusted();
  for (const model of [withoutGusts.models[1]!, withoutGusts.combined]) {
    model.hourly.gust = model.hourly.gust.map(() => null);
    model.hourly.temperature = model.hourly.temperature!.map(() => null);
  }
  const panelOf = (probabilities: ApiProbabilities) =>
    probabilityPanel({ ok: true, probabilities }, times);
  const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 } as const;
  const failures = ["unavailable", "daily_limit", "signed_out", "not_covered"] as const;

  it.each<[string, ProbabilityPanel, object]>([
    ["every family", ready, {}],
    ["adjusted chances", panelOf(adjusted()), {}],
    ["one family", panelOf(adjusted()), { ensemble: "EcmwfEnsemble" }],
    ["no gusts or temperature", panelOf(withoutGusts), {}],
    ["one family with neither", panelOf(withoutGusts), { ensemble: "EcmwfEnsemble" }],
    ["the range off", panelOf(adjusted()), { bands: false }],
    ["the range on its way", { status: "loading" }, {}],
    ["other hours", probabilityPanel(answer, times.slice(1)), {}],
    ["too many requests", probabilityPanel(limited, times), {}],
    ...failures.map((failure): [string, ProbabilityPanel, object] => [
      failure,
      probabilityPanel({ ok: false, failure }, times),
      {},
    ]),
  ])("Given_%s_WhenDrawn_ThenNoTextHasTheOldWords", (_, panel, choices) => {
    const text = words(draw(panel, choices));
    expect(text).toMatch(/likely range/i);
    expect(text).not.toMatch(/chance bands?|ensemble|percentile|parent model|members/i);
  });

  it("GivenEveryView_WhenDrawn_ThenNoTextHasTheOldWords", () => {
    for (const shown of ["overview", "charts"] as const) {
      const html = renderToStaticMarkup(
        <ForecastScreen
          shown={shown}
          state={{
            status: "ready",
            input: { latitude: "39.11539", longitude: "-107.65840" },
            forecast,
          }}
          now={NOW}
          probabilities={Promise.resolve(answer)}
        />,
      );
      expect(words(html)).not.toMatch(/chance bands?|ensemble|percentile/i);
    }
  });

  it("GivenARangeThatStartsAtNothing_WhenRead_ThenItsZeroIsABare0", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.combined.hourly.snowTotal = api.combined.hourly.snowTotal.map(
      (s) => s && { ...s, p10: 0, p25: 0, p50: 0, p75: 0.1, p90: 0.2 },
    );
    const spread = { low: 0, middle: 0.4, high: 0.9 };
    const html = renderToStaticMarkup(
      <SnowField
        hourly={{ ...view.hourly, snowTotal: times.map(() => spread) }}
        days={view.fieldDays}
        start={35}
        probabilities={panelOf(api)}
      />,
    );
    const seen = html.replace(/<span class="visually-hidden">[^<]*<\/span>/g, "");
    expect(words(seen)).toMatch(/Most likely\s+0–0\.1″/);
    expect(words(seen)).toMatch(/Models say\s+0–0\.9″/);
    expect(words(html)).toContain("0 to 0.1 inches");
  });
});

describe("the snow field in a browser", () => {
  let page = {} as FakePage;
  let phone = true;
  const kept = new Map<string, string>();
  const text = () => page.container.textContent;
  const named = (name: string, words?: string) =>
    page.container.all((n) => n.nodeName === name && (!words || n.textContent === words));
  const button = () => named("button", "Try again")[0];
  const details = () =>
    named("details").find((n) => n.textContent.includes("Each weather model is run"));
  const isOpen = () => (details()!.attributes.has("open") ? true : details()!.open);
  const slider = () => page.container.all((n) => n.attributes.has("aria-valuetext"))[0]!;
  const stake = () => slider().attributes.get("aria-valuetext");
  const lines = () =>
    page.container
      .all((n) => n.nodeName === "path" && /^line model-/.test(n.attributes.get("class") ?? ""))
      .map((n) => n.attributes.get("d"));

  const show = (panel: ProbabilityPanel, retryRange?: () => Promise<ProbabilityResult | null>) => {
    const streamed = Promise.resolve(panel);
    return act(async () =>
      page.root.render(
        <StreamedSnowField
          hourly={view.hourly}
          days={view.fieldDays}
          start={35}
          startDays={14}
          elevation={view.elevation}
          panel={streamed}
          retryRange={retryRange}
        />,
      ),
    );
  };
  /** A retry whose answers the test gives, one for each request. */
  const answers = () => {
    const give: ((result: ProbabilityResult | null | Error) => Promise<void>)[] = [];
    const ask = vi.fn(
      () =>
        new Promise<ProbabilityResult | null>((resolve, reject) => {
          give.push((result) =>
            act(async () => (result instanceof Error ? reject(result) : resolve(result))),
          );
        }),
    );
    return { ask, give };
  };

  beforeEach(async () => {
    phone = true;
    kept.clear();
    page = await mountOnFakeDom();
    vi.stubGlobal("matchMedia", () => ({
      matches: phone,
      addEventListener() {},
      removeEventListener() {},
    }));
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => kept.get(key) ?? null,
      setItem: (key: string, value: string) => void kept.set(key, value),
    });
  });
  afterEach(async () => {
    await act(async () => page.root.unmount());
    vi.unstubAllGlobals();
  });

  const failed = () => probabilityPanel(lost, times);

  it("GivenTheRangeFailed_WhenTryAgainIsPressedTwice_ThenItAsksOnceSaysLoadingAndKeepsTheRest", async () => {
    const { ask, give } = answers();
    await show(failed(), ask);
    expect(text()).toContain("Couldn't load the likely range.");
    expect(ask).not.toHaveBeenCalled();
    await page.send("input", Object.assign(slider(), { value: "50" }));
    const before = { stake: stake(), lines: lines() };
    expect(before.lines.length).toBeGreaterThan(3);

    await page.press(button()!);
    await page.press(button()!);
    expect(ask).toHaveBeenCalledTimes(1);
    expect(text()).toContain("Loading the likely range.");
    expect(text()).not.toContain("Couldn't load");
    // The button stays for the keyboard, and says it does nothing for now.
    expect(button()!.attributes.get("aria-disabled")).toBe("true");
    expect({ stake: stake(), lines: lines() }).toEqual(before);

    await give[0]!(answer);
    expect(button()).toBeUndefined();
    expect(text()).not.toContain("Loading the likely range.");
    expect(stake()).toBe(before.stake);
    expect(ask).toHaveBeenCalledTimes(1);
  });

  it("GivenARetryThatWorks_WhenItsAnswerIsIn_ThenTheChartsAndEachDaysChancesShow", async () => {
    const { ask, give } = answers();
    await show(failed(), ask);
    const bands = () => page.container.all((n) => n.attributes.get("class") === "band-outer");
    const days = () =>
      page.container
        .all((n) => (n.attributes.get("class") ?? "").startsWith("chance-cells"))
        .map((row) => row.childNodes.length);
    expect(bands()).toHaveLength(0);
    expect(days()).toEqual([]);
    await page.press(button()!);
    await give[0]!(answer);
    expect(bands().length).toBeGreaterThanOrEqual(3);
    // A cell for every day the field shows, in each of the three rows.
    const shown = new Set(times.map((t) => t.slice(0, 10))).size;
    expect(days()).toEqual([shown, shown, shown]);
    // The keyboard goes from the button that left to the checkbox it turned on.
    const checkbox = named("label", "Show the likely range")[0]!.firstChild;
    expect((document as unknown as { activeElement: FakeNode }).activeElement).toBe(checkbox);
  });

  it.each<[string, ProbabilityResult | null | Error]>([
    ["fails again", lost],
    ["has no answer", null],
    ["is lost on the way", new Error("offline")],
  ])("GivenARetryThat_%s_ThenItSaysSoAndWaitsForTheNextPress", async (_, result) => {
    const { ask, give } = answers();
    await show(failed(), ask);
    await page.press(button()!);
    await give[0]!(result);
    expect(text()).toContain("Couldn't load the likely range.");
    expect(button()!.attributes.has("aria-disabled")).toBe(false);
    expect(ask).toHaveBeenCalledTimes(1);
    await page.press(button()!);
    expect(ask).toHaveBeenCalledTimes(2);
    await give[1]!(answer);
    expect(text()).toContain("Most likely");
  });

  it("GivenThePageLoadsAgainDuringARetry_WhenTheOldAnswerComes_ThenThePagesNewerOneStays", async () => {
    const { ask, give } = answers();
    await show(failed(), ask);
    await page.press(button()!);
    await show(probabilityPanel({ ok: false, failure: "daily_limit" }, times), ask);
    expect(text()).toContain("Try again tomorrow");
    await give[0]!(answer);
    expect(text()).toContain("Try again tomorrow");
    // And its own button works.
    await page.press(button()!);
    expect(ask).toHaveBeenCalledTimes(2);
    await give[1]!(answer);
    expect(text()).toContain("Most likely");
  });

  it("GivenAFirstVisitOnAPhone_ThenTheExplainerIsOpenWithTheAnswersRunsAndClosedOnTheNext", async () => {
    await show(ready);
    expect(details()!.textContent).toContain(rangeExplainer(82));
    expect(isOpen()).toBe(true);
    expect(kept.get(EXPLAINED_KEY)).toBe("1");
    // It stays open for this visit when the page's data is loaded again.
    await show(probabilityPanel(answer, times));
    expect(isOpen()).toBe(true);
    await act(async () => page.root.render(null));
    await show(ready);
    expect(isOpen()).toBe(false);
  });

  it("GivenNoRangeYet_WhenAPhoneShowsThePage_ThenTheExplainerIsNotSpentUnseen", async () => {
    await show(failed());
    expect(details()).toBeUndefined();
    expect(kept.has(EXPLAINED_KEY)).toBe(false);
  });

  it("GivenStorageThatThrows_WhenTheExplainerIsPressed_ThenItStillClosesAndOpens", async () => {
    const blocked = () => {
      throw new Error("blocked");
    };
    vi.stubGlobal("localStorage", { getItem: blocked, setItem: blocked });
    await show(ready);
    expect(isOpen()).toBe(true);
    // The browser flips `open`, then says so.
    const toggle = async (open: boolean) => {
      for (const { type, listener } of details()!.listeners) {
        if (type !== "toggle") continue;
        const target = Object.assign(details()!, { open });
        await act(async () => listener({ type, target, currentTarget: target }));
      }
    };
    await toggle(false);
    expect(details()!.attributes.has("open")).toBe(false);
    await toggle(true);
    expect(details()!.attributes.has("open")).toBe(true);
  });

  it("GivenAWideScreen_WhenTheRangeShows_ThenTheExplainerIsPlainTextByTheFirstChartThatDrawsIt", async () => {
    phone = false;
    await show(ready);
    expect(details()).toBeUndefined();
    const where = () => {
      const [box] = page.container.all((n) =>
        (n.attributes.get("class") ?? "").startsWith("range-explainer"),
      );
      let row = box ?? null;
      while (row && !(row.attributes.get("class") ?? "").includes("chart-group")) {
        row = row.parentNode;
      }
      return row?.all((n) => n.attributes.get("class") === "group-name")[0]!.textContent;
    };
    const press = (name: string) =>
      page.press(named("button").find((n) => n.textContent.startsWith(name))!);
    expect(where()).toBe("Snow total");
    await press("Snow total");
    expect(where()).toBe("Temperature");
    await press("Temperature");
    expect(where()).toBe("Wind gusts");
    await press("Wind gusts");
    expect(where()).toBeUndefined();
    expect(kept.has(EXPLAINED_KEY)).toBe(false);
  });
});

describe("likelyRangeAction", () => {
  const point = { latitude: "39.11539", longitude: "-107.65840" };
  const call = async (elevation: unknown, status = 502, code = "") => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.spyOn(console, "error").mockImplementation(() => {});
    const fetch = vi.fn<(url: string) => Promise<Response>>(
      async () => new Response(JSON.stringify({ code }), { status }),
    );
    vi.stubGlobal("fetch", fetch);
    const result = await likelyRangeAction(point, elevation).catch((error: unknown) => error);
    return { result, urls: fetch.mock.calls.map(([url]) => url) };
  };
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("GivenThePagesElevation_WhenAsked_ThenItMakesOneCallForIt", async () => {
    const own = await call(null);
    expect(own.result).toEqual({ ok: false, failure: "unavailable" });
    expect(own.urls).toHaveLength(1);
    expect(own.urls[0]).toContain("/weather/probabilities?");
    expect(own.urls[0]).not.toContain("elevationFeet");
    const high = await call(12500);
    expect(high.urls).toHaveLength(1);
    expect(high.urls[0]).toContain("elevationFeet=12500");
  });

  it("GivenAnElevationThatIsntOne_WhenAsked_ThenTheApiIsNotCalled", async () => {
    for (const bad of [-5, 99_999, "x", 12.5, {}, undefined]) {
      const { result, urls } = await call(bad);
      expect(result).toEqual({ ok: false, failure: "unavailable" });
      expect(urls).toEqual([]);
    }
  });

  it("GivenTheSessionEnded_WhenAsked_ThenItGoesToSignInAndBack", async () => {
    const { result } = await call(null, 401, "unauthenticated");
    expect((result as { digest: string }).digest).toContain("/sign-in?next=");
  });
});
