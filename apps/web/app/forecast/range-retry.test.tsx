// "Try again" for the likely range and its explainer on a phone (MEDI-654), pressed on the stand-in for
// the DOM in fake-dom.ts.
import { act, Activity } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { CHOICES_KEY, HELP_SEEN_KEY } from "../../lib/chart-choices";
import { probabilityPanel, type ProbabilityResult } from "./probabilities";
import { LOADING_TEXT } from "./range-help";
import { sampleForecast, sampleProbabilities } from "./sample";
import { StreamedSnowField } from "./streamed-snow-field";
import { buildForecastView } from "./view";

const forecast = sampleForecast();
const view = buildForecastView(forecast, new Date("2026-02-20T00:30:00Z"));
const { times } = view.hourly;
const READY: ProbabilityResult = { ok: true, probabilities: sampleProbabilities(forecast) };
const FAILED: ProbabilityResult = { ok: false, failure: "unavailable" };
const ERROR = "Couldn't load the likely range.";

let page = {} as FakePage;
let stored: Record<string, string> = {};
let answers: ((result: ProbabilityResult | null) => void)[] = [];
/** Stands in for the server action: each call waits for the test to answer it. */
const load = vi.fn(
  () =>
    new Promise<ProbabilityResult | null>((resolve) => {
      answers.push(resolve);
    }),
);
const answer = (result: ProbabilityResult | null) => act(async () => answers.shift()!(result));

const show = (
  first: ProbabilityResult | null,
  hours = times,
  mode: "visible" | "hidden" = "visible",
) => {
  const panel = Promise.resolve(probabilityPanel(first, hours));
  return act(async () =>
    page.root.render(
      <Activity mode={mode}>
        <StreamedSnowField
          hourly={{ ...view.hourly, times: hours }}
          days={view.fieldDays}
          start={35}
          elevation={11018}
          panel={panel}
          load={load}
          zone={view.timeZone}
        />
      </Activity>,
    ),
  );
};

const text = () => page.container.textContent;
const withClass = (name: string) =>
  page.container.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name));
const button = () =>
  page.container.all((n) => n.nodeName === "button" && n.textContent === "Try again")[0];
const press = () => page.press(button()!);
const stakeHour = () =>
  page.container
    .all((n) => n.attributes.has("aria-valuetext"))[0]!
    .attributes.get("aria-valuetext");

beforeEach(async () => {
  page = await mountOnFakeDom();
  stored = {};
  answers = [];
  load.mockClear();
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
    addEventListener() {},
    removeEventListener() {},
  }));
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => stored[key] ?? null,
    setItem: (key: string, value: string) => {
      stored[key] = value;
    },
  });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("Try again for the likely range (MEDI-654)", () => {
  it("GivenTheRangeFailed_WhenPressed_ThenItAsksOnceAndWhileItRunsMorePressesAreIgnored", async () => {
    await show(FAILED);
    expect(text()).toContain(ERROR);
    expect(load).not.toHaveBeenCalled();
    const hour = stakeHour();
    const lines = withClass("line").length;
    await press();
    expect(load).toHaveBeenCalledTimes(1);
    expect(text()).toContain(LOADING_TEXT);
    expect(text()).not.toContain(ERROR);
    expect(button()!.attributes.get("aria-disabled")).toBe("true");
    await press();
    await press();
    expect(load).toHaveBeenCalledTimes(1);
    // The model lines and the stake's hour are as they were.
    expect(withClass("line")).toHaveLength(lines);
    expect(stakeHour()).toBe(hour);
  });

  it("GivenARetry_WhenItSucceeds_ThenTheChartsAndTheChancesShowAndTheButtonGoes", async () => {
    await show(FAILED);
    expect(withClass("band-outer")).toHaveLength(0);
    await press();
    await answer(READY);
    // Two swatches are in the key, so the rest are the three charts.
    expect(withClass("band-outer").filter((n) => n.nodeName === "path")).toHaveLength(3);
    expect(withClass("chance-rows")).toHaveLength(1);
    expect(text()).not.toContain(ERROR);
    expect(button()).toBeUndefined();
    expect(load).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["answers that it failed", () => answer(FAILED)],
    ["can't reach the server", () => answer(null)],
  ])("GivenARetryThat_%s_ThenTheErrorIsBackAndOnlyAPressAsksAgain", async (_, fail) => {
    await show(FAILED);
    await press();
    await fail();
    expect(text()).toContain(ERROR);
    expect(button()!.attributes.get("aria-disabled")).toBe("false");
    expect(load).toHaveBeenCalledTimes(1);
    await press();
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("GivenTheRequestItselfFails_WhenPressed_ThenTheErrorIsBack", async () => {
    await show(FAILED);
    load.mockImplementationOnce(() => Promise.reject(new Error("offline")));
    await press();
    expect(text()).toContain(ERROR);
    expect(button()).toBeDefined();
  });

  it("GivenAPageOpenedBeforeMidnight_WhenTheRetryStartsOnTheNewDay_ThenItSaysToReloadWithNoButton", async () => {
    await show(FAILED);
    await press();
    const p = sampleProbabilities(forecast);
    await answer({ ok: true, probabilities: { ...p, times: p.times.slice(24) } });
    expect(text()).toContain(`${ERROR} It starts on a different day`);
    expect(text()).toContain("Reload the page to see both.");
    expect(button()).toBeUndefined();
  });

  it.each<[string, ProbabilityResult, string]>([
    ["the daily limit", { ok: false, failure: "daily_limit" }, "Come back tomorrow."],
    ["an ended sign-in", { ok: false, failure: "signed_out" }, "sign in again."],
  ])("GivenTheReasonIs_%s_WhenShown_ThenThereIsNoButton", async (_, result, next) => {
    await show(result);
    expect(text()).toContain(next);
    expect(button()).toBeUndefined();
  });

  it("GivenTheKeyboardOnTheButton_WhenTheRetrySucceeds_ThenItMovesToTheStatusLine", async () => {
    await show(FAILED);
    await press();
    Object.assign(document, { activeElement: null });
    await answer(READY);
    const status = document.activeElement as unknown as FakeNode;
    expect(status.attributes.get("role")).toBe("status");
    expect(status.textContent).toBe("Likely range from all model families, 82 runs.");
  });

  it("GivenARetryRunning_WhenThePagesDataIsLoadedAgain_ThenItsLateAnswerIsDropped", async () => {
    await show(FAILED);
    await press();
    await show({ ok: false, failure: "daily_limit" });
    expect(text()).toContain("Come back tomorrow.");
    await answer(READY);
    expect(text()).toContain("Come back tomorrow.");
    expect(withClass("chance-rows")).toHaveLength(0);
  });
});

describe("the choices a device holds (MEDI-654)", () => {
  it("GivenBothLayersStoredOff_WhenTheRangeArrives_ThenTheRangeAndTheLinesShowFromTheStoredFamily", async () => {
    stored[CHOICES_KEY] = '{"lines":false,"bands":false,"ensemble":"GfsEnsemble"}';
    await show(READY);
    expect(withClass("band-outer").length).toBeGreaterThan(1);
    expect(withClass("model-nbm").length).toBeGreaterThan(1);
    expect(text()).toContain("Likely range from GFS, 31 runs.");
  });
});

describe("the explainer on a phone (MEDI-654)", () => {
  const details = () =>
    withClass("how-to-read").find((n) => n.textContent.includes("Medi collects"))!;
  const isOpen = () => details().attributes.has("open");
  /** The browser opens or closes it, then says so. */
  const toggle = (open: boolean) =>
    act(async () => {
      const node = details();
      node.open = open;
      const event = { type: "toggle", target: node, currentTarget: node };
      for (const l of node.listeners) if (l.type === "toggle") l.listener(event);
    });

  it("GivenAFirstVisitAndThenAnother_WhenChartsOpens_ThenItIsOpenOnceAndClosedAfter", async () => {
    await show(READY);
    expect(isOpen()).toBe(true);
    expect(stored[HELP_SEEN_KEY]).toBeDefined();
    await act(async () => page.root.render(null));
    await show(READY);
    expect(isOpen()).toBe(false);
  });

  it.each(["on a first visit", "by hand on a later one"])(
    "GivenItIsOpen_%s_WhenChartsIsHiddenAndShownAgain_ThenItIsStillOpen (MEDI-922)",
    async (visit) => {
      const later = visit !== "on a first visit";
      if (later) stored[HELP_SEEN_KEY] = "1";
      await show(READY);
      expect(isOpen()).toBe(!later);
      if (later) await toggle(true);
      expect(stored[HELP_SEEN_KEY]).toBeDefined();
      // As a press on another tab and back does while that view loads (view-change.tsx).
      await show(READY, times, "hidden");
      await show(READY);
      expect(isOpen()).toBe(true);
    },
  );

  it("GivenOnlyAnError_WhenChartsOpens_ThenItDoesNotCountAsSeen", async () => {
    await show(FAILED);
    expect(stored[HELP_SEEN_KEY]).toBeUndefined();
  });

  it("GivenStorageThatThrows_WhenPressed_ThenItStillOpensAndCloses", async () => {
    const off = () => {
      throw new Error("storage off");
    };
    vi.stubGlobal("localStorage", { getItem: off, setItem: off });
    await show(READY);
    expect(isOpen()).toBe(true);
    await toggle(false);
    expect(isOpen()).toBe(false);
    await toggle(true);
    expect(isOpen()).toBe(true);
  });
});
