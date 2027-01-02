"use client";
// "Morning email" on the Alerts page (MEDI-780): when the daily email comes, in which time zone, and
// how long it waits for an avalanche forecast that is not out. Every change saves at once. The rules
// are in morning-email.ts, and morning-email-session.ts holds the settings and runs the saves.
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { tooManyRequestsText } from "../../lib/rate-limit";
import {
  SEND_TIMES,
  timeLabel,
  waitTimes,
  withSendAt,
  type MorningEmail,
  type MorningEmailOutcome,
  type MorningEmailResult,
} from "./morning-email";
import { morningEmailSession, type MorningEmailSession } from "./morning-email-session";

export type SaveMorningEmail = (settings: MorningEmail) => Promise<MorningEmailOutcome>;

export function MorningEmailSection({
  loaded,
  scheduleNote,
  save,
}: {
  loaded: MorningEmailResult;
  /** What the email's schedule can't do yet, or null. */
  scheduleNote: string | null;
  save: SaveMorningEmail;
}) {
  return (
    <section className="morning-email" aria-labelledby="morning-email-heading">
      <h2 id="morning-email-heading">Morning email</h2>
      {loaded.ok ? (
        <>
          <p>One email with each area that has Morning summary on for Email.</p>
          <Times loaded={loaded.settings} save={save} />
          {scheduleNote ? <p className="muted">{scheduleNote}</p> : null}
        </>
      ) : (
        <p role="alert">
          {"failure" in loaded
            ? tooManyRequestsText(loaded.retryAfterSeconds)
            : "Medi couldn't reach your email times. Reload the page in a few minutes."}
        </p>
      )}
    </section>
  );
}

function Times({ loaded, save }: { loaded: MorningEmail; save: SaveMorningEmail }) {
  const before = useRef<MorningEmailSession>(undefined);
  const session = morningEmailSession(loaded, before.current);
  before.current = session;
  const { settings, note } = useSyncExternalStore(session.subscribe, session.get, session.get);
  const { sendAt, timeZone, waitUntil } = settings;
  const change = (next: MorningEmail) => void session.change(next, () => save(next));
  return (
    <>
      <label>
        Send at
        <select
          value={sendAt}
          onChange={(event) => change(withSendAt(settings, event.target.value))}
        >
          {SEND_TIMES.map((time) => (
            <option key={time} value={time}>
              {timeLabel(time)}
            </option>
          ))}
        </select>
      </label>
      <label>
        Time zone
        <ZoneSelect value={timeZone} onPick={(zone) => change({ ...settings, timeZone: zone })} />
      </label>
      <label>
        Wait for today&apos;s avalanche forecast until
        <select
          value={waitUntil}
          onChange={(event) => change({ ...settings, waitUntil: event.target.value })}
        >
          <option value={sendAt}>Don&apos;t wait</option>
          {waitTimes(sendAt).map((time) => (
            <option key={time} value={time}>
              {timeLabel(time)}
            </option>
          ))}
        </select>
      </label>
      <div className="morning-email-note">
        <p role="status">{note && note.kind !== "failed" ? note.text : ""}</p>
        <p role="alert" className="error">
          {note?.kind === "failed" ? note.text : ""}
        </p>
      </div>
    </>
  );
}

/** The chosen zone, then, once the browser has said which it knows, its own first and all the others. */
function ZoneSelect({ value, onPick }: { value: string; onPick: (zone: string) => void }) {
  const [here, setHere] = useState<string | null>(null);
  const [all, setAll] = useState<readonly string[]>([]);
  useEffect(() => {
    setHere(Intl.DateTimeFormat().resolvedOptions().timeZone);
    setAll(Intl.supportedValuesOf("timeZone"));
  }, []);
  const others = [...new Set([value, ...all])].filter((zone) => zone !== here).sort();
  const option = (zone: string) => (
    <option key={zone} value={zone}>
      {zone.replaceAll("_", " ")}
    </option>
  );
  return (
    <select value={value} onChange={(event) => onPick(event.target.value)}>
      {here ? <optgroup label="This device">{option(here)}</optgroup> : null}
      <optgroup label="All time zones">{others.map(option)}</optgroup>
    </select>
  );
}
