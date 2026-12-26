import { describe, expect, it, vi } from "vitest";
import type { AvalancheResult } from "./avalanche-forecast";
import {
  asksCaicDiscussion,
  caicShown,
  lookUpCaicDiscussion,
  type ApiRegionalDiscussion,
} from "./caic-discussion";
import type { ForecastState } from "./forecast";
import { sampleAvalancheBody } from "./sample";

const forecast = (centerId: string, sourceName = "avalanche.org") =>
  ({
    ok: true,
    forecast: {
      ...sampleAvalancheBody(),
      center: { id: centerId, name: "x", url: null },
      source: { name: sourceName, url: "https://avalanche.org/" },
    },
  }) as unknown as AvalancheResult;

const text: ApiRegionalDiscussion = {
  title: "Central Mountains",
  issuedAt: "2026-12-25T23:30:00Z",
  expiresAt: "2026-12-26T23:30:00Z",
  expired: false,
  content: "<p>Invented.</p>",
};

describe("asksCaicDiscussion", () => {
  it("GivenACaicForecast_ThenTrue", () => {
    expect(asksCaicDiscussion(forecast("CAIC"))).toBe(true);
  });
  it.each([
    ["another center", forecast("UAC")],
    ["a Canadian source", forecast("CAIC", "Avalanche Canada")],
    ["a failed forecast", { ok: false, failure: "unavailable" } as AvalancheResult],
    ["no forecast", null],
  ])("Given %s_ThenFalse", (_, result) => {
    expect(asksCaicDiscussion(result)).toBe(false);
  });
});

describe("lookUpCaicDiscussion", () => {
  const state = { input: { latitude: "39.5", longitude: "-106" } } as unknown as ForecastState;

  it("GivenNotCaic_ThenNeverCallsTheApi", async () => {
    const source = { getCaicDiscussion: vi.fn() };
    expect(await lookUpCaicDiscussion(state, Promise.resolve(forecast("UAC")), source)).toBeNull();
    expect(source.getCaicDiscussion).not.toHaveBeenCalled();
  });

  it("GivenCaic_ThenAsksForThePoint", async () => {
    const source = { getCaicDiscussion: vi.fn(async () => ({ ok: false as const })) };
    await lookUpCaicDiscussion(state, Promise.resolve(forecast("CAIC")), source);
    expect(source.getCaicDiscussion).toHaveBeenCalledWith({ latitude: 39.5, longitude: -106 });
  });
});

describe("caicShown", () => {
  it("GivenText_ThenShowsIt", () => {
    expect(caicShown({ ok: true, answer: { status: "shown", discussion: text } })).toEqual({
      kind: "text",
      discussion: text,
    });
  });
  it("GivenExpiredText_ThenOnlyThatItExpired", () => {
    const old = { ...text, expired: true };
    expect(caicShown({ ok: true, answer: { status: "shown", discussion: old } }).kind).toBe(
      "expired",
    );
  });
  it.each([
    ["link_only", "link"],
    ["none", "link"],
    ["paused", "paused"],
    ["failed", "failed"],
  ] as const)("GivenStatus %s_Then %s", (status, kind) => {
    expect(caicShown({ ok: true, answer: { status, discussion: null } }).kind).toBe(kind);
  });
  it("GivenNoAnswer_ThenFailed", () => {
    expect(caicShown({ ok: false }).kind).toBe("failed");
  });
});
