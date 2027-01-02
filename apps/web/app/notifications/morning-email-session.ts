// What the "Morning email" group holds while a person changes it (MEDI-780), apart from React: the
// settings it shows, the ones really saved, and the saves under way. As in alerts-session.ts it is
// kept with the page as the server sent it: after Back, Next.js shows that same page again, and a
// component that started from the page's own settings would show old ones and save them over the new.
import type { Note } from "./alerts-session";
import {
  MORNING_EMAIL_UNCONFIRMED,
  type MorningEmail,
  type MorningEmailOutcome,
} from "./morning-email";

interface Shown {
  settings: MorningEmail;
  note: Note | null;
}

export interface MorningEmailSession {
  get: () => Shown;
  subscribe: (listener: () => void) => () => void;
  /** Shows `next` at once, then saves it. Saves run in order, and only the newest waiting one. */
  change: (next: MorningEmail, save: () => Promise<MorningEmailOutcome>) => Promise<void>;
}

function start(loaded: MorningEmail): MorningEmailSession {
  let shown: Shown = { settings: loaded, note: null };
  let saved = loaded;
  let newest = 0;
  let queue = Promise.resolve();
  const listeners = new Set<() => void>();
  const show = (next: Shown) => {
    shown = next;
    for (const listener of listeners) listener();
  };
  return {
    get: () => shown,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    change(next, save) {
      const mine = ++newest;
      show({ settings: next, note: { kind: "saving", text: "Saving…" } });
      queue = queue.then(async () => {
        if (mine !== newest) return;
        // An action that threw (a dropped connection, say) is an answer that never came.
        const outcome = await save().catch(() => MORNING_EMAIL_UNCONFIRMED);
        saved = outcome.settings ?? saved;
        // Changed again while this ran: that save is next, and it has the newer settings.
        if (mine !== newest) return;
        show({
          settings: saved,
          note:
            outcome.status === "saved"
              ? { kind: "saved", text: "Saved." }
              : { kind: "failed", text: outcome.message },
        });
      });
      return queue;
    },
  };
}

/**
 * By the settings the server sent: a page loaded again sends new ones, which start afresh. Choosing other
 * units draws the page again under the open group (MEDI-901): while a save runs or waits then, the
 * session on screen goes on, because the server's answer may not have that change yet.
 */
const sessions = new WeakMap<MorningEmail, MorningEmailSession>();

export function morningEmailSession(
  loaded: MorningEmail,
  onScreen?: MorningEmailSession | undefined,
): MorningEmailSession {
  const saving = onScreen?.get().note?.kind === "saving" ? onScreen : undefined;
  const session = sessions.get(loaded) ?? saving ?? start(loaded);
  sessions.set(loaded, session);
  return session;
}
