// Swiping the hourly charts on a phone (MEDI-916), on the stand-in for the DOM in fake-dom.ts. What only a
// browser can tell, such as who takes a vertical swipe, is in e2e/chart-scroll.spec.ts.
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { SnowField } from "./charts";
import type { ApiForecast } from "./forecast";
import type { RangeDays } from "./hour-by-hour";
import { sampleForecast } from "./sample";
import { hourWords } from "./stake";
import { buildForecastView } from "./view";

const WIDTH = 360;
const PER_HOUR = WIDTH / 72;

/** Fourteen days whose second week is snowier, and 40 degrees warmer, than the first. */
function fourteenDays(from = 1): ApiForecast {
  const base = sampleForecast();
  const dates = Array.from(
    { length: 14 },
    (_, d) => `2027-01-${String(from + d).padStart(2, "0")}`,
  );
  const times = dates.flatMap((date) =>
    Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  const series = (early: number, late: number) => times.map((_, i) => (i < 168 ? early : late));
  const model = (id: string) => ({
    model: id,
    temperature: series(10, 50),
    precipitation: series(0.01, 0.1),
    snowWater: series(0.01, 0.1),
    rainWater: series(0, 0),
    snowfall: series(0.05, 0.5),
    windSpeed: series(5, 60),
    windGust: series(10, 90),
    windDirection: series(270, 270),
    snowDepth: series(5, 90),
  });
  return {
    ...base,
    models: [{ id: "NcepNbmConus", name: "NBM", primary: true, inConsensus: true }],
    hourly: { times, models: [model("NcepNbmConus")] },
    daily: {
      dates,
      models: [
        {
          model: "NcepNbmConus",
          partial: dates.map(() => false),
          snowfall: dates.map((_, d) => (d < 7 ? 1.2 : 12)),
        },
      ],
      sunrise: dates.map((d) => `${d}T07:20:00-07:00`),
      sunset: dates.map((d) => `${d}T16:50:00-07:00`),
    },
  };
}
const view = buildForecastView(fourteenDays(), new Date("2027-01-01T12:00:00Z"));
const { times } = view.hourly;

const field = (
  props: { day?: string; days?: RangeDays; start?: number; forecast?: typeof view } = {},
) => (
  <SnowField
    hourly={(props.forecast ?? view).hourly}
    days={(props.forecast ?? view).fieldDays}
    start={props.start ?? 20}
    startDay={props.day ?? null}
    startDays={props.days}
    nights={view.nights}
    startWidth={WIDTH}
    startClosed={[]}
    elevation={view.elevation}
  />
);

describe("the charts as a phone draws them", () => {
  const html = (...props: Parameters<typeof field>) => renderToStaticMarkup(field(...props));
  const edges = (out: string) =>
    [...out.matchAll(/<svg class="chart-edges"[^>]*>(.*?)<\/svg>/g)].map((m) => m[1]!).join();

  it("GivenThreeDays_WhenDrawn_ThenEveryRowHoldsAllFourteenInOneTrack", () => {
    const out = html();
    expect(out.match(/<input[^>]*class="stake-slider"[^>]*>/)![0]).toMatch(/min="0" max="71"/);
    const tracks = [...out.matchAll(/class="chart-track" style="([^"]*)"/g)].map((m) => m[1]);
    // The day band, the weather row and seven charts.
    expect(tracks).toHaveLength(9);
    expect(new Set(tracks)).toEqual(new Set(["width:1680px;transform:translateX(0%)"]));
    expect(out).toContain('data-cut="end"');
  });

  it("GivenFourteenDays_WhenDrawn_ThenNothingScrolls", () => {
    const out = html({ days: 14 });
    expect(out).not.toMatch(/chart-track|chart-window|chart-edges|data-cut|Swipe a chart/);
    expect(out).toMatch(/max="335"/);
  });

  it("GivenADayFromOverview_WhenDrawn_ThenTheChartsAreThereAndTheirScalesFitIt", () => {
    const early = html();
    const late = html({ day: "2027-01-11", start: 10 * 24 + 15 });
    expect(late).toContain(`translateX(${Number(((-100 * 9) / 14).toFixed(4))}%)`);
    expect(late).toMatch(/min="216" max="287"/);
    expect(late).toContain('data-stake="shown"');
    expect(edges(early)).toContain("10 mph");
    expect(edges(late)).toContain("100 mph");
    // The name is level with the line at the right edge: not at the same height in both.
    const name = (out: string) => /class="tick line-name model-nbm" x="356" y="([\d.]+)"/.exec(out);
    expect(name(edges(early))).not.toBeNull();
    expect(name(edges(late))).not.toBeNull();
  });
});

describe("swiping", () => {
  let page = {} as FakePage;
  let frames: ((ms: number) => void)[] = [];
  let clock = 0;
  /** The phone width's media query. `turn` changes what it answers, as turning the phone does. */
  let narrow = true;
  let onTurn: (() => void)[] = [];
  const turn = (to: "portrait" | "landscape") =>
    act(async () => {
      narrow = to === "portrait";
      onTurn.forEach((listener) => listener());
    });
  const range = (days: string) =>
    page.container.all(
      (n) => n.nodeName === "input" && (n as unknown as { value: string }).value === days,
    )[0]!;
  const chosenDays = () =>
    ["3", "7", "14"].find((days) => (range(days) as unknown as { checked: boolean }).checked);
  const max = () => Number(slider().attributes.get("max"));

  const withClass = (name: string) =>
    page.container.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name));
  const slider = () => withClass("stake-slider")[0]!;
  const first = () => Number(slider().attributes.get("min"));
  const shown = () => slider().attributes.get("aria-valuetext");
  const isPinned = () => withClass("stake-pin")[0]!.attributes.get("class") === "stake-pin";
  const root = () => withClass("field-hours")[0]!;
  const finger = (type: string, x: number, y = 10) => {
    const plot = Object.assign(withClass("interactive")[2]!, {
      getBoundingClientRect: () => ({ left: 0, width: WIDTH }),
    });
    const target = plot.all((n) => n.attributes.get("class") === "chart-window")[0]!;
    return page.send(type, target, {
      clientX: x,
      clientY: y,
      pointerType: "touch",
      pointerId: 1,
      button: 0,
      timeStamp: clock,
    });
  };
  const tap = async (x: number) => {
    await finger("pointerdown", x);
    await finger("pointerup", x);
  };
  /** Runs the glide's frames until it rests, or `most` of them. */
  const glide = async (most = 1000) => {
    for (let i = 0; i < most && frames.length > 0; i += 1) {
      clock += 16;
      const due = frames;
      frames = [];
      await act(async () => due.forEach((frame) => frame(clock)));
    }
  };
  /** A slow swipe, resting before it lifts, so it throws nothing. */
  const swipe = async (from: number, to: number) => {
    await finger("pointerdown", from);
    await finger("pointermove", from + Math.sign(to - from) * 10);
    await finger("pointermove", to + Math.sign(to - from) * 10);
    clock += 500;
    await finger("pointerup", to + Math.sign(to - from) * 10);
  };

  beforeEach(async () => {
    page = await mountOnFakeDom();
    frames = [];
    clock = 1000;
    narrow = true;
    onTurn = [];
    vi.stubGlobal("matchMedia", () => ({
      get matches() {
        return narrow;
      },
      addEventListener: (_: string, listener: () => void) => onTurn.push(listener),
      removeEventListener: () => {},
    }));
    vi.stubGlobal("requestAnimationFrame", (frame: (ms: number) => void) => frames.push(frame));
    vi.stubGlobal("cancelAnimationFrame", () => {
      frames = [];
    });
    vi.spyOn(performance, "now").mockImplementation(() => clock);
    await act(async () => page.root.render(field()));
  });
  afterEach(async () => {
    await act(async () => page.root.unmount());
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("GivenASwipe_WhenItEnds_ThenTheHoursShownMoveAndTheTimeAndItsPinDoNot", async () => {
    await tap(150);
    expect([shown(), isPinned()]).toEqual([hourWords(times[30]!), true]);
    await swipe(300, 100);
    expect(root().attributes.get("data-cut")).toBe("start end");
    await glide();
    expect(first()).toBe(200 / PER_HOUR);
    expect(root().attributes.has("data-moving")).toBe(false);
    expect([shown(), isPinned()]).toEqual([hourWords(times[30]!), true]);
    // Off the screen now: the slider's thumb waits at the nearest hour, and a key starts there.
    expect((slider() as unknown as { value: string }).value).toBe("40");
    await page.send("keydown", slider(), { key: "ArrowRight" });
    expect(shown()).toBe(hourWords(times[41]!));
  });

  it("GivenAScrolledChart_WhenTapped_ThenTheHourUnderTheFingerIsPinned", async () => {
    await swipe(300, 100);
    await glide();
    await tap(100);
    expect(shown()).toBe(hourWords(times[60]!));
    expect(isPinned()).toBe(true);
    // And a tap on the marker there releases it.
    await tap(104);
    expect(isPinned()).toBe(false);
  });

  it("GivenAFastSwipe_WhenItLifts_ThenTheChartsGlideOnAndATapStopsThemAndPinsNothing", async () => {
    await finger("pointerdown", 300);
    await finger("pointermove", 290);
    clock += 16;
    await finger("pointermove", 260);
    clock += 16;
    await finger("pointermove", 230);
    clock += 1;
    await finger("pointerup", 230);
    await glide(5);
    const moving = first();
    expect(moving).toBeGreaterThan(60 / PER_HOUR);
    await tap(200);
    await glide();
    expect(first()).toBe(moving);
    expect(shown()).toBe(hourWords(times[20]!));
    expect(isPinned()).toBe(false);
  });

  it("GivenThePageTakesTheFinger_WhenItScrolls_ThenTheChartsGoBackWhereTheyWere", async () => {
    await finger("pointerdown", 300);
    await finger("pointermove", 290);
    await finger("pointermove", 270, 20);
    await finger("pointercancel", 270, 60);
    await glide();
    expect(first()).toBe(0);
    await finger("pointerdown", 300);
    await finger("pointermove", 302, 60);
    await finger("pointercancel", 302, 60);
    expect(frames).toHaveLength(0);
    expect(shown()).toBe(hourWords(times[20]!));
  });

  it("GivenTheSlider_WhenItIsLeftAtTheLastHourShown_ThenTheNextDayComesIn", async () => {
    await page.send("input", Object.assign(slider(), { value: "71" }));
    expect(first()).toBe(0);
    // The browser's own "change", which the stand-in doesn't send.
    const change = slider().listeners.find((l) => l.type === "change")!;
    await act(async () => change.listener({} as never));
    expect(first()).toBe(24);
    expect(shown()).toBe(hourWords(times[71]!));
  });

  it("GivenAnotherRange_WhenChosen_ThenAChosenTimeOnTheScreenStaysOnIt", async () => {
    await page.send("keydown", slider(), { key: "End" });
    expect(first()).toBe(264);
    await page.press(range("14"));
    expect([first(), withClass("chart-track").length]).toEqual([0, 0]);
    await page.press(range("3"));
    expect(first()).toBe(264);
    expect(shown()).toBe(hourWords(times[335]!));
  });

  it("GivenAPinOnDayTen_WhenThePhoneTurnsAndBack_ThenThePinAndItsDayStay", async () => {
    for (let i = 0; i < 3; i += 1) {
      await swipe(350, 30);
      await glide();
    }
    await tap(150);
    const pinned = shown();
    const left = first();
    expect(pinned).toContain("January 10");
    await turn("landscape");
    expect([shown(), isPinned(), chosenDays(), max()]).toEqual([pinned, true, "14", 335]);
    await turn("portrait");
    expect([shown(), isPinned(), chosenDays(), first()]).toEqual([pinned, true, "3", left]);
  });

  it("GivenADayFromOverview_WhenThePhoneTurns_ThenTheRangeHoldsIt", async () => {
    await act(async () => page.root.render(null));
    await act(async () => page.root.render(field({ day: "2027-01-10", start: 9 * 24 + 15 })));
    const day = shown();
    await turn("landscape");
    expect([shown(), chosenDays(), max()]).toEqual([day, "14", 335]);
    // A range chosen now is the reader's, and replaces the widened one.
    await page.press(range("3"));
    expect([chosenDays(), max()]).toEqual(["3", 71]);
  });

  it("GivenAChosenTimeInTheFirstWeek_WhenThePhoneTurns_ThenTheRangeIsSevenDays", async () => {
    await turn("landscape");
    expect([shown(), chosenDays(), max()]).toEqual([hourWords(times[20]!), "7", 167]);
  });

  it("GivenAScrolledChart_WhenTheForecastReloadsADayLater_ThenTheSameHoursStayOnScreen", async () => {
    await swipe(350, 30);
    await glide();
    const left = first();
    expect(left).toBe(320 / PER_HOUR);
    const later = buildForecastView(fourteenDays(2), new Date("2027-01-02T12:00:00Z"));
    expect(later.hourly.times[left - 24]).toBe(times[left]);
    await act(async () => page.root.render(field({ forecast: later })));
    expect(first()).toBe(left - 24);
  });
});
