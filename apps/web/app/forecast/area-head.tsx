"use client";

// The area page's header (MEDI-706, replacing MEDI-646): the name once, one quiet line of facts and
// when the weather forecast is from (MEDI-756), and one Manage button for what used to be a row of
// buttons and the long address. A place that isn't saved has "Save this area" there instead, with
// Refresh beside it.
import {
  Fragment,
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { Measure } from "../../components/measure";
import { CustomTag } from "../areas/custom-tag";
import { RefreshButton, ReloadNote, useReload } from "../reload/data-age";
import { formIsOpen } from "../reload/open-forms";
import type { Dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";

export function AreaHead({
  name,
  custom = false,
  facts,
  address,
  loadedAt,
  forecastAt,
  manage = null,
  save = null,
  children,
}: {
  name: string;
  /** A saved area on a place of the user's own, so the name has a tag (MEDI-847). */
  custom?: boolean | undefined;
  /** The elevation, then the county and state or province. */
  facts: readonly string[];
  /** The place in full, inside Manage. */
  address: string;
  /** When the server loaded the page's data, ISO 8601: it decides when an old page loads again. */
  loadedAt: string;
  /** When Medi got the weather forecast; null when the API didn't say, and then no time shows. */
  forecastAt: Dated | null;
  /** A saved area's Edit elevations, Rename and Delete; null for a place that isn't saved. */
  manage?: ReactNode;
  /** "Save this area", for a place that isn't saved. */
  save?: ReactNode;
  /** Under the quiet line: the elevation switch, and a note about old data. */
  children?: ReactNode;
}) {
  const reload = useReload(loadedAt);
  const [open, setOpen] = useState(false);
  // Closing Manage cancels a form left open in it, which would otherwise hold back Refresh unseen.
  const [round, setRound] = useState(0);
  // Refresh pressed beside the note stays there until the reload ends, though the note goes at once.
  const [pressedByNote, setPressedByNote] = useState(false);
  useEffect(() => {
    if (!reload.running) setPressedByNote(false);
  }, [reload.running]);
  const refreshByNote = {
    ...reload,
    press: () => {
      setPressedByNote(true);
      reload.press();
    },
  };
  const panel = useId();
  const button = useRef<HTMLButtonElement>(null);
  const close = () => {
    if (formIsOpen()) setRound((n) => n + 1);
    setOpen(false);
  };
  const onEscape = (event: KeyboardEvent) => {
    // A form in the panel takes the first Escape for itself.
    if (event.key !== "Escape" || event.defaultPrevented) return;
    close();
    button.current?.focus();
  };
  return (
    <header className="forecast-head">
      <div className="area-head-top">
        <div className="area-head-name">
          <h1>{name}</h1>
          {custom ? <CustomTag /> : null}
        </div>
        {manage ? (
          <button
            ref={button}
            type="button"
            className="button-quiet"
            aria-expanded={open}
            aria-controls={panel}
            onClick={() => (open ? close() : setOpen(true))}
          >
            Manage
          </button>
        ) : (
          <div className="area-head-save">
            <RefreshButton reload={reload} />
            {save}
          </div>
        )}
      </div>
      <p className="quiet head-facts">
        <Measure text={facts.join(" · ")} />
        {forecastAt ? (
          <>
            {" · "}
            <FreshnessLine what="Weather forecast from" at={forecastAt} />
          </>
        ) : null}
      </p>
      <ReloadNote reload={reload} />
      {/* The note says to press Refresh, which closed Manage hides. */}
      {manage && !open && (reload.note || (pressedByNote && reload.running)) ? (
        <RefreshButton reload={refreshByNote} />
      ) : null}
      {manage ? (
        <div id={panel} className="area-manage" hidden={!open} onKeyDown={onEscape}>
          <RefreshButton reload={reload} />
          <Fragment key={round}>{manage}</Fragment>
          <p className="quiet">{address}</p>
        </div>
      ) : null}
      {children}
    </header>
  );
}
