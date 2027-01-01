// The words around the likely range (MEDI-654): Charts never shows or reads out "ensemble", "chance
// bands" or "percentile", in any state. Each state is a test of its own, drawn twice at most, because
// drawing every one in a single test is close to the 5 second limit on a busy CI runner.
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField } from "./charts";
import {
  probabilityPanel,
  type ApiProbabilities,
  type ProbabilityPanel,
  type ProbabilityResult,
} from "./probabilities";
import { LOADING_TEXT } from "./range-help";
import { sampleForecast, sampleProbabilities } from "./sample";
import { buildForecastView } from "./view";

const forecast = sampleForecast();
const view = buildForecastView(forecast, new Date("2026-02-20T00:30:00Z"));
const { times } = view.hourly;
const BANNED = /ensemble|chance bands?|percentile/i;

/** Everything a reader sees or hears: the text, and the attributes that are read out. */
const words = (html: string) =>
  [
    html.replace(/<[^>]*>/g, " "),
    ...[
      ...html.matchAll(/ (?:aria-label|aria-valuetext|title|alt|placeholder|data-text)="([^"]*)"/g),
    ].map((m) => m[1]!),
  ].join("\n");

const draw = (panel: ProbabilityPanel, phone: boolean, ensemble: string | null = null) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={35}
      startAsPhone={phone}
      startWidth={phone ? 328 : 936}
      startClosed={[]}
      elevation={view.elevation}
      probabilities={panel}
      retry={{ running: false, press: () => {} }}
      startChoices={{ ensemble }}
    />,
  );

/** The five families the API sends, with the changes one test needs. */
function answer(change: (api: ApiProbabilities) => void = () => {}): ProbabilityResult {
  const probabilities = structuredClone(sampleProbabilities(forecast));
  const copy = (id: string, name: string) => ({
    ...structuredClone(probabilities.models[0]!),
    id,
    name,
  });
  probabilities.models.push(
    copy("GemEnsemble", "GEM ensemble"),
    copy("EcmwfAiEnsemble", "ECMWF AI ensemble"),
    copy("GfsAiEnsemble", "GFS AI ensemble"),
  );
  change(probabilities);
  return { ok: true, probabilities };
}

const noGusts = answer((api) => {
  for (const m of api.models.slice(1)) {
    m.hourly.gust = m.hourly.gust.map(() => null);
    m.hourly.temperature = m.hourly.temperature!.map(() => null);
  }
});
const adjusted = answer((api) => {
  api.adjustment = { stationName: "Red Mountain Pass" };
  api.models[0]!.adjustmentFactor = 1.3;
  api.models[1]!.adjustmentFactor = 1.1;
  for (const m of [...api.models, api.combined]) {
    for (const day of m.daily) day.adjustedSnow = day.snow;
    m.hourly.adjustedSnowTotal = m.hourly.snowTotal;
  }
});

const failures: ProbabilityResult[] = [
  { ok: false, failure: "unavailable" },
  { ok: false, failure: "daily_limit" },
  { ok: false, failure: "signed_out" },
  { ok: false, failure: "not_covered" },
  { ok: false, failure: "rate_limited", retryAfterSeconds: null },
  answer((api) => {
    api.times = api.times.slice(24);
  }),
];

describe("the words in Charts (MEDI-654)", () => {
  it.each<[string, ProbabilityPanel, string | null]>([
    ["loading", { status: "loading" }, null],
    ["every family", probabilityPanel(answer(), times), null],
    ["one family", probabilityPanel(answer(), times), "EcmwfAiEnsemble"],
    ["families without gusts", probabilityPanel(noGusts, times), null],
    ["one family without gusts", probabilityPanel(noGusts, times), "GemEnsemble"],
    ["a terrain adjustment", probabilityPanel(adjusted, times), null],
    ["one family without an adjustment", probabilityPanel(adjusted, times), "GemEnsemble"],
    ...failures.map((result): [string, ProbabilityPanel, null] => [
      result.ok ? "another day" : result.failure,
      probabilityPanel(result, times),
      null,
    ]),
  ])("GivenTheState_%s_WhenDrawn_ThenNoBannedWordIsSeenOrHeard", (_, panel, family) => {
    for (const phone of [true, false]) {
      const text = words(draw(panel, phone, family));
      expect(text).not.toMatch(BANNED);
      expect(text).toContain("Snow total");
      if (panel.status === "ready") expect(text).toContain("Likely range based on");
      if (panel.status === "loading") expect(text).toContain(LOADING_TEXT);
    }
  });
});
