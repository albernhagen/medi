import { describe, expect, it, vi } from "vitest";
import type { SavedModels, SaveModelsOutcome } from "./model-lines";
import { createModelChoices, NOT_SAVED } from "./model-lines-session";

// The choices made in one tab and their way to the account (MEDI-428).

// The web server's clock: every read and every save is later than the one before.
let clock = 0;
const read = (hidden: string[] | null, account = "a"): SavedModels => ({
  hidden,
  account,
  readAt: ++clock,
});
const saved = (): SaveModelsOutcome => ({ savedAt: ++clock });

/** An account whose saves wait for the test to answer them. */
function account() {
  const sent: string[][] = [];
  const waiting: { answer: (outcome: SaveModelsOutcome) => void; drop: () => void }[] = [];
  return {
    sent,
    save: (hidden: string[]) => {
      sent.push(hidden);
      return new Promise<SaveModelsOutcome>((resolve, reject) =>
        waiting.push({ answer: resolve, drop: () => reject(new TypeError("fetch failed")) }),
      );
    },
    answer: async (outcome: SaveModelsOutcome) => {
      waiting.shift()!.answer(outcome);
      await new Promise((resolve) => setTimeout(resolve));
    },
    drop: async () => {
      waiting.shift()!.drop();
      await new Promise((resolve) => setTimeout(resolve));
    },
  };
}

describe("saving a choice of models", () => {
  it("GivenSeveralQuickChanges_ThenOneSaveRunsAtATimeAndTheLastIsSentLast", async () => {
    const { save, sent, answer } = account();
    const choices = createModelChoices();
    choices.change(["a"], save);
    choices.change(["a", "b"], save);
    choices.change(["b"], save);
    expect(sent).toEqual([["a"]]);
    await answer(saved());
    expect(sent).toEqual([["a"], ["b"]]);
    await answer(saved());
    expect(sent).toHaveLength(2);
    choices.change([], save);
    expect(sent.at(-1)).toEqual([]);
  });

  it("GivenAnEarlierSaveFailsAndTheLastOneWorks_ThenNothingIsSaidToHaveFailed", async () => {
    const { save, answer } = account();
    const choices = createModelChoices();
    const heard = vi.fn(() => choices.failure());
    choices.subscribe(heard);
    choices.change(["a"], save);
    choices.change(["b"], save);
    await answer("failed");
    await answer(saved());
    expect(heard.mock.results.map((r) => r.value as unknown)).toEqual([null]);
  });

  it("GivenASaveThatFailsOrNeverAnswers_ThenItSaysSoUntilOneWorks", async () => {
    const { save, answer, drop } = account();
    const choices = createModelChoices();
    choices.change(["a"], save);
    await answer("failed");
    expect(choices.failure()).toBe(NOT_SAVED.failed);
    choices.change(["b"], save);
    await answer("signed_out");
    expect(choices.failure()).toBe(NOT_SAVED.signed_out);
    choices.change(["c"], save);
    await drop();
    expect(choices.failure()).toBe(NOT_SAVED.failed);
    choices.change(["d"], save);
    await answer(saved());
    expect(choices.failure()).toBeNull();
    for (const text of Object.values(NOT_SAVED)) expect(text).toMatch(/^Not saved to your account/);
  });
});

describe("what charts open with", () => {
  it("GivenNoChangeInThisTab_ThenTheAccountsChoice_OrNullWithoutOne", () => {
    const choices = createModelChoices();
    expect(choices.start(read(["a"]))).toEqual(["a"]);
    expect(choices.start(read([]))).toEqual([]);
    expect(choices.start(read(null))).toBeNull();
    expect(choices.start(null)).toBeNull();
  });

  it("GivenASavedChange_WhenAnEarlierAnswerIsShownAgain_ThenTheChange_ButANewAnswerWins", async () => {
    const { save, answer } = account();
    const choices = createModelChoices();
    const one = read(["a"]);
    const two = read(["a"]);
    choices.start(one);
    choices.start(two);
    choices.change([], save);
    await answer(saved());
    // Back to either page, as the router kept it.
    expect(choices.start(one)).toEqual([]);
    expect(choices.start(two)).toEqual([]);
    expect(choices.start(read(null))).toEqual([]);
    expect(choices.start(null)).toEqual([]);
    // Another device saved since; a page opened now has its choice, again after Back.
    const later = read(["c"]);
    expect(choices.start(later)).toEqual(["c"]);
    expect(choices.start(later)).toEqual(["c"]);
  });

  it("GivenAnAnswerReadBeforeASave_WhenItIsFirstDrawnAfterTheSave_ThenTheChangeStays", async () => {
    const { save, answer } = account();
    const choices = createModelChoices();
    choices.start(read([]));
    choices.change(["b"], save);
    // Another elevation is picked while the save runs: its page reads the account before the save
    // lands, and arrives after the save has answered.
    const early = read([]);
    await answer(saved());
    expect(choices.start(early)).toEqual(["b"]);
  });

  it("GivenASaveStillRunningOrFailed_WhenANewAnswerComes_ThenTheChangeStays", async () => {
    const { save, answer } = account();
    const choices = createModelChoices();
    choices.start(read(null));
    choices.change(["b"], save);
    const during = read(["a"]);
    expect(choices.start(during)).toEqual(["b"]);
    await answer("failed");
    expect(choices.start(read(["a"]))).toEqual(["b"]);
    choices.change(["b", "c"], save);
    await answer(saved());
    expect(choices.start(during)).toEqual(["b", "c"]);
    expect(choices.start(read(["z"]))).toEqual(["z"]);
  });
});

describe("another account signing in on the same tab", () => {
  it.each([
    ["HasASavedChoice", ["y"]],
    ["HasNone", null],
  ])("GivenAFailedSave_WhenTheNextAccount%s_ThenNothingOfTheFirstStays", async (_, theirs) => {
    const { save, answer } = account();
    const choices = createModelChoices();
    choices.start(read([], "a"));
    choices.change(["a"], save);
    await answer("failed");
    expect(choices.start(read(theirs, "b"))).toEqual(theirs);
    expect(choices.failure()).toBeNull();
  });

  it("GivenSavesStillWaiting_ThenTheQueuedOneIsNeverSent_AndTheRunningOnesAnswerIsIgnored", async () => {
    const { save, sent, answer } = account();
    const choices = createModelChoices();
    choices.start(read([], "a"));
    choices.change(["a"], save);
    choices.change(["a", "b"], save);
    expect(choices.start(read(["y"], "b"))).toEqual(["y"]);
    await answer("failed");
    // Sent now, it would go with the second account's session.
    expect(sent).toEqual([["a"]]);
    expect(choices.failure()).toBeNull();
    choices.change(["y", "z"], save);
    expect(sent.at(-1)).toEqual(["y", "z"]);
  });
});
