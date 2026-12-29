// Domain: what the header search box does as the user types and presses keys (MEDI-310). The
// component keeps only React state; every rule is here as plain functions, so the debounce, the
// dropped stale search, the signed-out redirect and the Enter and Escape rules are unit tested with
// fake timers and a fake search, without a browser.
import type { Coordinates } from "../../lib/coordinates";
import { enterTarget, moveActive } from "./combobox";
import { placeHref, pointHref, type Place, type PlaceSearchResult } from "./places";

/** A search answer as the box gets it: places, a failure, or "signed out". */
export type BoxResult = PlaceSearchResult | { ok: false; failure: "signed_out" };

export interface TypedSearch {
  query: string;
  delayMs: number;
  /** Asks for the places; the signal aborts the request when the search is dropped. */
  search: (query: string, signal: AbortSignal) => Promise<BoxResult>;
  /** The answer for this query, only if the search was not dropped while it ran. */
  onAnswer: (result: PlaceSearchResult) => void;
  /** The session ended: the box sends the user to sign in. */
  onSignedOut: () => void;
}

/**
 * Starts one search after the typing pause and returns the function that drops it. A dropped
 * search (the user typed again, or left) never starts if its pause hasn't ended, has its request
 * aborted if it has, and never reports an answer.
 */
export function startTypedSearch({
  query,
  delayMs,
  search,
  onAnswer,
  onSignedOut,
}: TypedSearch): () => void {
  const controller = new AbortController();
  const timer = setTimeout(async () => {
    const result = await search(query, controller.signal);
    if (controller.signal.aborted) return;
    if (!result.ok && result.failure === "signed_out") {
      onSignedOut();
      return;
    }
    onAnswer(result as PlaceSearchResult);
  }, delayMs);
  return () => {
    clearTimeout(timer);
    controller.abort();
  };
}

/** The list as the keys see it. */
export interface ListState {
  open: boolean;
  /** The highlighted option, or -1 for none. */
  active: number;
}

/**
 * The list after a key, and whether the box handled the key (so the browser's own action is
 * stopped). Escape closes an open list. An arrow opens a closed list on its first or last place,
 * or moves the highlight. Any other key, or an arrow with no places, changes nothing.
 */
export function keyStep(
  state: ListState,
  key: string,
  count: number,
): { state: ListState; handled: boolean } {
  if (key === "Escape") {
    return state.open
      ? { state: { open: false, active: -1 }, handled: true }
      : { state, handled: false };
  }
  if ((key !== "ArrowDown" && key !== "ArrowUp") || count === 0) return { state, handled: false };
  if (!state.open) {
    return { state: { open: true, active: key === "ArrowDown" ? 0 : count - 1 }, handled: true };
  }
  return { state: { open: true, active: moveActive(state.active, count, key) }, handled: true };
}

/**
 * Where Enter goes, or null to let the form submit to the results page. A typed latitude and
 * longitude opens that point. Otherwise, only while the list is open, the highlighted place or
 * with none the first. A closed list (after Escape, or before an answer) never opens a place the
 * user can't see.
 */
export function submitHref(
  point: Coordinates | null,
  list: ListState,
  places: readonly Place[],
): string | null {
  if (point) return pointHref(point);
  if (!list.open) return null;
  const target = enterTarget(list.active, places);
  return target ? placeHref(target) : null;
}
