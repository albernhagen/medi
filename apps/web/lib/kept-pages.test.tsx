import { act, cloneElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ratingsAreOver, zonesAt, type MapZone } from "../app/areas/areas-map";
import { mountOnFakeDom, type FakePage } from "../app/areas/fake-dom";
import { AreasTable } from "../app/areas/areas-table";
import { goodSnowReason } from "../app/areas/compare";
import {
  glanceAt,
  type ApiBandDangers,
  type ApiGlance,
  type GlanceAvalancheStatus,
} from "../app/areas/glance";
import type { AvalancheResult } from "../app/forecast/avalanche-forecast";
import { AiSummarySlot } from "../app/forecast/ai-summary";
import { AvalancheTop, ByDay, DangerChipSlot } from "../app/forecast/avalanche";
import { DangerSummary } from "../app/forecast/overview-view";
import { whileForecastValid } from "../app/forecast/while-valid";
import { daysSince, isOver, keptText } from "./kept-pages";
import { endKept, noteLoad } from "./kept-pages-browser";
import { AreasMark, ForecastMark } from "./kept-pages-mark";

// The kept pages' rules and what a kept page draws (MEDI-651). The service worker's own test is
// kept-pages-worker.test.ts.

const AT = Date.parse("2026-12-30T01:55:00Z");
const DENVER = { timeZone: "America/Denver" };
const HOUR = 60 * 60 * 1000;

describe("keptText", () => {
  const text = (hoursLater: number, slow = false) =>
    keptText({ at: AT, now: AT + hoursLater * HOUR, slow, what: "forecast", ...DENVER });

  it("GivenARecentPage_ThenSaysItsDayAndTimeInTheDevicesZone", () => {
    expect(text(1)).toBe("No connection. Showing the forecast loaded Tue 6:55 PM.");
  });
  it("GivenASlowNetwork_ThenDoesntSayThereIsNoConnection", () => {
    expect(text(1, true)).toBe("Slow connection. Showing the forecast loaded Tue 6:55 PM.");
  });
  it("GivenAPageFromLastWeek_ThenGivesTheDateToo", () => {
    expect(text(7 * 24)).toBe("No connection. Showing the forecast loaded Tue, Dec 29, 6:55 PM.");
  });
});

it("GivenARatingsEnd_ThenItIsOverFromThatMoment_AndAlwaysWithoutOne", () => {
  const end = new Date(AT).toISOString();
  expect([isOver(end, AT - 1), isOver(end, AT)]).toEqual([false, true]);
  expect([null, undefined, "", "soon"].map((until) => isOver(until, AT))).toEqual(
    Array(4).fill(true),
  );
});

it("GivenAZone_ThenItsMidnightsAreCounted_AndTheDevicesForOneMediCantRead", () => {
  const days = (hours: number, zone?: string) => daysSince(AT, AT + hours * HOUR, zone);
  // Loaded at 6:55 PM in Denver, and 5:55 PM in Los Angeles.
  expect([days(5, "America/Denver"), days(6, "America/Denver")]).toEqual([0, 1]);
  expect([days(6, "America/Los_Angeles"), days(7, "America/Los_Angeles")]).toEqual([0, 1]);
  expect([days(30, "America/Denver"), days(-24, "America/Denver")]).toEqual([2, -1]);
  expect(days(24, "Nowhere/Here")).toBe(1);
});

describe("glanceAt", () => {
  const result = (status: GlanceAvalancheStatus, expiresAt: string | null) => ({
    ok: true as const,
    glance: {
      rowDanger: 4,
      goodSnow: { reason: "6″ of snow" },
      weather: { status: "ok", days: [], timeZone: "America/Denver" },
      avalanche: {
        status,
        expiresAt,
        level: 4,
        day: "today",
        dayName: "",
        center: "",
        centerShortName: "CAIC",
        warning: true,
        today: { above: 4, near: 3, below: 2 },
        tomorrow: null,
        problems: ["Wind Slab"],
        issuedDate: "2026-12-28",
      },
    } as unknown as ApiGlance,
  });
  const end = new Date(AT).toISOString();

  it.each(["rated", "link_only", "summary", "no_rating", "early_season"] as const)(
    "GivenAKept %s Forecast_WhenItsTimeHasPassed_ThenNoRatingAndTheDayOfTheLast",
    (status) => {
      const { glance } = glanceAt(result(status, end), AT, AT - HOUR) as { glance: ApiGlance };
      expect(glance.rowDanger).toBeNull();
      expect(glance.avalanche).toMatchObject({
        status: "expired",
        level: null,
        today: null,
        problems: [],
        warning: false,
        issuedDate: "2026-12-28",
      });
    },
  );
  it("GivenItIsStillValid_OrThePageIsFromTheNetwork_ThenItStaysAsSent", () => {
    const sent = result("rated", end);
    expect(glanceAt(sent, AT - 1, AT - HOUR)).toBe(sent);
    expect(glanceAt(sent, null, null)).toBe(sent);
  });
  it("GivenNoForecastToEnd_ThenItStaysAsSent", () => {
    const sent = result("no_zone", null);
    expect(glanceAt(sent, AT, AT - HOUR)).toBe(sent);
  });

  /** Loaded at 6 PM on Monday and valid to 4:30 PM on Tuesday, as Colorado's are. */
  const LOADED = Date.parse("2026-12-29T01:00:00Z");
  const UNTIL = "2026-12-29T23:30:00Z";
  const evening = (
    today: ApiBandDangers | null,
    tomorrow: ApiBandDangers | null,
    level = 2,
  ): { ok: true; glance: ApiGlance } => {
    const { glance } = result("rated", UNTIL);
    const avalanche = { ...glance.avalanche, today, tomorrow, level, warning: false };
    const days = ["28", "29", "30"].map((day) => ({ date: `2026-12-${day}` }));
    const weather = { ...glance.weather, days } as ApiGlance["weather"];
    return { ok: true, glance: { ...glance, avalanche, weather, rowDanger: level } };
  };
  const all = (level: number): ApiBandDangers => ({ above: level, near: level, below: null });
  const tuesday = Date.parse("2026-12-29T15:00:00Z");

  it("GivenLowDangerAndGoodSnow_WhenTheForecastIsOver_ThenThereIsNoGoodSnowTag", () => {
    const sent = evening(all(1), all(2));
    expect(goodSnowReason(sent.glance)).toBe("6″ of snow");
    const later = glanceAt(sent, Date.parse(UNTIL), Date.parse(UNTIL) - HOUR);
    expect(later.ok && later.glance.avalanche.status).toBe("expired");
    expect(later.ok && goodSnowReason(later.glance)).toBeNull();
  });

  it("GivenAnEveningForecast_WhenOpenedTheNextMorning_ThenTomorrowsRatingIsTodays", () => {
    const { glance } = glanceAt(evening(null, all(4), 4), tuesday, LOADED) as { glance: ApiGlance };
    expect(glance.avalanche).toMatchObject({
      status: "rated",
      level: 4,
      day: "today",
      today: all(4),
      tomorrow: null,
      problems: ["Wind Slab"],
    });
    expect(glance).toMatchObject({ rowDanger: 4, goodSnow: null });
    expect(glance.weather.days.map(({ date }) => date)).toEqual(["2026-12-29", "2026-12-30"]);
  });

  it("GivenNoWeather_WhenItIsPastMidnightInTheAreaOnly_ThenTheAreasDayCounts", () => {
    // The weather has no zone at its daily limit. 12:30 AM on Tuesday in Colorado is 11:30 PM on Monday on
    // a phone on Pacific time.
    const sent = evening(all(3), all(4), 4);
    sent.glance.weather = { ...sent.glance.weather, status: "daily_limit", days: [], timeZone: "" };
    sent.glance.avalanche.timeZone = "America/Denver";
    const later = Date.parse("2026-12-29T07:30:00Z");
    const home = process.env.TZ;
    process.env.TZ = "America/Los_Angeles";
    try {
      expect(daysSince(LOADED, later)).toBe(0);
      const { glance } = glanceAt(sent, later, LOADED) as { glance: ApiGlance };
      expect(glance.avalanche).toMatchObject({ level: 4, today: all(4), tomorrow: null });
    } finally {
      if (home === undefined) delete process.env.TZ;
      else process.env.TZ = home;
    }
  });

  it.each([
    ["only the day that has passed was rated", tuesday, null],
    ["two days have passed", Date.parse("2026-12-30T15:00:00Z"), all(3)],
    ["the clock was set back", LOADED - 24 * HOUR, all(3)],
  ])(
    "GivenAForecastStillValid_WhenItIsLaterAnd %s_ThenNoOldRatingShows",
    (_name, now, tomorrow) => {
      const sent = evening(all(3), tomorrow, 3);
      sent.glance.avalanche.expiresAt = "2027-01-02T00:00:00Z";
      const { glance } = glanceAt(sent, now, LOADED) as { glance: ApiGlance };
      expect(glance.rowDanger).toBeNull();
      expect(glance.avalanche).toMatchObject({
        status: "no_rating",
        level: null,
        today: null,
        tomorrow: null,
        problems: [],
      });
    },
  );
});

it("GivenKeptZones_ThenOnlyARatingStillValidShows", () => {
  const zone = (validUntil: string | null): MapZone => ({
    id: "1",
    zone: "",
    center: "",
    danger: 3,
    validUntil,
    polygons: [],
  });
  const zones = {
    ok: true as const,
    sources: [],
    zones: [zone(new Date(AT + 1).toISOString()), zone(new Date(AT).toISOString()), zone(null)],
  };
  const shown = zonesAt(zones, AT, AT - 1);
  expect(shown.ok && shown.zones.map(({ danger }) => danger)).toEqual([3, null, null]);
  expect(zonesAt(zones, null, null)).toBe(zones);
  // Still valid, but it was for the day before.
  const nextDay = { ...zones, zones: [zone(new Date(AT + 48 * HOUR).toISOString())] };
  const later = zonesAt(nextDay, AT + 24 * HOUR, AT);
  expect(later.ok && later.zones[0]!.danger).toBeNull();

  expect(ratingsAreOver(zones, shown)).toBe(false);
  expect(ratingsAreOver(nextDay, later)).toBe(true);
  // Off-season, or with no zones, there was never a rating to be out of date.
  const unrated = { ...zones, zones: [{ ...zone(null), danger: null }] };
  const none = { ...zones, zones: [] };
  for (const sent of [unrated, none]) {
    expect(ratingsAreOver(sent, zonesAt(sent, AT, AT - 1))).toBe(false);
  }
});

describe("the mark the service worker reads", () => {
  const mark = async (...rows: boolean[]) =>
    renderToStaticMarkup(
      await AreasMark({
        glances: new Map(
          rows.map((ok, i) => [
            `a${i}`,
            Promise.resolve(ok ? { ok, glance: {} as ApiGlance } : { ok: false }),
          ]),
        ),
      }),
    );
  it("GivenAreas_ThenNamesEach_AndSaysWhenNoRowLoaded", async () => {
    expect(await mark(true, false)).toBe('<span hidden="" data-medi-keep="areas a0 a1"></span>');
    expect(await mark(false)).toBe('<span hidden="" data-medi-keep="areas-failed a0"></span>');
    expect(await mark()).toBe('<span hidden="" data-medi-keep="areas"></span>');
  });
  it("GivenAForecast_ThenNamesItsArea", () => {
    expect(renderToStaticMarkup(<ForecastMark areaId="a1" />)).toBe(
      '<span hidden="" data-medi-keep="forecast a1"></span>',
    );
  });
});

describe("a part that goes by the avalanche forecast", () => {
  const forecast = (hours: number) =>
    ({
      ok: true,
      forecast: {
        expired: false,
        expiresAt: new Date(AT + hours * HOUR).toISOString(),
        notices: [{ kind: "warning" }],
      },
    }) as unknown as AvalancheResult;
  let fake: FakePage | undefined;
  const dataset: Record<string, string> = {};

  /** Draws the part, with what the answer said when it was drawn. */
  async function draw(result: AvalancheResult) {
    const seen: AvalancheResult[] = [];
    const part = whileForecastValid(Promise.resolve(result), (answer) => {
      const n = seen.length;
      void answer.then((value) => (seen[n] = value!));
      seen.push(result);
      return <i>{`drawing ${n}`}</i>;
    });
    fake = await mountOnFakeDom();
    Object.assign(document, { documentElement: { dataset } });
    await act(async () => fake!.root.render(part));
    const text = () => fake!.container.textContent;
    const shown = () => {
      const drawn = seen[Number(/\d/.exec(text())![0])]!;
      return drawn.ok && drawn.forecast;
    };
    return { shown };
  }

  beforeEach(() => {
    vi.useFakeTimers({ now: AT, toFake: ["Date", "setInterval", "clearInterval"] });
    dataset.kept = String(AT - HOUR);
  });
  afterEach(async () => {
    await act(async () => fake?.root.unmount());
    fake = undefined;
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("GivenAKeptPagePastItsTime_ThenDrawsItAsOverWithNoWarning_UntilNewDataComes", async () => {
    const { shown } = await draw(forecast(-1));
    expect(shown()).toMatchObject({ expired: true, notices: [] });
    act(() => noteLoad("first"));
    expect(shown()).toMatchObject({ expired: true });
    act(() => noteLoad("second"));
    expect(shown()).toMatchObject({ expired: false });
    expect(dataset.kept).toBeUndefined();
  });

  it("GivenAKeptPageLeftOpen_WhenItsTimePasses_ThenItTurnsOver", async () => {
    const { shown } = await draw(forecast(1));
    expect(shown()).toMatchObject({ expired: false });
    await act(async () => vi.advanceTimersByTime(HOUR));
    expect(shown()).toMatchObject({ expired: true });
    act(() => endKept());
  });

  const draws = async (node: ReactNode) => {
    fake = await mountOnFakeDom();
    Object.assign(document, { documentElement: { dataset } });
    await act(async () => fake!.root.render(node));
    return fake.container;
  };

  it("GivenAKeptPage_WhenMidnightPassesInTheAreasZone_ThenNoDayIsCalledToday", async () => {
    const zone = "America/Denver";
    const at = { now: new Date(AT), zone };
    const rated = {
      ok: true,
      forecast: {
        kind: "forecast",
        expired: false,
        linkOnly: false,
        source: { name: "avalanche.org" },
        issuedAt: "2026-12-29T13:00:00Z",
        expiresAt: "2026-12-30T13:00:00Z",
        danger: [
          { day: "today", upper: { level: 4 }, middle: { level: 3 }, lower: { level: null } },
        ],
      },
    } as unknown as AvalancheResult;
    const chip = await (
      DangerChipSlot({ result: Promise.resolve(rated), ...at }).props.children as {
        type: (props: object) => Promise<ReactNode>;
      }
    ).type({ result: Promise.resolve(rated), ...at });
    const page = await draws(
      <>
        <b>Avalanche</b>
        {chip}
      </>,
    );
    expect(page.textContent).toBe("Avalanche, danger 4 High");
    await act(async () => vi.advanceTimersByTime(6 * HOUR));
    expect(page.textContent).toBe("Avalanche");
  });

  // Loaded at 6:55 PM on Tuesday in Colorado, and opened again the next morning, still valid.
  const DAYS = [
    ["today", "2026-12-29T13:00:00Z", "2026-12-30T16:00:00Z", "Today, Tue Dec 29"],
    ["tomorrow", "2026-12-29T23:30:00Z", "2026-12-30T23:30:00Z", "Tomorrow, Wed Dec 30"],
  ] as const;
  it.each(
    DAYS.flatMap((day) => (["AvalancheTop", "DangerSummary"] as const).map((v) => [...day, v])),
  )(
    "GivenAKeptForecastFor %s, issued %s to %s, headed %s, in %s_WhenMidnightPasses_ThenNoPartSaysTodayOrTomorrow",
    async (_day, issuedAt, expiresAt, heading, view) => {
      const zone = "America/Denver";
      const rated = {
        ok: true,
        forecast: {
          kind: "forecast",
          expired: false,
          linkOnly: false,
          source: { name: "avalanche.org" },
          center: { name: "CAIC" },
          zone: { id: "1", name: "" },
          issuedAt,
          expiresAt,
          forecastUrl: "https://avalanche.state.co.us/",
          bottomLine: "",
          message: "",
          notices: [],
          problems: [],
          danger: [
            { day: "today", upper: { level: 4 }, middle: { level: 3 }, lower: { level: null } },
          ],
        },
      } as unknown as AvalancheResult;
      const page = await draws(
        <ByDay
          result={rated}
          now={new Date(AT)}
          zone={zone}
          draw={(shown) =>
            view === "AvalancheTop" ? (
              <AvalancheTop shown={shown} zone={zone} />
            ) : (
              <DangerSummary shown={shown} zone={zone} canadian={false} query="" />
            )
          }
        />,
      );
      expect(page.textContent).toContain(heading);
      await act(async () => vi.advanceTimersByTime(12 * HOUR));
      const text = page.textContent;
      expect(text).toContain(heading.replace(/^\w+, /, ""));
      expect(text).toContain("High");
      // Neither a day's heading nor the line on when it was issued, whatever that says on the day.
      expect(text).toMatch(/(?<!, )Issued Tue, Dec 29/);
      expect(text).not.toMatch(/today|tomorrow|yesterday/i);
    },
  );

  it("GivenAKeptPage_WhenMidnightPassesInTheAreasZone_ThenTheAiSummaryIsGone", async () => {
    const slot = AiSummarySlot({
      part: "paragraph",
      areas: Promise.resolve({ ok: false }),
      point: { latitude: 37.9, longitude: -107.7 },
      avalanche: null,
      load: () => Promise.resolve({ ok: false }),
      now: new Date(AT),
      zone: "America/Denver",
    });
    // The summary loads on the server; here its words stand in for it.
    const page = await draws(cloneElement(slot, {}, "Rated Low or Moderate today"));
    expect(page.textContent).toBe("Rated Low or Moderate today");
    await act(async () => vi.advanceTimersByTime(6 * HOUR));
    expect(page.textContent).toBe("");
  });

  it("GivenAKeptAreasPage_WhenAnAreasElevationsAreOpened_ThenTheirRowsAreCheckedToo", async () => {
    const snow = { average: 4, likely: null, modelsSplit: false };
    const windows = { next24h: snow, next3d: snow, next7d: snow };
    const glance = {
      elevationFeet: 10318,
      weather: { status: "ok", days: [], ...windows },
      avalanche: {
        status: "no_zone",
        level: null,
        centerShortName: "",
        today: null,
        tomorrow: null,
      },
      station: null,
      elevations: [
        { label: "Pass", feet: 10318, ...windows },
        { label: "Ski line", feet: 12500, ...windows },
      ],
    } as unknown as ApiGlance;
    const area = {
      id: "a1",
      name: "Red Mountain Pass",
      latitude: 37.9,
      longitude: -107.7,
      placeName: "",
      createdAt: "",
    };
    const page = await draws(
      <AreasTable areas={[area]} glances={{ a1: Promise.resolve({ ok: true, glance }) }} />,
    );
    await fake!.press(page.all((n) => n.attributes.get("class") === "more-elevations")[0]!);
    const [body] = page.all((n) => n.nodeName === "tbody");
    const rows = body!.all((n) => n.nodeName === "tr");
    expect(rows.map((row) => row.attributes.get("class"))).toEqual([undefined, "area-elevation"]);
    // globals.css hides a kept page's rows without it.
    expect(rows.every((row) => row.attributes.has("data-checked"))).toBe(true);
  });

  it("GivenAPageFromTheNetwork_ThenDrawsWhatTheServerSent", async () => {
    delete dataset.kept;
    const { shown } = await draw(forecast(-1));
    expect(shown()).toMatchObject({ expired: false });
  });
});
