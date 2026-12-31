import { describe, expect, it } from "vitest";
import { createMediApiClient } from "../lib/medi-api-client";
import { getMe } from "../lib/auth-client";
import { localDate } from "../app/forecast/day-strip";
import { answer, movedToNow, RED_MOUNTAIN_PASS, ROGERS_PASS } from "./stand-in-api";

const baseUrl = "http://stand-in";

/** The web app's own API client, on the stand-in's answers. */
const clientAt = (now: Date) => {
  const fetch = async (url: string) => {
    const body = answer(new URL(url), now);
    return new Response(JSON.stringify(body ?? {}), { status: body === undefined ? 404 : 200 });
  };
  return { fetch, api: createMediApiClient({ baseUrl, token: "e2e", fetch }) };
};

// The end of a year, a leap day, midsummer, the day the clocks go back and the first day of a snow
// season: the answers must read on any day the tests run.
const DAYS = [
  "2026-12-31T18:00:00Z",
  "2028-02-29T07:30:00Z",
  "2027-07-15T03:00:00Z",
  "2026-11-01T12:00:00Z",
  "2027-10-01T15:00:00Z",
];

describe.each(DAYS)("the stand-in API on %s", (day) => {
  const now = new Date(day);
  const { api, fetch } = clientAt(now);

  it("GivenAnySession_WhenAsked_ThenTheUserTheAreasAndTheZonesRead", async () => {
    expect((await getMe("e2e", { baseUrl, fetch })).kind).toBe("signed-in");
    expect(await api.listAreas()).toMatchObject({ ok: true, areas: [{}, {}] });
    expect(await api.getAvalancheZones()).toMatchObject({ ok: true });
  });

  it.each([
    [RED_MOUNTAIN_PASS, "America/Denver"],
    [ROGERS_PASS, "America/Vancouver"],
  ])("Given $id_WhenEachRouteIsAsked_ThenTheWebAppReadsIt", async (area, zone) => {
    const answers = {
      forecast: await api.getWeatherForecast(area),
      probabilities: await api.getWeatherProbabilities(area),
      avalanche: await api.getAvalancheForecast(area),
      season: await api.getSnowSeason(area),
      stations: await api.getNearbyStations(area),
      places: await api.getNearbyPlaces(area),
      glance: await api.getAreaGlance(area.id),
      summary: await api.getAreaSummary(area.id),
      video: await api.getAreaVideoSummary(area.id),
      ...(area === ROGERS_PASS
        ? { town: await api.getTownForecast(area), reports: await api.getPublicReports(area) }
        : {
            discussion: await api.getForecastDiscussion(area),
            caic: await api.getCaicDiscussion(area),
          }),
    };
    for (const [route, result] of Object.entries(answers)) {
      expect(result, route).toMatchObject({ ok: true });
    }
    const { forecast, probabilities } = answers;
    if (!forecast.ok || !probabilities.ok) throw new Error("no forecast");
    const today = localDate(now, zone);
    expect(forecast.forecast.hourly.times).toHaveLength(14 * 24);
    expect(forecast.forecast.hourly.times[0]).toMatch(new RegExp(`^${today}T00:00:00-0[678]:00$`));
    expect(forecast.forecast.daily.dates[0]).toBe(today);
    expect(probabilities.probabilities.times).toEqual(forecast.forecast.hourly.times);
  });
});

describe("answer", () => {
  it("GivenARouteOrPointTheTestsDontOpen_ThenNothing", () => {
    const now = new Date();
    expect(answer(new URL("/places/search?q=alta", baseUrl), now)).toBeUndefined();
    expect(answer(new URL("/weather/forecast?latitude=1&longitude=1", baseUrl), now)).toBe(
      undefined,
    );
    expect(answer(new URL("/areas/red-mountain-pass/elevations", baseUrl), now)).toBeUndefined();
  });
});

describe("movedToNow", () => {
  it("GivenASample_WhenMoved_ThenTimesAndDatesMoveAndOtherTextStays", () => {
    const sample = { at: "2026-02-19T23:30:00+00:00", day: "2026-02-20", text: "Since 2026-02-19" };
    const moved = movedToNow(
      sample,
      "2026-02-20T00:00:00Z",
      new Date("2026-03-02T00:00:00Z"),
      "UTC",
    );
    expect(moved).toEqual({
      at: "2026-03-01T23:30:00.000Z",
      day: "2026-03-02",
      text: "Since 2026-02-19",
    });
  });
});
