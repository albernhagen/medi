// What the snow field keeps when the page's data is loaded again (MEDI-647), run on the stand-in
// for the DOM in fake-dom.ts: a day later the hours start on another day, and the reader's choices
// and the stake's date and hour stay.
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import type { ApiForecast } from "./forecast";
import { toApiSnowSeason } from "../../lib/medi-api-client";
import type { ProbabilityPanel } from "./charts";
import { sampleForecast, sampleProbabilities } from "./sample";
import { probabilityPanel } from "./probability-panel";
import { sampleSeasonBody, sampleSeasonDays } from "./season-sample";
import { seasonChart } from "./season-snowpack";
import { SeasonSnowpackChart } from "./season-snowpack-chart";
import { startHour } from "./stake";
import { StreamedSnowField } from "./streamed-snow-field";
import { buildForecastView } from "./view";

const today = sampleForecast();
const firstDay = today.daily.dates[0]!;
const dayHours = today.hourly.times.filter((t) => t.startsWith(firstDay)).length;

/** The same forecast loaded the next day: its first date is gone. */
function nextDay(): ApiForecast {
  const without = <T extends object>(part: T, n: number): T =>
    Object.fromEntries(
      Object.entries(part).map(([key, value]) => [
        key,
        Array.isArray(value) && value.every((v) => typeof v !== "object" || v === null)
          ? value.slice(n)
          : value,
      ]),
    ) as T;
  const { hourly, daily } = today;
  return {
    ...today,
    hourly: {
      ...without(hourly, dayHours),
      models: hourly.models.map((m) => without(m, dayHours)),
    },
    daily: { ...without(daily, 1), models: daily.models.map((m) => without(m, 1)) },
  };
}

let page = {} as FakePage;
/** The page's own snow field, given a forecast as the page gives it one (forecast-screen.tsx). */
const show = (forecast: ApiForecast, late?: Promise<void>, elevation = 11018) => {
  const view = buildForecastView(forecast, new Date("2026-02-20T00:30:00Z"));
  const { times } = view.hourly;
  const ready = probabilityPanel({ ok: true, probabilities: sampleProbabilities(forecast) }, times);
  const panel: Promise<ProbabilityPanel> = late ? late.then(() => ready) : Promise.resolve(ready);
  return act(async () =>
    page.root.render(
      <StreamedSnowField
        key={view.coordinates}
        hourly={view.hourly}
        days={view.fieldDays}
        start={startHour(times, view.fieldDays.slice(0, 3))}
        nights={view.nights}
        elevation={elevation}
        panel={panel}
      />,
    ),
  );
};
type Input = FakeNode & { value: string; checked: boolean };
const inputs = (type: string) =>
  page.container.all(
    (n) =>
      n.nodeName === "input" &&
      ((n as unknown as { type?: string }).type ?? n.attributes.get("type")) === type,
  ) as Input[];
const slider = () => inputs("range")[0]!;
const moveStake = (hour: number) =>
  page.send("input", Object.assign(slider(), { value: String(hour) }));
const stake = () => slider().attributes.get("aria-valuetext");
/** Everything the reader set but the stake: checked boxes and radios, and open and pressed buttons. */
const choices = () => ({
  range: inputs("radio").map((n) => n.checked),
  boxes: inputs("checkbox").map((n) => n.checked),
  charts: page.container
    .all((n) => n.nodeName === "button" && n.attributes.has("aria-expanded"))
    .map((n) => n.attributes.get("aria-expanded")),
});

beforeEach(async () => {
  page = await mountOnFakeDom();
  const media = { matches: false, addEventListener() {}, removeEventListener() {} };
  vi.stubGlobal("matchMedia", () => media);
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("the charts when the page's data is loaded again (MEDI-647)", () => {
  it("GivenAMovedStake_WhenTheNewHoursStartADayLater_ThenItStaysOnItsDateAndHour", async () => {
    await show(today);
    await moveStake(dayHours + 9);
    const before = stake();
    expect(before).toContain("9 AM");
    await show(nextDay());
    expect(stake()).toBe(before);
    // The slider counts from the new first hour.
    expect(String(slider().value)).toBe("9");
  });

  it("GivenTheStakeOnADayThatIsGone_WhenReloaded_ThenItStartsWhereANewPageDoes", async () => {
    await show(nextDay());
    const fresh = stake();
    await act(async () => page.root.render(null));
    await show(today);
    await moveStake(3);
    expect(stake()).not.toBe(fresh);
    await show(nextDay());
    expect(stake()).toBe(fresh);
  });

  it("GivenTheReadersChoices_WhenReloaded_ThenRangeChartsModelsAndBandsStay", async () => {
    await show(today);
    const first = choices();
    await page.press(inputs("radio")[1]!);
    for (const n of [0, 1, 2]) await page.press(inputs("checkbox")[n]!);
    await page.press(
      page.container.all((n) => n.nodeName === "button" && n.attributes.has("aria-expanded"))[0]!,
    );
    const chosen = choices();
    expect(chosen).not.toEqual(first);
    await show(nextDay());
    expect(choices()).toEqual(chosen);
  });

  describe("while the new likely range is on its way", () => {
    const LOADING = "Loading the likely range.";
    const text = () => page.container.textContent;
    let arrive: () => void = () => {};
    const later = () => new Promise<void>((resolve) => (arrive = resolve));

    it("GivenTheHoursStartADayLater_ThenTheOldBandsAreNotDrawnOnThem", async () => {
      await show(today);
      expect(text()).not.toContain(LOADING);
      await show(nextDay(), later());
      expect(text()).toContain(LOADING);
      expect(text()).not.toContain("Most likely");
      await act(async () => arrive());
      expect(text()).not.toContain(LOADING);
      expect(text()).toContain("Most likely");
    });

    it("GivenTheSameHoursAtAnotherElevation_ThenTheOldBandsAreNotDrawnOnThem (MEDI-653)", async () => {
      await show(today);
      await moveStake(30);
      const before = stake();
      await show(sampleForecast(), later(), 12500);
      expect(text()).toContain(LOADING);
      expect(text()).not.toContain("Most likely");
      // The reader's hour stays.
      expect(stake()).toBe(before);
      await act(async () => arrive());
      expect(text()).toContain("Most likely");
    });

    it("GivenTheSameHours_ThenTheBandsStayUntilTheNewOnesAreIn", async () => {
      await show(today);
      await show(sampleForecast(), later());
      expect(text()).not.toContain(LOADING);
      expect(text()).toContain("Most likely");
      await act(async () => arrive());
      expect(text()).toContain("Most likely");
    });
  });
});

describe("the season chart when the page's data is loaded again (MEDI-647)", () => {
  const showSeason = (through: number) => {
    const body = { ...sampleSeasonBody(), days: sampleSeasonDays(2027, through) };
    const chart = seasonChart(toApiSnowSeason(body)!);
    expect(chart.latest).toBe(through);
    return act(async () =>
      page.root.render(<SeasonSnowpackChart chart={chart} station="Red Mountain Pass" />),
    );
  };

  it("GivenNoPickedDate_ThenItReadsTheNewLatestDay", async () => {
    await showSeason(89);
    expect(stake()).toContain("Tue, Dec 29");
    await showSeason(90);
    expect(stake()).toContain("Wed, Dec 30");
  });

  it("GivenAPickedDate_ThenItStays", async () => {
    await showSeason(89);
    await moveStake(60);
    const before = stake();
    expect(before).toContain("Nov 30");
    await showSeason(90);
    expect(stake()).toBe(before);
  });
});
