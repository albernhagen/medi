"use client";
// When the page's data was loaded, with a Refresh button, near the top of the Areas and forecast
// pages (MEDI-647). It also loads the data again, once, when the page is shown again and the data
// is old. reload.ts decides; this reads the browser and does it. The reload is the app router's
// refresh, which keeps the scroll position and what the page's components hold, such as the charts'
// choices and a chosen row. Nothing here tries again by itself after a reload that failed.
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, useTransition } from "react";
import { formIsOpen, useFormIsOpen } from "./open-forms";
import { answerReload, loadedText, type ReloadAsk } from "./reload";

const MINUTE_MS = 60_000;
/** Long enough for the web server to start from nothing. */
const REACH_TIMEOUT_MS = 20_000;

const NOTES = {
  offline: "No connection. This page refreshes when it is back, or press Refresh.",
  form: "Save or cancel the open form first.",
};

/**
 * Whether Medi's web server answers, asked with its smallest open file. A phone that just woke says
 * it is online before it is, and the router answers a failed refresh by leaving for the browser's
 * own error page, which an installed app has no way back from. The wait also lets the router finish
 * its own work on "pageshow", which would drop a refresh already on its way.
 */
async function reachable(): Promise<boolean> {
  try {
    const signal = AbortSignal.timeout(REACH_TIMEOUT_MS);
    await fetch("/icon.svg", { method: "HEAD", cache: "no-store", signal });
    return true;
  } catch {
    return false;
  }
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
  const router = useRouter();
  const [running, startReload] = useTransition();
  // Null on the server and the first paint, so both draw the same time.
  const [now, setNow] = useState<Date | null>(null);
  const [note, setNote] = useState<keyof typeof NOTES | null>(null);
  const formOpen = useFormIsOpen();
  // `running` is only true from the next render, and two events can come before it.
  const busy = useRef(false);
  const onPage = useRef(false);

  useEffect(() => {
    if (!running) busy.current = false;
  }, [running]);

  function reload() {
    busy.current = true;
    setNote(null);
    startReload(async () => {
      const reached = await reachable();
      // The user may have opened a form or left the page in the meantime.
      if (!onPage.current || formIsOpen()) return;
      // `running` stays true until the router has the new data on the page.
      startReload(() => (reached ? router.refresh() : setNote("offline")));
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
      waiting: note === "offline",
    });
    if (answer === "reload") reload();
    if (answer === "wait") setNote("offline");
    if (answer === "form" && why === "pressed") setNote("form");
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
      if (document.visibilityState === "hidden") setNote(null);
      else shown();
    };
    const online = () => latest.current("online");
    tick();
    const timer = setInterval(tick, MINUTE_MS);
    document.addEventListener("visibilitychange", changed);
    window.addEventListener("pageshow", shown);
    window.addEventListener("online", online);
    return () => {
      onPage.current = false;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", changed);
      window.removeEventListener("pageshow", shown);
      window.removeEventListener("online", online);
    };
  }, []);

  const shownNote = note === "form" && !formOpen ? null : note;
  return (
    <div className="data-age">
      <p className="muted">
        {failed ? "Tried" : "Updated"}{" "}
        <time dateTime={loadedAt}>{loadedText(loadedAt, now && { now })}</time>
        {more ? `. ${more}` : null}
      </p>
      {/* aria-disabled, not disabled, so a keyboard press doesn't lose its place. */}
      <button
        type="button"
        className="button-quiet"
        aria-disabled={running || undefined}
        aria-busy={running || undefined}
        onClick={() => ask("pressed")}
      >
        {running ? "Refreshing…" : "Refresh"}
      </button>
      <p className="data-age-note" role="status">
        {shownNote ? NOTES[shownNote] : null}
      </p>
    </div>
  );
}
