import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { zonesAt, type MapZone } from "../app/areas/areas-map";
import { mountOnFakeDom, type FakePage } from "../app/areas/fake-dom";
import { glanceAt, type ApiGlance, type GlanceAvalancheStatus } from "../app/areas/glance";
import type { AvalancheResult } from "../app/forecast/avalanche-forecast";
import { whileForecastValid } from "../app/forecast/while-valid";
import { isOver, keptText } from "./kept-pages";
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

describe("glanceAt", () => {
  const result = (status: GlanceAvalancheStatus, expiresAt: string | null) => ({
    ok: true as const,
    glance: {
      rowDanger: 4,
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
      const { glance } = glanceAt(result(status, end), AT) as { glance: ApiGlance };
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
    expect(glanceAt(sent, AT - 1)).toBe(sent);
    expect(glanceAt(sent, null)).toBe(sent);
  });
  it("GivenNoForecastToEnd_ThenItStaysAsSent", () => {
    const sent = result("no_zone", null);
    expect(glanceAt(sent, AT)).toBe(sent);
  });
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
  const shown = zonesAt(zones, AT);
  expect(shown.ok && shown.zones.map(({ danger }) => danger)).toEqual([3, null, null]);
  expect(zonesAt(zones, null)).toBe(zones);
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

  it("GivenAPageFromTheNetwork_ThenDrawsWhatTheServerSent", async () => {
    delete dataset.kept;
    const { shown } = await draw(forecast(-1));
    expect(shown()).toMatchObject({ expired: false });
  });
});
