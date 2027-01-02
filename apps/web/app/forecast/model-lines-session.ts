// The choices of models made in this tab and their way to the account (MEDI-428, ADR-0950), apart from
// React. They outlive the charts: a press is saved even when the reader leaves the view at once, and after
// Back Next.js shows an earlier answer from the server, which doesn't have the newer choice. They belong to
// one account: signing out and in again doesn't load the page afresh, so another account's answer drops
// them. On the server nobody makes a choice, so no list is ever kept there.
import type { SavedModels, SaveModelsOutcome } from "./model-lines";

export type SaveModels = (hidden: string[]) => Promise<SaveModelsOutcome>;

/** Under the key when the last choice is not in the account. */
export const NOT_SAVED: Record<Extract<SaveModelsOutcome, string>, string> = {
  failed: "Not saved to your account. This page keeps your choice. Change a model to try again.",
  signed_out:
    "Not saved to your account, because your sign-in has ended. Load the page again to sign in.",
};

export interface ModelChoices {
  /**
   * The models that are off when charts open with the server's answer: the account's choice, or the one
   * last made in this tab when that is newer. Null when there is neither. An answer for another account
   * forgets what was chosen in this tab, and drops a save not yet sent.
   */
  start: (saved: SavedModels | null) => string[] | null;
  /** Saves a new choice. Of several made quickly, the last one is always sent, and sent last. */
  change: (hidden: string[], save: SaveModels) => void;
  /** Why the last choice is not in the account, or null. */
  failure: () => string | null;
  subscribe: (listener: () => void) => () => void;
}

export function createModelChoices(): ModelChoices {
  /** Whose choices these are. */
  let account: string | null = null;
  /** The last choice made in this tab. */
  let last: string[] | null = null;
  /** When the server stored `last`, on its clock. Null while the account may not have it. */
  let savedAt: number | null = null;
  let failure: string | null = null;
  /** The save to send next. A newer choice takes its place. */
  let next: (() => Promise<SaveModelsOutcome>) | null = null;
  let sending = false;
  const listeners = new Set<() => void>();

  /** One save at a time, so an older one can't arrive after a newer one. */
  async function send() {
    sending = true;
    while (next) {
      const call = next;
      const owner = account;
      next = null;
      // A dropped connection throws.
      const outcome = await call().catch((): SaveModelsOutcome => "failed");
      // A newer choice is waiting, or someone else has signed in: this answer no longer matters.
      if (next || owner !== account) continue;
      savedAt = typeof outcome === "string" ? null : outcome.savedAt;
      failure = typeof outcome === "string" ? NOT_SAVED[outcome] : null;
      for (const listener of listeners) listener();
    }
    sending = false;
  }

  return {
    start(saved) {
      if (saved && saved.account !== account) {
        account = saved.account;
        last = null;
        savedAt = null;
        failure = null;
        next = null;
      }
      const hidden = saved?.hidden ?? null;
      // An answer read before the last choice was stored may not hold it, however late it is drawn.
      if (last && (!hidden || savedAt === null || saved!.readAt <= savedAt)) return last;
      return hidden;
    },
    change(hidden, save) {
      last = hidden;
      savedAt = null;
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
