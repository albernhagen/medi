import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toApiActivity } from "../../lib/medi-api-client";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { activityBody, avalancheBody, reportBody, sixAvalanches } from "./activity-sample";
import { recentShown, type ForecastProblems, type RecentShown } from "./recent-avalanches";
import { RecentAvalanches } from "./recent-avalanches-view";

// Presses on the 7 and 30 day switch (MEDI-693), on the stand-in for the DOM.

const shown = (reports: { avalanches: object[] }[], days: 7 | 30) =>
  recentShown({ ok: true, activity: toApiActivity(activityBody(reports))! }, days, "UTC");
const week = () => shown(sixAvalanches(), 7);
const month = () =>
  shown(
    [1, 2, 3].map((n) => reportBody(n, [avalancheBody()])),
    30,
  );
const forecast: ForecastProblems = {
  whose: "today's",
  problems: [{ name: "Persistent Slab", locations: ["north middle", "east middle"] }],
  until: "2026-02-21T13:55:00Z",
};

let page: FakePage;
const load = vi.fn<(days: 7 | 30) => Promise<RecentShown>>();
const text = () => page.container.textContent;
const button = (name: string): FakeNode =>
  page.container.all((n) => n.nodeName === "button" && n.textContent === name)[0]!;
const pressed = () =>
  page.container.all((n) => n.attributes.get("aria-pressed") === "true").map((n) => n.textContent);

async function show(first: RecentShown) {
  await act(async () =>
    page.root.render(
      <RecentAvalanches
        first={first}
        forecast={forecast}
        load={load}
        failureUrl="https://avalanche.org/"
        query="latitude=1&longitude=2&view=avalanche&avalanches=off&area=a1"
      />,
    ),
  );
}

beforeEach(async () => {
  page = await mountOnFakeDom();
  load.mockReset();
  load.mockImplementation(async () => month());
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("See on the map", () => {
  it("GivenTheMapsSwitchWasTurnedOff_ThenTheLinkOpensThisAreasMapsWithAvalanchesOn (MEDI-812)", async () => {
    await show(week());
    const [link] = page.container.all(
      (n) => n.nodeName === "a" && n.textContent === "See on the map",
    );
    expect(link!.attributes.get("href")).toBe(
      "/forecast?latitude=1&longitude=2&view=maps&area=a1#maps",
    );
  });
});

describe("the 7 and 30 day switch", () => {
  it("GivenBothRanges_ThenTheSwitchChangesTheFieldReportsToo (MEDI-764)", async () => {
    await show(week());
    expect(text()).toContain("6 field reports within 31 miles in the last 7 days.");
    await page.press(button("30 days"));
    expect(text()).toContain("3 field reports within 31 miles in the last 30 days.");
    expect(text()).not.toContain("6 field reports");
  });

  it("GivenThePagesOwnAnswer_ThenSevenDaysShowAndNothingIsAsked", async () => {
    await show(week());
    expect(pressed()).toEqual(["7 days"]);
    expect(text()).toContain("6 avalanches reported within 31 miles in the last 7 days.");
    expect(text()).toContain("3 of 6 match today's persistent slab problem.");
    expect(load).not.toHaveBeenCalled();
  });

  it("GivenThirtyIsPressed_ThenOnlyThatRangeLoadsOnceAndGoingBackAsksForNothing", async () => {
    await show(week());
    await page.press(button("30 days"));
    expect(load.mock.calls).toEqual([[30]]);
    expect(pressed()).toEqual(["30 days"]);
    expect(text()).toContain("3 avalanches reported within 31 miles in the last 30 days.");
    expect(text()).not.toContain("last 7 days");
    await page.press(button("7 days"));
    expect(text()).toContain("in the last 7 days");
    await page.press(button("30 days"));
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("GivenTheRangeIsLoading_ThenSaysSoWithNoOldCounts_AndALateAnswerDoesntReplaceTheOtherRange", async () => {
    await show(week());
    let answer: (shown: RecentShown) => void = () => {};
    load.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await page.press(button("30 days"));
    expect(text()).toContain("Loading the reports nearby.");
    expect(text()).not.toContain("6 avalanches");
    await page.press(button("7 days"));
    await act(async () => answer(month()));
    expect(text()).toContain("6 avalanches reported");
  });

  it("GivenTheRangeFails_ThenSaysSoAndAnotherPressAsksAgain", async () => {
    await show(week());
    load.mockRejectedValueOnce(new Error("offline"));
    await page.press(button("30 days"));
    expect(text()).toContain("Recent reports didn't load");
    await page.press(button("30 days"));
    expect(load).toHaveBeenCalledTimes(2);
    expect(text()).toContain("3 avalanches reported");
  });

  it("GivenTheRateLimit_ThenSaysHowLongToWait", async () => {
    await show(week());
    load.mockResolvedValue({ kind: "rate_limited", retryAfterSeconds: 40 });
    await page.press(button("30 days"));
    expect(text()).toContain("Too many requests");
    expect(text()).toContain("Try again in 40 seconds");
  });

  it("GivenThePagesAnswerFailed_ThenPressingSevenAsksAgain", async () => {
    await show({ kind: "failed" });
    load.mockResolvedValue(week());
    await page.press(button("7 days"));
    expect(load.mock.calls).toEqual([[7]]);
    expect(text()).toContain("6 avalanches reported");
  });

  it("GivenThePagesDataIsLoadedAgain_ThenTheShownRangeIsAskedForAnew", async () => {
    await show(week());
    await page.press(button("30 days"));
    await show(week());
    expect(load.mock.calls).toEqual([[30], [30]]);
    expect(pressed()).toEqual(["30 days"]);
    await page.press(button("7 days"));
    expect(load).toHaveBeenCalledTimes(2);
  });
});
