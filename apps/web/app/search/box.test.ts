import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { keyStep, startTypedSearch, submitHref, type BoxResult } from "./box";
import { placeHref, pointHref, SEARCH_DELAY_MS, type Place } from "./places";

const pass: Place = {
  name: "Red Mountain Pass",
  kind: "pass",
  region: "San Juan County, Colorado, United States",
  latitude: 37.8986,
  longitude: -107.7123,
  official: false,
};
const town: Place = { ...pass, name: "Red Mountain", kind: "town", latitude: 37.9 };
const found: BoxResult = { ok: true, places: [pass, town] };

/** A fake search whose answer the test sends when it chooses. */
function fakeSearch() {
  const calls: { query: string; signal: AbortSignal; answer: (result: BoxResult) => void }[] = [];
  const search = (query: string, signal: AbortSignal) =>
    new Promise<BoxResult>((resolve) => calls.push({ query, signal, answer: resolve }));
  return { calls, search };
}

function start(query: string, search: ReturnType<typeof fakeSearch>["search"]) {
  const onAnswer = vi.fn();
  const onSignedOut = vi.fn();
  const drop = startTypedSearch({
    query,
    delayMs: SEARCH_DELAY_MS,
    search,
    onAnswer,
    onSignedOut,
  });
  return { drop, onAnswer, onSignedOut };
}

describe("startTypedSearch", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("GivenTyping_WhenThePauseEnds_ThenItSearchesOnceAndReportsTheAnswer", async () => {
    const { calls, search } = fakeSearch();
    const { onAnswer, onSignedOut } = start("red mountain", search);

    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS - 1);
    expect(calls).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(calls.map((c) => c.query)).toEqual(["red mountain"]);
    expect(onAnswer).not.toHaveBeenCalled();

    calls[0]!.answer(found);
    await vi.advanceTimersByTimeAsync(0);
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(found);
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("GivenTheUserTypesAgainInsideThePause_WhenTimePasses_ThenTheFirstSearchNeverStarts", async () => {
    const { calls, search } = fakeSearch();
    const first = start("red", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS - 1);
    first.drop();
    start("red mountain", search);

    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);
    expect(calls.map((c) => c.query)).toEqual(["red mountain"]);
  });

  it("GivenARunningSearch_WhenItIsDropped_ThenItsRequestIsAbortedAndItsLateAnswerIsIgnored", async () => {
    const { calls, search } = fakeSearch();
    const first = start("red", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);
    expect(calls[0]!.signal.aborted).toBe(false);

    first.drop();
    expect(calls[0]!.signal.aborted).toBe(true);
    const second = start("red mountain", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);

    // The old answer arrives after the new search began: nothing may show for it.
    calls[0]!.answer({ ok: true, places: [town] });
    await vi.advanceTimersByTimeAsync(0);
    expect(first.onAnswer).not.toHaveBeenCalled();
    expect(second.onAnswer).not.toHaveBeenCalled();

    calls[1]!.answer(found);
    await vi.advanceTimersByTimeAsync(0);
    expect(second.onAnswer).toHaveBeenCalledExactlyOnceWith(found);
  });

  it("GivenADroppedSearch_WhenItSaysSignedOut_ThenNobodyIsSentToSignIn", async () => {
    const { calls, search } = fakeSearch();
    const { drop, onSignedOut } = start("red", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);
    drop();
    calls[0]!.answer({ ok: false, failure: "signed_out" });
    await vi.advanceTimersByTimeAsync(0);
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("GivenAnEndedSession_WhenTheSearchAnswers_ThenItSendsTheUserToSignInAndShowsNoAnswer", async () => {
    const { calls, search } = fakeSearch();
    const { onAnswer, onSignedOut } = start("red", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);
    calls[0]!.answer({ ok: false, failure: "signed_out" });
    await vi.advanceTimersByTimeAsync(0);
    expect(onSignedOut).toHaveBeenCalledOnce();
    expect(onAnswer).not.toHaveBeenCalled();
  });

  it("GivenAFailedSearch_WhenItAnswers_ThenTheFailureIsReportedAsTheAnswer", async () => {
    const { calls, search } = fakeSearch();
    const { onAnswer } = start("red", search);
    await vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS);
    const failed: BoxResult = { ok: false, failure: "unavailable" };
    calls[0]!.answer(failed);
    await vi.advanceTimersByTimeAsync(0);
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(failed);
  });
});

describe("keyStep", () => {
  it("GivenAnOpenList_WhenEscapeIsPressed_ThenItClosesAndClearsTheHighlight", () => {
    expect(keyStep({ open: true, active: 1 }, "Escape", 2)).toEqual({
      state: { open: false, active: -1 },
      handled: true,
    });
  });

  it("GivenAClosedList_WhenEscapeIsPressed_ThenTheKeyIsLeftToTheBrowser", () => {
    const state = { open: false, active: -1 };
    expect(keyStep(state, "Escape", 2)).toEqual({ state, handled: false });
  });

  it("GivenAClosedListWithPlaces_WhenAnArrowIsPressed_ThenItOpensOnTheFirstOrLastPlace", () => {
    const closed = { open: false, active: -1 };
    expect(keyStep(closed, "ArrowDown", 3).state).toEqual({ open: true, active: 0 });
    expect(keyStep(closed, "ArrowUp", 3).state).toEqual({ open: true, active: 2 });
  });

  it("GivenAnOpenList_WhenArrowsArePressed_ThenTheHighlightMovesAndWraps", () => {
    expect(keyStep({ open: true, active: 0 }, "ArrowDown", 2).state.active).toBe(1);
    expect(keyStep({ open: true, active: 1 }, "ArrowDown", 2).state.active).toBe(0);
    expect(keyStep({ open: true, active: 0 }, "ArrowUp", 2).state.active).toBe(1);
  });

  it("GivenNoPlacesOrAnotherKey_WhenPressed_ThenNothingChanges", () => {
    const state = { open: false, active: -1 };
    expect(keyStep(state, "ArrowDown", 0)).toEqual({ state, handled: false });
    expect(keyStep({ open: true, active: 0 }, "a", 2).handled).toBe(false);
  });
});

describe("submitHref (Enter)", () => {
  const places = [pass, town];

  it("GivenAnOpenList_WhenEnterIsPressed_ThenItOpensTheHighlightedPlaceOrWithNoneTheFirst", () => {
    expect(submitHref(null, { open: true, active: 1 }, places)).toBe(placeHref(town));
    expect(submitHref(null, { open: true, active: -1 }, places)).toBe(placeHref(pass));
  });

  it("GivenEscapeClosedTheList_WhenEnterIsPressed_ThenTheFormGoesToTheResultsPage", () => {
    const afterEscape = keyStep({ open: true, active: 0 }, "Escape", places.length).state;
    expect(submitHref(null, afterEscape, places)).toBeNull();
  });

  it("GivenAnOpenListWithNoPlaces_WhenEnterIsPressed_ThenTheFormGoesToTheResultsPage", () => {
    expect(submitHref(null, { open: true, active: -1 }, [])).toBeNull();
  });

  it("GivenATypedLatitudeAndLongitude_WhenEnterIsPressed_ThenItOpensThatPointWhateverTheList", () => {
    const point = { latitude: 37.8989, longitude: -107.7128 };
    expect(submitHref(point, { open: true, active: 1 }, places)).toBe(pointHref(point));
    expect(submitHref(point, { open: false, active: -1 }, [])).toBe(pointHref(point));
  });
});
