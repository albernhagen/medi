import { URL, URLSearchParams } from "node:url";
import { describe, expect, it } from "vitest";
import { createMediApiClient, SignedOutError } from "../lib/medi-api-client";
import { answerFor, movedToNow } from "./answers.mjs";

const US = { latitude: 37.8989, longitude: -107.7128 };
const CANADA = { latitude: 51.3012, longitude: -117.5203 };

/** The web app's own client, answered by the stand-in's rules at a set time, with no server. */
const clientAt = (now, token = "a-token") =>
  createMediApiClient({
    baseUrl: "http://stand-in",
    token,
    fetch: async (address, init) => {
      const { pathname, searchParams } = new URL(address);
      const { status, body } = answerFor(
        {
          path: pathname,
          query: searchParams,
          token: init.headers.authorization?.replace("Bearer ", ""),
        },
        new Date(now),
      );
      return new globalThis.Response(JSON.stringify(body), { status });
    },
  });

const NOW = "2027-01-15T19:00:00Z";

describe("the stand-in API's answers", () => {
  it.each([
    ["a winter day", NOW],
    ["just before midnight in Colorado", "2027-02-01T06:59:00Z"],
    ["the first day of a season", "2027-10-01T18:00:00Z"],
    ["the season's day with no reading", "2026-12-10T18:00:00Z"],
    ["summer time", "2028-07-04T18:00:00Z"],
  ])("Given %s_WhenThePagesAsk_ThenTheAppsOwnClientReadsEveryAnswer", async (_name, now) => {
    const client = clientAt(now);
    const { areas } = await client.listAreas();
    expect(areas.map((area) => area.name)).toEqual(["Red Mountain Pass", "Rogers Pass"]);
    expect([...(await client.getAlertChoices()).choices.keys()]).toEqual(areas.map((a) => a.id));
    expect((await client.getAvalancheZones()).ok).toBe(true);
    expect((await client.getPushKey()).ok).toBe(true);
    expect(await client.listDevices()).toEqual({ ok: true, devices: [] });
    for (const area of areas) {
      const results = await Promise.all([
        client.getAreaGlance(area.id),
        client.getAreaSummary(area.id),
        client.getAreaVideoSummary(area.id),
        client.getWeatherForecast(area),
        client.getWeatherProbabilities(area),
        client.getAvalancheForecast(area),
        client.getNearbyStations(area),
        client.getNearbyPlaces(area),
        client.getSnowSeason(area),
        client.getAvalancheActivity(area, 7),
        client.getAvalancheActivity(area, 30),
      ]);
      expect(results.map((result) => result.ok)).toEqual(results.map(() => true));
    }
    expect((await client.getForecastDiscussion(US)).ok).toBe(true);
    expect((await client.getCaicDiscussion(US)).ok).toBe(true);
    expect((await client.getPublicReports(CANADA)).reports.reports).toHaveLength(2);
    const { townForecast } = await client.getTownForecast(CANADA);
    expect([townForecast.town.status, townForecast.alerts.status]).toEqual(["ok", "ok"]);
  });

  it("GivenARecordingFromAnotherDay_WhenServed_ThenTheForecastAndChancesStartTodayAtThePoint", async () => {
    // 06:59 UTC on February 1 is still January 31 in Colorado.
    const client = clientAt("2027-02-01T06:59:00Z");
    const { forecast } = await client.getWeatherForecast(US);
    const { probabilities } = await client.getWeatherProbabilities(US);
    expect(forecast.hourly.times[0]).toBe("2027-01-31T00:00:00-07:00");
    expect(probabilities.times).toEqual(forecast.hourly.times);
    expect(probabilities.dates).toEqual(forecast.daily.dates);
  });

  it("GivenARecordedAvalancheForecast_WhenServedAtAnyHour_ThenItIsCurrent", async () => {
    for (const now of [NOW, "2027-01-15T05:30:00Z", "2027-01-15T23:45:00Z"]) {
      const { forecast } = await clientAt(now).getAvalancheForecast(CANADA);
      expect(Date.parse(forecast.issuedAt)).toBeLessThan(Date.parse(now));
      expect(Date.parse(forecast.expiresAt)).toBeGreaterThan(Date.parse(now));
    }
  });

  it("GivenTheCanadianPoint_WhenAskedForWeather_ThenNoUsOnlyModel", async () => {
    const { forecast } = await clientAt(NOW).getWeatherForecast(CANADA);
    expect(forecast.models.map((model) => model.name)).toEqual([
      "ECMWF",
      "AIFS",
      "GFS",
      "AIGFS",
      "GEM",
      "ICON",
    ]);
  });

  it("GivenNoToken_WhenAsked_ThenSignedOutLikeTheRealApi", async () => {
    await expect(clientAt(NOW, "").listAreas()).rejects.toBeInstanceOf(SignedOutError);
  });

  it("GivenAPlaceOrRouteWithNoFixture_WhenAsked_ThenNotFound", () => {
    const ask = (path, query = "") =>
      answerFor({ path, query: new URLSearchParams(query), token: "a-token" }).status;
    expect(ask("/weather/forecast", "latitude=1&longitude=1")).toBe(404);
    expect(ask("/areas/unknown/glance")).toBe(404);
    expect(ask("/not-a-route")).toBe(404);
  });
});

describe("movedToNow", () => {
  it("GivenDatesAndInstants_WhenMoved_ThenEachMovesAndOtherTextStays", () => {
    const recording = { recordedAt: "2026-12-28T18:00:00Z", timeZone: "America/Denver" };
    const value = {
      date: "2026-12-27",
      at: ["2026-12-28T06:00:00Z", null, 3],
      text: "Storm of 2026-12-27",
    };
    expect(movedToNow(value, recording, new Date("2026-12-31T20:00:00Z"))).toEqual({
      date: "2026-12-30",
      at: ["2026-12-31T08:00:00.000Z", null, 3],
      text: "Storm of 2026-12-27",
    });
  });
});
