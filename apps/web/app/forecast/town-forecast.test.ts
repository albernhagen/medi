import { describe, expect, it, vi } from "vitest";
import { toApiTownForecast } from "../../lib/medi-api-client";
import type { ForecastState } from "./forecast";
import { sampleForecast, sampleTownForecastBody } from "./sample";
import {
  alertsShown,
  alertTypeLabel,
  isCanadian,
  lookUpTownForecast,
  milesText,
  townShown,
  type TownForecastResult,
} from "./town-forecast";

const input = { latitude: "51.3", longitude: "-117.52" };
const readyIn = (countryCode: string): ForecastState => {
  const f = sampleForecast();
  return { status: "ready", input, forecast: { ...f, point: { ...f.point, countryCode } } };
};
const answered = (): TownForecastResult => ({
  ok: true,
  townForecast: toApiTownForecast(sampleTownForecastBody())!,
});

describe("lookUpTownForecast", () => {
  it("GivenACanadianForecast_WhenLookingUp_ThenAsksForTheTypedPoint", async () => {
    const getTownForecast = vi.fn(() => Promise.resolve(answered()));
    expect(await lookUpTownForecast(readyIn("ca"), { getTownForecast })).toEqual(answered());
    expect(getTownForecast).toHaveBeenCalledWith({ latitude: 51.3, longitude: -117.52 });
  });

  it.each<[string, ForecastState]>([
    ["a US forecast", readyIn("US")],
    ["a forecast with no country", readyIn("")],
    ["a failed forecast", { status: "failed", input, failure: "unavailable" }],
    ["the form", { status: "form", input, errors: {} }],
  ])("GivenNotACanadianPoint_When%sIsShown_ThenNeverCallsTheRoute", async (_name, state) => {
    const getTownForecast = vi.fn(() => Promise.resolve(answered()));
    expect(await lookUpTownForecast(state, { getTownForecast })).toBeNull();
    expect(getTownForecast).not.toHaveBeenCalled();
    expect(isCanadian(state)).toBe(false);
  });
});

describe("what the page shows", () => {
  it("GivenBothParts_WhenShown_ThenTheTownAndItsAlerts", () => {
    const result = answered();
    expect(townShown(result)).toMatchObject({ kind: "town", town: { name: "Revelstoke" } });
    expect(alertsShown(result)).toMatchObject({ kind: "alerts", items: [{ type: "warning" }] });
  });

  it("GivenNoAlerts_WhenShown_ThenNothing", () => {
    const body = sampleTownForecastBody();
    const result: TownForecastResult = {
      ok: true,
      townForecast: toApiTownForecast({ ...body, alerts: { status: "ok", items: [] } })!,
    };
    expect(alertsShown(result)).toBeNull();
  });

  it("GivenTheAlertLookupFailed_WhenShown_ThenSaysFailedNeverNoAlerts", () => {
    const body = sampleTownForecastBody();
    const result: TownForecastResult = {
      ok: true,
      townForecast: toApiTownForecast({ ...body, alerts: { status: "failed", error: "x" } })!,
    };
    expect(alertsShown(result)).toEqual({ kind: "failed" });
    expect(townShown(result)?.kind).toBe("town");
  });

  it("GivenTheWholeCallFailed_WhenShown_ThenBothPartsSaySo", () => {
    const failed: TownForecastResult = { ok: false, failure: "unavailable" };
    expect(townShown(failed)).toEqual({ kind: "failed" });
    expect(alertsShown(failed)).toEqual({ kind: "failed" });
  });

  it("GivenTheApiDoesntCoverThePoint_WhenShown_ThenNothing", () => {
    const notCovered: TownForecastResult = { ok: false, failure: "not_covered" };
    expect(townShown(notCovered)).toBeNull();
    expect(alertsShown(notCovered)).toBeNull();
  });

  it.each([
    [51.5, "32 miles"],
    [1.6, "1 mile"],
    [0.4, "under 1 mile"],
    [2000, "1,243 miles"],
  ])("GivenADistanceOf%sKm_WhenWritten_ThenReads%s", (km, text) => {
    expect(milesText(km)).toBe(text);
  });

  it("GivenAnAlertType_WhenLabelled_ThenStartsWithACapital", () => {
    expect(alertTypeLabel("warning")).toBe("Warning");
    expect(alertTypeLabel("")).toBe("Alert");
  });
});
