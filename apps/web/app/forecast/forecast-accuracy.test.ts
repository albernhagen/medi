import { describe, expect, it, vi } from "vitest";
import {
  BC_ATTRIBUTION,
  accuracyView,
  leanText,
  accuracyEnabled,
  lookUpAccuracy,
  periodText,
  waterText,
  type ApiForecastAccuracy,
  type ApiModelScore,
} from "./forecast-accuracy";
import type { ForecastState } from "./forecast";
import { sampleForecast } from "./sample";

const station = {
  network: "SNOTEL" as const,
  id: "713",
  name: "Red Mountain Pass",
  elevation: 11060,
  distance: 0.5,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
};

const score = (change: Partial<ApiModelScore> = {}): ApiModelScore => ({
  model: "NcepNbmConus",
  name: "NBM",
  days: 52,
  meanError: 0.02,
  meanAbsoluteError: 0.11,
  ...change,
});

const accuracy = (models: ApiModelScore[]): ApiForecastAccuracy => ({
  station,
  from: "2026-10-30",
  to: "2026-12-28",
  models,
});

const ready = (countryCode: string, province?: string): ForecastState => {
  const forecast = sampleForecast();
  return {
    status: "ready",
    input: { latitude: "37.8989", longitude: "-107.7128" },
    forecast: {
      ...forecast,
      point: { ...forecast.point, countryCode, state: province ?? forecast.point.state },
    },
  };
};

describe("lookUpAccuracy", () => {
  it("GivenAUsPoint_ThenAsksTheSourceForThePoint", async () => {
    const getForecastAccuracy = vi.fn(async () => ({ ok: false, failure: "unavailable" }) as const);
    await lookUpAccuracy(ready("us"), { getForecastAccuracy }, true);
    expect(getForecastAccuracy).toHaveBeenCalledWith({ latitude: 37.8989, longitude: -107.7128 });
  });

  it("GivenACanadianPoint_ThenMakesNoCall", async () => {
    const getForecastAccuracy = vi.fn();
    expect(await lookUpAccuracy(ready("ca"), { getForecastAccuracy }, true)).toBeNull();
    expect(getForecastAccuracy).not.toHaveBeenCalled();
  });

  it("GivenABritishColumbiaPoint_ThenAsksTheSource", async () => {
    const getForecastAccuracy = vi.fn(async () => ({ ok: false, failure: "no_station" }) as const);
    const got = await lookUpAccuracy(
      ready("CA", "British Columbia"),
      { getForecastAccuracy },
      true,
    );
    expect(got).toEqual({ ok: false, failure: "no_station" });
    expect(getForecastAccuracy).toHaveBeenCalledOnce();
  });

  it("GivenAnAlbertaPoint_ThenNotCoveredWithNoCall", async () => {
    const getForecastAccuracy = vi.fn();
    expect(await lookUpAccuracy(ready("ca", "Alberta"), { getForecastAccuracy }, true)).toEqual({
      ok: false,
      failure: "not_covered",
    });
    expect(getForecastAccuracy).not.toHaveBeenCalled();
    // Switched off, Alberta has no section either.
    expect(await lookUpAccuracy(ready("ca", "Alberta"), { getForecastAccuracy }, false)).toBeNull();
  });

  it("GivenTheSectionIsSwitchedOff_ThenMakesNoCall", async () => {
    const getForecastAccuracy = vi.fn();
    expect(await lookUpAccuracy(ready("us"), { getForecastAccuracy }, false)).toBeNull();
    expect(getForecastAccuracy).not.toHaveBeenCalled();
  });

  it("GivenTheSetting_ThenOnlyTrueSwitchesItOn", () => {
    expect(accuracyEnabled({ MEDI_ACCURACY_ENABLED: "true" })).toBe(true);
    expect(accuracyEnabled({ MEDI_ACCURACY_ENABLED: "1" })).toBe(false);
    expect(accuracyEnabled({})).toBe(false);
  });
});

describe("accuracyView", () => {
  it("GivenABritishColumbiaStation_ThenNamesItsNetworkAndCarriesTheLicence", () => {
    const view = accuracyView(
      {
        ...accuracy([score()]),
        station: { ...station, name: "Mount Abbott", network: "BC snow station" },
      },
      11122,
    );
    expect(view.kind === "table" && view.station).toBe("Mount Abbott, a BC snow station");
    expect(view.kind === "table" && view.attribution).toBe(BC_ATTRIBUTION);
  });

  it("GivenScoredModels_ThenOneRowEachSmallestMissFirst", () => {
    const view = accuracyView(
      accuracy([
        score({ model: "GfsSeamless", name: "GFS", meanAbsoluteError: 0.2, meanError: -0.034 }),
        score(),
        score({ model: "EcmwIfs", name: "ECMWF", meanAbsoluteError: 0.15, meanError: 0.001 }),
      ]),
      11122,
    );
    expect(view).toEqual({
      kind: "table",
      station: "Red Mountain Pass SNOTEL",
      where: "0.5 miles away at 11,060 ft, 62 ft below this point",
      url: station.url,
      period: "Oct 30 to Dec 28",
      attribution: null,
      rows: [
        {
          id: "NcepNbmConus",
          name: "NBM",
          miss: "0.11″",
          lean: "Too much by 0.02″",
          days: "52",
        },
        { id: "EcmwIfs", name: "ECMWF", miss: "0.15″", lean: "About right", days: "52" },
        {
          id: "GfsSeamless",
          name: "GFS",
          miss: "0.20″",
          lean: "Too little by 0.03″",
          days: "52",
        },
      ],
    });
  });

  it("GivenAModelWithTooFewDays_ThenItHasNoRow", () => {
    const view = accuracyView(
      accuracy([score(), score({ model: "NcepRrfsConus", name: "RRFS", days: 13 })]),
      11000,
    );
    expect(view.kind === "table" && view.rows.map((r) => r.name)).toEqual(["NBM"]);
  });

  it("GivenNoModelWithEnoughDays_ThenNotEnoughData", () => {
    expect(accuracyView(accuracy([score({ days: 5 })]), 11000)).toEqual({
      kind: "not_enough_data",
      station: "Red Mountain Pass SNOTEL",
    });
    expect(accuracyView(accuracy([]), 11000).kind).toBe("not_enough_data");
  });
});

describe("words", () => {
  it("GivenWater_ThenTwoDecimalInches", () => {
    expect(waterText(0.1)).toBe("0.10″");
    expect(waterText(1.234)).toBe("1.23″");
  });

  it("GivenALean_ThenSaysTooMuchTooLittleOrAboutRight", () => {
    expect(leanText(0.004)).toBe("About right");
    expect(leanText(-0.004)).toBe("About right");
    expect(leanText(0.05)).toBe("Too much by 0.05″");
    expect(leanText(-0.126)).toBe("Too little by 0.13″");
  });

  it("GivenAPeriod_ThenItsDaysInWords", () => {
    expect(periodText("2026-10-30", "2026-12-28")).toBe("Oct 30 to Dec 28");
  });
});
