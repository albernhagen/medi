import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toApiHistoryDays } from "../../lib/medi-api-client";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { historyShown, historySpan, type HistoryRange, type HistoryShown } from "./history";
import { SAMPLE_TODAY, sampleHistoryBody } from "./history-sample";
import { History } from "./history-view";

// Presses on the range switch (MEDI-701), on the stand-in for the DOM.

const address = vi.hoisted(() => ({ query: null as URLSearchParams | null }));
vi.mock("next/navigation", () => ({ useSearchParams: () => address.query }));

const answer = (range: HistoryRange): HistoryShown => {
  const days = toApiHistoryDays(sampleHistoryBody(historySpan(range, SAMPLE_TODAY)))!;
  return historyShown(range, { ok: true, days });
};

let page: FakePage;
const load = vi.fn<(range: HistoryRange) => Promise<HistoryShown>>();
const replaceState = vi.fn<(state: unknown, title: string, url: string) => void>();
const text = () => page.container.textContent;
const press = (name: string) =>
  page.press(page.container.all((n) => n.nodeName === "button" && n.textContent === name)[0]!);
const pressed = () =>
  page.container.all((n) => n.attributes.get("aria-pressed") === "true").map((n) => n.textContent);
/** The days in a danger row. */
const cells = () =>
  page.container
    .all((n) => n.attributes.get("aria-label") === "Danger, Alpine")
    .flatMap((row) => row.all((n) => n.attributes.get("role") === "img")).length;
const addresses = () => replaceState.mock.calls.map(([, , url]) => url);

const show = (first: HistoryShown) =>
  act(async () => page.root.render(<History first={first} load={load} />));

beforeEach(async () => {
  page = await mountOnFakeDom();
  address.query = null;
  load.mockReset();
  load.mockImplementation(async (range) => answer(range));
  replaceState.mockReset();
  vi.stubGlobal("history", { replaceState });
  vi.stubGlobal("location", {
    pathname: "/forecast",
    search: "?latitude=1&longitude=2&view=history&day=2026-12-30",
    hash: "#history",
    protocol: "http:",
  });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("the range switch", () => {
  it("GivenThePagesOwnAnswer_ThenSevenDaysShowAndNothingIsAsked", async () => {
    await show(answer("7"));
    expect([pressed(), cells()]).toEqual([["7 days"], 7]);
    expect([load.mock.calls, addresses()]).toEqual([[], []]);
  });

  it("GivenAnotherRangeIsPressed_ThenItLoadsOnceAndTheAddressKeepsItAndTheRest", async () => {
    await show(answer("7"));
    await press("30 days");
    expect([pressed(), cells()]).toEqual([["30 days"], 30]);
    await press("Season");
    expect([pressed(), cells()]).toEqual([["Season"], 92]);
    await press("7 days");
    await press("30 days");
    expect([pressed(), cells()]).toEqual([["30 days"], 30]);
    expect(load.mock.calls).toEqual([["30"], ["season"]]);
    const rest = "/forecast?latitude=1&longitude=2&view=history&day=2026-12-30";
    expect(addresses()).toEqual([
      `${rest}&history=30#history`,
      `${rest}&history=season#history`,
      // The range it opens on needs no parameter.
      `${rest}#history`,
      `${rest}&history=30#history`,
    ]);
  });

  it("GivenTheRangeIsLoading_ThenSaysSoWithNoOldStrips_AndALateAnswerDoesntReplaceAnother", async () => {
    await show(answer("7"));
    let arrive: (shown: HistoryShown) => void = () => {};
    load.mockReturnValueOnce(new Promise((resolve) => (arrive = resolve)));
    await press("Season");
    expect(text()).toContain("Loading the season.");
    expect(cells()).toBe(0);
    await press("7 days");
    await act(async () => arrive(answer("season")));
    expect([pressed(), cells()]).toEqual([["7 days"], 7]);
  });

  it("GivenTheRangeFails_ThenSaysSoAndAnotherPressAsksAgain", async () => {
    await show(answer("7"));
    load.mockRejectedValueOnce(new Error("offline"));
    await press("30 days");
    expect(text()).toContain("The history didn't load. Try again in a few minutes.");
    await press("30 days");
    expect(load).toHaveBeenCalledTimes(2);
    expect(cells()).toBe(30);
  });

  it("GivenTheBrowserRefusesTheAddress_ThenTheRangeStillShows", async () => {
    await show(answer("7"));
    replaceState.mockImplementation(() => {
      throw new Error("too many changes");
    });
    await press("30 days");
    expect([pressed(), cells()]).toEqual([["30 days"], 30]);
  });

  it("GivenThePagesDataIsLoadedAgain_ThenTheRangeStaysAndWhatWasKeptGoes", async () => {
    await show(answer("7"));
    await press("30 days");
    // The address has 30 days by now, so that is the range the server answers for.
    await show(answer("30"));
    expect([pressed(), cells(), load.mock.calls.length]).toEqual([["30 days"], 30, 1]);
    await press("7 days");
    expect(load.mock.calls.at(-1)).toEqual(["7"]);
  });

  it("GivenBackBringsAnOlderPage_ThenTheAddressesRangeIsAskedFor", async () => {
    address.query = new URLSearchParams("view=history&history=season");
    await show(answer("7"));
    expect(load.mock.calls).toEqual([["season"]]);
    expect([pressed(), cells()]).toEqual([["Season"], 92]);
  });
});

describe("a range with nothing to draw", () => {
  it.each([
    [{ kind: "empty", range: "7" }, "Medi has no avalanche forecast saved for these days."],
    [{ kind: "empty", range: "season" }, "History starts on the first day it saves one"],
    [{ kind: "rate_limited", range: "7", retryAfterSeconds: 40 }, "Try again in 40 seconds"],
    [{ kind: "daily_limit", range: "7" }, "Try again tomorrow."],
    [{ kind: "failed", range: "7" }, "The history didn't load."],
  ] as [HistoryShown, string][])("Given %o_ThenAPlainMessageAndTheSwitch", async (first, words) => {
    await show(first);
    expect(text()).toContain(words);
    expect(text()).toContain("7 days30 daysSeason");
    expect([cells(), page.container.all((n) => n.nodeName === "table")]).toEqual([0, []]);
  });
});
