import { describe, expect, it, vi } from "vitest";
import {
  choicesInWords,
  readAlertChoices,
  SAVE_MESSAGES,
  saveChoices,
  saveChoicesForAll,
  type AlertChoices,
  type AlertChoicesSource,
} from "./alerts";

/** The API's defaults. */
const defaults: AlertChoices = {
  daily: { email: true, phone: false },
  danger: { email: false, phone: true, level: 4 },
  avalancheWarning: { email: false, phone: true },
  newForecast: { email: false, phone: false },
  snow: { email: false, phone: false, inches: 6 },
  weatherWarning: { email: false, phone: false },
  newVideo: { email: true, phone: false },
  forecastAfterEmail: { email: true, phone: false },
};
const none: AlertChoices = {
  ...defaults,
  daily: { email: false, phone: false },
  danger: { email: false, phone: false, level: 4 },
  avalancheWarning: { email: false, phone: false },
  newVideo: { email: false, phone: false },
  forecastAfterEmail: { email: false, phone: false },
};

describe("choicesInWords", () => {
  it("GivenTheDefaults_ThenNamesEachWayWithItsAlertsAndTheDangerLevel", () => {
    expect(choicesInWords(defaults)).toBe(
      "Email: morning summary, late avalanche forecasts, new Chris Tomer videos. Phone: danger 4 High or above, avalanche warnings",
    );
  });

  it("GivenEveryAlertByEmailOnly_ThenListsThemAndLeavesPhoneOut", () => {
    const on = { email: true, phone: false };
    const all: AlertChoices = {
      daily: on,
      danger: { ...on, level: 5 },
      avalancheWarning: on,
      newForecast: on,
      snow: { ...on, inches: 12 },
      weatherWarning: on,
      newVideo: on,
      forecastAfterEmail: on,
    };
    expect(choicesInWords(all)).toBe(
      "Email: morning summary, danger 5 Extreme, avalanche warnings, new avalanche forecasts, late avalanche forecasts, 12″ or more of snow in 24 hours, weather warnings, new Chris Tomer videos",
    );
  });

  it("GivenAnAccountOnMetric_ThenTheSavedInchesReadInCentimetres (MEDI-901)", () => {
    const snow = { email: true, phone: false, inches: 6 };
    expect(choicesInWords({ ...none, snow }, "metric")).toBe(
      "Email: 15 cm or more of snow in 24 hours",
    );
  });

  it("GivenNothingOn_ThenSaysNoAlerts", () => {
    expect(choicesInWords(none)).toBe("No alerts");
  });
});

describe("readAlertChoices", () => {
  it("GivenEveryAlert_ThenKeepsThemAndDropsAnythingElse", () => {
    const more = {
      ...defaults,
      newer: { email: true, phone: true },
      daily: { ...defaults.daily, x: 1 },
    };
    expect(readAlertChoices(more)).toEqual(defaults);
  });

  it.each([
    ["nothing", undefined],
    ["null", null],
    ["a missing alert", { ...defaults, snow: undefined }],
    ["a switch that is not true or false", { ...defaults, daily: { email: "yes", phone: false } }],
    ["a level under 3", { ...defaults, danger: { ...defaults.danger, level: 2 } }],
    ["a level in text", { ...defaults, danger: { ...defaults.danger, level: "4" } }],
    ["no snow", { ...defaults, snow: { ...defaults.snow, inches: 0 } }],
    ["too much snow", { ...defaults, snow: { ...defaults.snow, inches: 37 } }],
    ["a part of an inch", { ...defaults, snow: { ...defaults.snow, inches: 3.5 } }],
  ])("Given %s_ThenNull", (_name, value) => {
    expect(readAlertChoices(value)).toBeNull();
  });
});

const source = (parts: Partial<AlertChoicesSource>): AlertChoicesSource => ({
  getAlertChoices: vi.fn(async () => ({ ok: false }) as const),
  setAlertChoices: vi.fn(async () => ({ ok: false, failure: "unavailable" }) as const),
  setAllAlertChoices: vi.fn(async () => ({ ok: false }) as const),
  ...parts,
});
const reads = (...entries: [string, AlertChoices][]) => ({
  getAlertChoices: vi.fn(async () => ({ ok: true, choices: new Map(entries) }) as const),
});
const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 } as const;

describe("saveChoices", () => {
  it("GivenTheApiSaves_ThenAnswersWithWhatItSavedAndReadsNothing", async () => {
    const api = source({
      setAlertChoices: vi.fn(async () => ({ ok: true, choices: none }) as const),
    });
    expect(await saveChoices("a1", none, api)).toEqual({
      status: "saved",
      choices: new Map([["a1", none]]),
    });
    expect(api.setAlertChoices).toHaveBeenCalledWith("a1", none);
    expect(api.getAlertChoices).not.toHaveBeenCalled();
  });

  it("GivenNoClearAnswer_ThenReadsTheChoicesAgainAndSaysItDidntSaveWithTheRealOnes", async () => {
    const choices = new Map([["a1", defaults]]);
    expect(await saveChoices("a1", none, source(reads(["a1", defaults])))).toEqual({
      status: "failed",
      message: SAVE_MESSAGES.failed,
      choices,
    });
  });

  it("GivenNoClearAnswerButTheChoicesAreThere_ThenItSaved", async () => {
    const outcome = await saveChoices("a1", none, source(reads(["a1", none], ["a2", defaults])));
    expect(outcome.status).toBe("saved");
  });

  it("GivenNeitherAnswers_ThenSaysItCouldntConfirm", async () => {
    expect(await saveChoices("a1", none, source({}))).toEqual({
      status: "failed",
      message: SAVE_MESSAGES.unconfirmed,
      choices: new Map(),
    });
  });

  it("GivenTheRateLimit_ThenSaysWhenToTryAgainAndSendsNothingMore", async () => {
    const api = source({ setAlertChoices: async () => limited });
    const outcome = await saveChoices("a1", none, api);
    expect(outcome.status === "failed" && outcome.message).toMatch(
      /^That didn't save\. .*Try again in 40 seconds\.$/,
    );
    expect(api.getAlertChoices).not.toHaveBeenCalled();
  });

  it("GivenTheAreaIsGone_ThenSaysItWasDeleted", async () => {
    const api = source({ setAlertChoices: async () => ({ ok: false, failure: "not_found" }) });
    expect(await saveChoices("a1", none, api)).toMatchObject({ message: SAVE_MESSAGES.gone });
  });

  it.each([
    ["an id with a path in it", "../invites", none],
    ["an id that is not text", 7, none],
    ["choices with an alert missing", "a1", { daily: none.daily }],
  ])("Given %s_FromTheBrowser_ThenNothingReachesTheApi", async (_name, id, choices) => {
    const api = source({});
    expect((await saveChoices(id, choices, api)).status).toBe("failed");
    expect(api.setAlertChoices).not.toHaveBeenCalled();
  });
});

describe("saveChoicesForAll", () => {
  it("GivenTheApiSaves_ThenAnswersWithEveryArea", async () => {
    const choices = new Map([
      ["a1", none],
      ["a2", none],
    ]);
    const api = source({ setAllAlertChoices: async () => ({ ok: true, choices }) });
    expect(await saveChoicesForAll(none, api)).toEqual({ status: "saved", choices });
  });

  it("GivenNoClearAnswerAndOneAreaStillDiffers_ThenItDidntSave", async () => {
    const api = source(reads(["a1", none], ["a2", defaults]));
    expect(await saveChoicesForAll(none, api)).toMatchObject({
      status: "failed",
      message: SAVE_MESSAGES.failed,
    });
  });

  it("GivenTheRateLimit_ThenSaysWhenToTryAgain", async () => {
    const outcome = await saveChoicesForAll(
      none,
      source({ setAllAlertChoices: async () => limited }),
    );
    expect(outcome.status === "failed" && outcome.message).toContain("Try again in 40 seconds.");
  });

  it("GivenOddChoicesFromTheBrowser_ThenNothingReachesTheApi", async () => {
    const api = source({});
    expect((await saveChoicesForAll({}, api)).status).toBe("failed");
    expect(api.setAllAlertChoices).not.toHaveBeenCalled();
  });
});
