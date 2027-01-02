// What the Alerts page holds while a person changes their alerts (MEDI-585), apart from React: the
// choices it shows, the ones really saved, and the saves under way. It is kept with the page as the
// server sent it, not in the component. After Back, Next.js shows that same page again without
// asking the server, so a component that started from the page's own choices would show old ones,
// and its next save, which sends all of an area's choices, would write them over the saved ones.
import { UNCONFIRMED, type AlertChoices, type SaveOutcome } from "./alerts";

export interface AreaAlerts {
  id: string;
  name: string;
  choices: AlertChoices;
}

/** The line under an area: a save is running, or what the last one came to. */
export type Note = { kind: "saving" | "saved" | "failed"; text: string };

const SAVING: Note = { kind: "saving", text: "Saving…" };

/** What the page shows. */
interface Shown {
  choices: ReadonlyMap<string, AlertChoices>;
  notes: ReadonlyMap<string, Note>;
  /** While every area is being set, nothing else can change. */
  copying: boolean;
}

export interface AlertsSession {
  get: () => Shown;
  subscribe: (listener: () => void) => () => void;
  /** Shows `next` on one area at once, then saves it. */
  change: (id: string, next: AlertChoices, call: () => Promise<SaveOutcome>) => Promise<void>;
  /** Gives every area the choices of `id`. */
  copy: (id: string, call: (choices: AlertChoices) => Promise<SaveOutcome>) => Promise<void>;
  /**
   * Takes the choices of a list the server sent again, for each area with no save running or
   * waiting. It tells no listener: the caller reads them next, in the same render.
   */
  reload: (areas: readonly AreaAlerts[]) => void;
}

/** An action that threw (a dropped connection, say) is an answer that never came. */
async function attempt(call: () => Promise<SaveOutcome>): Promise<SaveOutcome> {
  try {
    return await call();
  } catch {
    return UNCONFIRMED;
  }
}

/** A copy of `map` with `value` for each of `ids`. */
function withEach<T>(
  map: ReadonlyMap<string, T>,
  ids: readonly string[],
  value: (id: string) => T,
) {
  const next = new Map(map);
  for (const id of ids) next.set(id, value(id));
  return next;
}

function start(areas: readonly AreaAlerts[]): AlertsSession {
  let shown: Shown = {
    choices: new Map(areas.map(({ id, choices }) => [id, choices])),
    notes: new Map(),
    copying: false,
  };
  /** What Medi last knew to be saved. */
  const saved = new Map(shown.choices);
  /** The save each area waits for, if any, and the save in front of the next one. */
  const newest = new Map<string, number>();
  let count = 0;
  let queue = Promise.resolve();
  const listeners = new Set<() => void>();
  const show = (part: Partial<Shown>) => {
    shown = { ...shown, ...part };
    for (const listener of listeners) listener();
  };

  /** Shows `next` on `ids` at once, then saves it. The note goes under `from`. */
  function save(
    from: string,
    ids: readonly string[],
    next: AlertChoices,
    call: () => Promise<SaveOutcome>,
    done: string,
  ): Promise<void> {
    const mine = ++count;
    for (const id of ids) newest.set(id, mine);
    const waiting = () => ids.filter((id) => newest.get(id) === mine);
    show({
      choices: withEach(shown.choices, ids, () => next),
      notes: withEach(shown.notes, [from], () => SAVING),
    });
    queue = queue.then(async () => {
      if (waiting().length === 0) return;
      const outcome = await attempt(call);
      for (const [id, choices] of outcome.choices) saved.set(id, choices);
      // An area changed again while this ran shows the newer choice, whose save is next.
      const settled = waiting();
      for (const id of settled) newest.delete(id);
      show({ choices: withEach(shown.choices, settled, (id) => saved.get(id)!) });
      if (!settled.includes(from)) return;
      const note: Note =
        outcome.status === "saved"
          ? { kind: "saved", text: done }
          : { kind: "failed", text: outcome.message };
      show({ notes: withEach(shown.notes, [from], () => note) });
    });
    return queue;
  }

  return {
    get: () => shown,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    change: (id, next, call) => save(id, [id], next, call, "Saved."),
    async copy(id, call) {
      const choices = shown.choices.get(id)!;
      // An earlier note on another area is no longer about what it shows.
      show({ copying: true, notes: new Map() });
      await save(
        id,
        areas.map((area) => area.id),
        choices,
        () => call(choices),
        `Saved for all ${areas.length} areas.`,
      );
      show({ copying: false });
    },
    reload(sent) {
      const idle = new Map(
        sent.filter(({ id }) => !newest.has(id)).map(({ id, choices }) => [id, choices]),
      );
      for (const [id, choices] of idle) saved.set(id, choices);
      shown = { ...shown, choices: new Map([...shown.choices, ...idle]) };
    },
  };
}

/**
 * By the list the server sent: a page loaded again sends a new list, which starts afresh. Choosing other
 * units loads the page's data again under the open list (MEDI-901), and a save may still be running or
 * waiting then. So a new list of the same areas goes on with the session on screen, which takes the
 * server's choices for every area with no such save.
 */
const sessions = new WeakMap<readonly AreaAlerts[], AlertsSession>();

export function sessionFor(
  areas: readonly AreaAlerts[],
  onScreen?: AlertsSession | undefined,
): AlertsSession {
  const known = onScreen?.get().choices;
  const same = known?.size === areas.length && areas.every(({ id }) => known.has(id));
  let session = sessions.get(areas);
  if (!session) {
    if (same) onScreen!.reload(areas);
    session = same ? onScreen! : start(areas);
    sessions.set(areas, session);
  }
  return session;
}
