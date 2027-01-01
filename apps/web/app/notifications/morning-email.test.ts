import { describe, expect, it, vi } from "vitest";
import {
  MORNING_EMAIL_MESSAGES,
  readMorningEmail,
  saveMorningEmail,
  scheduleNote,
  SEND_TIMES,
  timeLabel,
  waitTimes,
  withSendAt,
  type MorningEmail,
  type MorningEmailResult,
  type SetMorningEmailResult,
} from "./morning-email";

const settings: MorningEmail = {
  sendAt: "06:00",
  timeZone: "America/Denver",
  waitUntil: "07:30",
};
const noWait = { ...settings, waitUntil: "06:00" };

describe("the times on offer", () => {
  it("GivenTheApisLimits_ThenTheListsHoldEveryQuarterHourInThem", () => {
    expect(SEND_TIMES).toHaveLength(25);
    expect([SEND_TIMES[0], SEND_TIMES[1], SEND_TIMES.at(-1)]).toEqual(["04:00", "04:15", "10:00"]);
    const waits = waitTimes("10:00");
    expect([waits[0], waits.at(-1), waits.length]).toEqual(["10:15", "14:00", 16]);
  });

  it.each([
    ["04:00", "4:00 AM"],
    ["12:30", "12:30 PM"],
    ["13:45", "1:45 PM"],
  ])("Given %s_ThenItReads %s", (time, label) => {
    expect(timeLabel(time)).toBe(label);
  });

  it.each([
    ["don't wait stays so", noWait, "08:00", "08:00"],
    ["a wait still in range stays", settings, "07:00", "07:30"],
    ["a wait before the new time moves up to it", settings, "08:00", "08:00"],
    ["a wait over 4 hours moves to 4 hours", { ...settings, waitUntil: "10:00" }, "05:00", "09:00"],
  ])("GivenAnotherSendTime_Then %s", (_name, from, sendAt, waitUntil) => {
    const next = withSendAt(from, sendAt);
    expect(next).toEqual({ sendAt, timeZone: "America/Denver", waitUntil });
    expect(readMorningEmail(next)).toEqual(next);
  });
});

describe("readMorningEmail", () => {
  it("GivenSettingsInRange_ThenKeepsThemAndNothingElse", () => {
    expect(readMorningEmail({ ...settings, extra: 1 })).toEqual(settings);
  });

  it.each([
    [null],
    [{}],
    [{ ...settings, sendAt: "03:45" }],
    [{ ...settings, sendAt: "06:10" }],
    [{ ...settings, waitUntil: "05:45" }],
    [{ ...settings, waitUntil: "10:15" }],
    [{ ...settings, timeZone: "" }],
    [{ ...settings, timeZone: "x".repeat(65) }],
  ])("Given %j_ThenNull", (value) => {
    expect(readMorningEmail(value)).toBeNull();
  });
});

describe("saveMorningEmail", () => {
  const source = (set: SetMorningEmailResult, get: MorningEmailResult = { ok: false }) => ({
    setMorningEmail: vi.fn(async () => set),
    getMorningEmail: vi.fn(async () => get),
  });

  it("GivenItIsSaved_ThenAnswersWithWhatTheApiHolds", async () => {
    const api = source({ ok: true, settings: noWait });
    expect(await saveMorningEmail(settings, api)).toEqual({ status: "saved", settings: noWait });
    expect(api.getMorningEmail).not.toHaveBeenCalled();
  });

  it("GivenSettingsThePageNeverOffers_ThenNothingIsSent", async () => {
    const api = source({ ok: true, settings });
    const outcome = await saveMorningEmail({ ...settings, sendAt: "03:00" }, api);
    expect(outcome.status).toBe("failed");
    expect(api.setMorningEmail).not.toHaveBeenCalled();
  });

  it("GivenNoClearAnswer_ThenReadsThemAgainToSayWhatIsSaved", async () => {
    const gone = { ok: false, failure: "unavailable" } as const;
    expect(await saveMorningEmail(settings, source(gone, { ok: true, settings }))).toEqual({
      status: "saved",
      settings,
    });
    expect(await saveMorningEmail(settings, source(gone, { ok: true, settings: noWait }))).toEqual({
      status: "failed",
      message: MORNING_EMAIL_MESSAGES.failed,
      settings: noWait,
    });
    expect(await saveMorningEmail(settings, source(gone))).toEqual({
      status: "failed",
      message: MORNING_EMAIL_MESSAGES.unconfirmed,
      settings: null,
    });
  });

  it("GivenARefusalOrTheRateLimit_ThenSaysWhich", async () => {
    expect(
      await saveMorningEmail(settings, source({ ok: false, failure: "refused" })),
    ).toMatchObject({ message: MORNING_EMAIL_MESSAGES.refused });
    const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 } as const;
    expect(await saveMorningEmail(settings, source(limited))).toMatchObject({
      message: expect.stringContaining("Try again in 40 seconds"),
    });
  });
});

describe("scheduleNote", () => {
  // 06:00 in London is 11 PM in Denver, 6 and a half hours before the first run: it never goes out.
  it("GivenARunOnlyInTheMorning_ThenSaysOnlyATimeWithin6HoursBeforeItGoesOut", () => {
    const note = scheduleNote({});
    expect(note).toContain("A send time up to 6 hours before 5:30 AM in Denver goes out at 5:30.");
    expect(note).toContain("Any other send time outside those hours gets no email yet");
  });

  it("GivenTheScheduleRunsAllDay_ThenThereIsNothingToSay", () => {
    expect(scheduleNote({ MEDI_DIGEST_SCHEDULE_ALLDAY: "true" })).toBeNull();
    for (const value of [undefined, "", "false"]) {
      expect(scheduleNote({ MEDI_DIGEST_SCHEDULE_ALLDAY: value })).toContain(
        "only from 5:30 to 7:30 AM Denver time",
      );
    }
  });
});
