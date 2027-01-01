// The choices of models made in this tab and their way to the account (MEDI-428, ADR-0950), apart from
// React. They outlive the charts: a press is saved even when the reader leaves the view at once, and after
// Back Next.js shows an earlier answer from the server, which doesn't have the newer choice. Nothing here is
// kept between people: on the server nobody makes a choice, so nothing is ever set there.
import type { SavedModels, SaveModelsOutcome } from "./model-lines";

export type SaveModels = (hidden: string[]) => Promise<SaveModelsOutcome>;

/** Under the key when the last choice is not in the account. */
export const NOT_SAVED: Record<Exclude<SaveModelsOutcome, "saved">, string> = {
  failed: "Not saved to your account. This page keeps your choice. Change a model to try again.",
  signed_out:
    "Not saved to your account, because your sign-in has ended. Load the page again to sign in.",
};

export interface ModelChoices {
  /**
   * The models that are off when charts open with the server's answer: the account's choice, or the one
   * last made in this tab when that is newer. Null when there is neither.
   */
  start: (saved: SavedModels | null) => string[] | null;
  /** Saves a new choice. Of several made quickly, the last one is always sent, and sent last. */
  change: (hidden: string[], save: SaveModels) => void;
  /** Why the last choice is not in the account, or null. */
  failure: () => string | null;
  subscribe: (listener: () => void) => () => void;
}

export function createModelChoices(): ModelChoices {
  /** The last choice made in this tab, and how many there were. */
  let last: string[] | null = null;
  let changes = 0;
  /** Whether the account may not have `last` yet. */
  let unsaved = false;
  let failure: string | null = null;
  /** The save to send next. A newer choice takes its place. */
  let next: (() => Promise<SaveModelsOutcome>) | null = null;
  let sending = false;
  const listeners = new Set<() => void>();
  /** How many of this tab's choices each of the server's answers can hold. */
  const held = new WeakMap<SavedModels, number>();

  /** One save at a time, so an older one can't arrive after a newer one. */
  async function send() {
    sending = true;
    while (next) {
      const call = next;
      next = null;
      // A dropped connection throws.
      const outcome = await call().catch((): SaveModelsOutcome => "failed");
      if (next) continue;
      unsaved = outcome !== "saved";
      failure = outcome === "saved" ? null : NOT_SAVED[outcome];
      for (const listener of listeners) listener();
    }
    sending = false;
  }

  return {
    start(saved) {
      // An answer that came while a save ran, or after one failed, may be from before it.
      if (saved && !held.has(saved)) held.set(saved, unsaved ? changes - 1 : changes);
      if (last && (!saved || held.get(saved)! < changes)) return last;
      return saved?.hidden ?? null;
    },
    change(hidden, save) {
      last = hidden;
      changes += 1;
      unsaved = true;
      next = () => save(hidden);
      if (!sending) void send();
    },
    failure: () => failure,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

/** This tab's. A page loaded afresh starts a new one. */
export const modelChoices = createModelChoices();
