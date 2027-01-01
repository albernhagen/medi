// The choice of models kept with the account (MEDI-428), pressed on the stand-in for the DOM in fake-dom.ts.
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { SnowField } from "./charts";
import { HIDDEN_KEY, type SavedModels, type SaveModelsOutcome } from "./model-lines";
import { createModelChoices, NOT_SAVED, type ModelChoices } from "./model-lines-session";
import { sampleForecast } from "./sample";
import { buildForecastView } from "./view";

// A browser tab has one of these for as long as it is open: each test is a new tab.
const tab = vi.hoisted(() => ({ now: null as unknown as ModelChoices }));
vi.mock("./model-lines-session", async (actual) => ({
  ...(await actual<typeof import("./model-lines-session")>()),
  modelChoices: {
    start: (saved) => tab.now.start(saved),
    change: (hidden, save) => tab.now.change(hidden, save),
    failure: () => tab.now.failure(),
    subscribe: (listener) => tab.now.subscribe(listener),
  } satisfies ModelChoices,
}));

const view = buildForecastView(sampleForecast(), new Date("2026-02-20T00:30:00Z"));
const NAMES: Record<string, string> = Object.fromEntries(
  view.hourly.models.map((m) => [m.id, m.name]),
);
const ALL = Object.keys(NAMES);

let page = {} as FakePage;
let stored: Record<string, string> = {};
let outcome: () => Promise<SaveModelsOutcome>;
const save = vi.fn((hidden: string[]) => {
  void hidden;
  return outcome();
});

// The web server's clock: every read and every save is later than the one before.
let clock = 0;
const read = (hidden: string[] | null, account = "a"): SavedModels => ({
  hidden,
  account,
  readAt: ++clock,
});
const succeed = async (): Promise<SaveModelsOutcome> => ({ savedAt: ++clock });

const field = (savedModels: SavedModels | null) => (
  <SnowField
    hourly={view.hourly}
    days={view.fieldDays}
    start={20}
    savedModels={savedModels}
    saveModels={save}
  />
);
const show = (saved: SavedModels | null) => act(async () => page.root.render(field(saved)));
/** Leaves the view and opens it again. */
const reopen = async (saved: SavedModels | null) => {
  await act(async () => page.root.render(null));
  await show(saved);
};

const withClass = (root: FakeNode, name: string) =>
  root.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name));
/** The ids of the models that are off, as the key shows them. */
const off = () => {
  const names = withClass(page.container, "key-off").map(
    (item) => withClass(item, "key-name")[0]!.textContent,
  );
  return ALL.filter((id) => names.includes(NAMES[id]!));
};
const named = (label: string) =>
  page.container.all((n) => n.attributes.get("aria-label") === label)[0]!;
const toggle = (id: string) => page.press(named(`${NAMES[id]} line`));
const showAll = () => page.press(withClass(page.container, "key-all")[0]!);
const note = () => withClass(page.container, "key-failure")[0]!.textContent;
const sent = () => save.mock.calls.map(([hidden]) => hidden);

beforeEach(async () => {
  tab.now = createModelChoices();
  page = await mountOnFakeDom();
  stored = {};
  outcome = succeed;
  save.mockClear();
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

describe("the charts' models, from the account", () => {
  it("GivenASavedChoice_WhenTheServerDrawsTheCharts_ThenTheHiddenLinesAreNotThere", () => {
    const html = renderToStaticMarkup(field(read(["EcmwIfs"])));
    expect(html).not.toContain('class="line model-ecmwf" d=');
    expect(html).toContain('class="line model-gfs" d=');
    expect(renderToStaticMarkup(field(read(null)))).toContain('class="line model-ecmwf" d=');
  });

  it("GivenASavedChoice_ThenItWinsOverThisBrowsers_AlsoWhenItIsEveryModel", async () => {
    stored[HIDDEN_KEY] = '["GfsSeamless"]';
    await show(read(["EcmwIfs"]));
    expect(off()).toEqual(["EcmwIfs"]);
    await reopen(read([]));
    expect(off()).toEqual([]);
    expect(save).not.toHaveBeenCalled();
  });

  it("GivenNoSavedChoice_ThenThisBrowsersShows_AndTheNextChangeIsSaved", async () => {
    stored[HIDDEN_KEY] = '["GfsSeamless"]';
    await show(read(null));
    expect(off()).toEqual(["GfsSeamless"]);
    expect(save).not.toHaveBeenCalled();
    await toggle("EcmwIfs");
    expect(sent()).toEqual([["GfsSeamless", "EcmwIfs"]]);
  });

  it("GivenNoChoiceAnywhere_ThenEveryModelShows", async () => {
    await show(read(null));
    expect(off()).toEqual([]);
  });

  it("GivenASavedChoiceWithAModelTheForecastLacks_ThenOnlyTheOthersGoAndANewModelShows", async () => {
    await show(read(["RetiredModel", "EcmwIfs"]));
    // Every model but the named one is on, whether or not it existed when the choice was made.
    expect(off()).toEqual(["EcmwIfs"]);
    await toggle("GfsSeamless");
    expect(sent()).toEqual([["RetiredModel", "EcmwIfs", "GfsSeamless"]]);
  });
});

describe("a change to the models", () => {
  it("GivenAPressOnACheckboxANameOrShowAll_ThenTheChartsChangeAndTheListIsSaved", async () => {
    await show(read([]));
    await toggle("EcmwIfs");
    expect(off()).toEqual(["EcmwIfs"]);
    await page.press(named("Show only GFS"));
    expect(off()).toEqual(ALL.filter((id) => id !== "GfsSeamless"));
    await showAll();
    expect(off()).toEqual([]);
    expect(sent()).toEqual([["EcmwIfs"], ALL.filter((id) => id !== "GfsSeamless"), []]);
    expect(stored[HIDDEN_KEY]).toBe("[]");
    expect(note()).toBe("");
  });

  it("GivenTheSaveHasNotAnswered_ThenTheChartsHaveChangedAlready", async () => {
    outcome = () => new Promise(() => {});
    await show(read([]));
    await toggle("EcmwIfs");
    expect(off()).toEqual(["EcmwIfs"]);
  });

  it.each([
    ["is refused", async () => "failed", NOT_SAVED.failed],
    ["has no connection", () => Promise.reject(new TypeError("fetch failed")), NOT_SAVED.failed],
    ["has no session", async () => "signed_out", NOT_SAVED.signed_out],
  ] as [string, () => Promise<SaveModelsOutcome>, string][])(
    "GivenASaveThat_%s_ThenTheChoiceStaysHereAndInTheBrowserAndThePageSaysSo",
    async (_, fails, words) => {
      await show(read([]));
      outcome = fails;
      await toggle("EcmwIfs");
      expect(off()).toEqual(["EcmwIfs"]);
      expect(stored[HIDDEN_KEY]).toBe('["EcmwIfs"]');
      expect(note()).toBe(words);
      outcome = succeed;
      await toggle("GfsSeamless");
      expect(note()).toBe("");
      expect(off()).toEqual(["EcmwIfs", "GfsSeamless"]);
    },
  );

  it("GivenASavedChange_WhenTheReaderComesBackToTheSamePage_ThenItStillShows", async () => {
    const first = read(["EcmwIfs"]);
    await show(first);
    await showAll();
    await reopen(first);
    expect(off()).toEqual([]);
  });

  it("GivenAnotherDeviceSaved_WhenThePagesDataIsLoadedAgain_ThenItsChoiceShows", async () => {
    await show(read([]));
    await toggle("EcmwIfs");
    await show(read(["GfsSeamless"]));
    expect(off()).toEqual(["GfsSeamless"]);
    // The account couldn't be read this time: what shows stays.
    await show(read(null));
    expect(off()).toEqual(["GfsSeamless"]);
  });

  it("GivenAnUnsavedChoice_WhenAnotherAccountSignsInOnThisTab_ThenItsOwnChoiceShows", async () => {
    await show(read([], "a"));
    outcome = async () => "failed";
    await toggle("EcmwIfs");
    expect(note()).toBe(NOT_SAVED.failed);
    // Sign-out and sign-in don't load the page again, so the tab's choices are still there.
    outcome = succeed;
    await reopen(read(["GfsSeamless"], "b"));
    expect(off()).toEqual(["GfsSeamless"]);
    expect(note()).toBe("");
    await toggle("EcmwIfs");
    expect(sent().at(-1)).toEqual(["GfsSeamless", "EcmwIfs"]);
  });
});
