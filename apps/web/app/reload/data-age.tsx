"use client";
// When the page's data was loaded, with a Refresh button, near the top of the Areas and forecast
// pages (MEDI-647). An area page with a forecast has its own header instead (forecast/area-head.tsx),
// with the same Refresh and note and the forecast's own time. It also loads the data again, once, when
// the page is shown again and the data is old. reload.ts decides; this reads the browser and does it.
// The reload is the app router's refresh, which keeps the scroll position and what the page's components hold, such as the charts'
// choices and a chosen row. Nothing here tries again by itself after a reload that failed; only the
// check that Medi can be reached, which comes before a reload, is tried a few times.
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, useTransition } from "react";
import { noteLoad } from "../../lib/kept-pages-browser";
import { formIsOpen, useFormIsOpen } from "./open-forms";
import { answerReload, loadedText, retryAfterMs, type ReloadAsk } from "./reload";

const MINUTE_MS = 60_000;
/** Long enough for the web server to start from nothing. */
const REACH_TIMEOUT_MS = 20_000;

const NOTES = {
  offline: "No connection. This page refreshes when it is back, or press Refresh.",
  unreachable: "Medi can't be reached. This page tries a few more times, or press Refresh.",
  stopped: "Medi can't be reached. Press Refresh to try again.",
  form: "Save or cancel the open form first.",
};

/**
 * Whether Medi's web server answers, asked with its smallest open file. A phone that just woke says
 * it is online before it is, and the router answers a refresh that failed, or that got a server
 * error such as 503 during a release, by leaving for an error page, which an installed app has no
 * way back from. The wait also lets the router finish
 * its own work on "pageshow", which would drop a refresh already on its way.
 */
async function reachable(): Promise<boolean> {
  try {
    const signal = AbortSignal.timeout(REACH_TIMEOUT_MS);
    const { ok } = await fetch("/icon.svg", { method: "HEAD", cache: "no-store", signal });
    return ok;
  } catch {
    return false;
  }
}

/** What the time, the button and the note need from one place, wherever the page draws them. */
export interface Reload {
  /** The browser's clock, or null on the server and the first paint, so both draw the same time. */
  now: Date | null;
  running: boolean;
  /** Why the data wasn't loaded again, in one sentence, or null. */
  note: string | null;
  press: () => void;
}

/** Loads the page's data again on a press, and by itself when an old page is shown again. */
export function useReload(loadedAt: string): Reload {
  const router = useRouter();
  const [running, startReload] = useTransition();
  const [now, setNow] = useState<Date | null>(null);
  const [note, setNote] = useState<keyof typeof NOTES | null>(null);
  const formOpen = useFormIsOpen();
  // `running` is only true from the next render, and two events can come before it.
  const busy = useRef(false);
  const onPage = useRef(false);
  /** Tries in a row that didn't reach Medi, and the timer for the next one. */
  const failures = useRef(0);
  const retry = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => {
    if (!running) busy.current = false;
  }, [running]);

  // New data ends a page kept from earlier (MEDI-651).
  useEffect(() => noteLoad(loadedAt), [loadedAt]);

  function reload(why: ReloadAsk["why"]) {
    busy.current = true;
    clearTimeout(retry.current);
    // A try that follows a failed one keeps the note, so it isn't read out each time.
    if (why !== "retry") {
      failures.current = 0;
      setNote(null);
    }
    startReload(async () => {
      const reached = await reachable();
      // The user may have left the page, hidden it or opened a form in the meantime.
      if (!onPage.current || document.visibilityState === "hidden") return;
      if (formIsOpen()) return setNote(null);
      if (navigator.onLine === false) return setNote("offline");
      if (reached) {
        setNote(null);
        // `running` stays true until the router has the new data on the page.
        return startReload(() => router.refresh());
      }
      failures.current++;
      const wait = retryAfterMs(failures.current);
      setNote(wait === null ? "stopped" : "unreachable");
      if (wait !== null) retry.current = setTimeout(() => latest.current("retry"), wait);
    });
  }

  function ask(why: ReloadAsk["why"]) {
    const answer = answerReload({
      why,
      ageMs: Date.now() - Date.parse(loadedAt),
      visible: document.visibilityState !== "hidden",
      online: navigator.onLine !== false,
      formOpen: formIsOpen(),
      running: busy.current,
      waiting: note === "offline" || note === "unreachable" || note === "stopped",
    });
    if (answer === "reload") reload(why);
    if (answer === "wait") setNote("offline");
    // An open form ends what was waiting for the connection, so no note goes on promising it.
    if (answer === "form") setNote(why === "pressed" ? "form" : null);
  }

  // The listeners are added once and always call the last render's `ask`.
  const latest = useRef(ask);
  latest.current = ask;
  useEffect(() => {
    onPage.current = true;
    const tick = () => setNow(new Date());
    const shown = () => {
      tick();
      latest.current("shown");
    };
    const changed = () => {
      // Hidden: what was waiting for the connection ends here, and the next return decides anew.
      if (document.visibilityState === "hidden") {
        clearTimeout(retry.current);
        setNote(null);
      } else shown();
    };
    const online = () => latest.current("online");
    tick();
    const timer = setInterval(tick, MINUTE_MS);
    document.addEventListener("visibilitychange", changed);
    window.addEventListener("pageshow", shown);
    window.addEventListener("online", online);
    return () => {
      onPage.current = false;
      clearTimeout(retry.current);
      clearInterval(timer);
      document.removeEventListener("visibilitychange", changed);
      window.removeEventListener("pageshow", shown);
      window.removeEventListener("online", online);
    };
  }, []);

  const shownNote = note === "form" && !formOpen ? null : note;
  return { now, running, note: shownNote && NOTES[shownNote], press: () => ask("pressed") };
}

/** "Updated 6:55 AM", or "Tried 6:55 AM" when the page's main data didn't load. */
function LoadedTime({
  loadedAt,
  now,
  failed = false,
}: {
  loadedAt: string;
  now: Date | null;
  failed?: boolean;
}) {
  return (
    <>
      {failed ? "Tried" : "Updated"}{" "}
      <time dateTime={loadedAt}>{loadedText(loadedAt, now && { now })}</time>
    </>
  );
}

export function RefreshButton({ reload }: { reload: Reload }) {
  return (
    // aria-disabled, not disabled, so a keyboard press doesn't lose its place.
    <button
      type="button"
      className="button-quiet refresh-button"
      aria-disabled={reload.running || undefined}
      aria-busy={reload.running || undefined}
      onClick={reload.press}
    >
      {reload.running ? "Refreshing…" : "Refresh"}
    </button>
  );
}

/** The reason the data wasn't loaded again, announced when it changes. */
export function ReloadNote({ reload }: { reload: Reload }) {
  return (
    <p className="data-age-note" role="status">
      {reload.note}
    </p>
  );
}

export function DataAge({
  loadedAt,
  failed = false,
  more,
}: {
  /** When the server loaded the page's data, ISO 8601. */
  loadedAt: string;
  /** The page's main data didn't load: the line says when Medi tried, not "Updated". */
  failed?: boolean;
  /** A short sentence after the time, such as the number of areas. */
  more?: string | undefined;
}) {
  const reload = useReload(loadedAt);
  return (
    <div className="data-age">
      <p className="muted">
        <LoadedTime loadedAt={loadedAt} now={reload.now} failed={failed} />
        {more ? `. ${more}` : null}
      </p>
      <RefreshButton reload={reload} />
      <ReloadNote reload={reload} />
    </div>
  );
}
