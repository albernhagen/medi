"use client";
// The Alerts page's list (MEDI-585): a row per saved area with its choices in words, which opens to
// the six alerts. Every change saves at once through a server action. The page shows a change
// straight away; when a save fails it goes back to what is really saved and says so. Saves run one
// at a time, in order, and a change made while another waits replaces it: each save sends all of an
// area's choices, so only the newest one matters. The rules and sentences are in alerts.ts.
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Measure } from "../../components/measure";
import { length, spokenLengths } from "../../lib/units";
import { dangerLabel, type DangerLevel } from "../areas/areas-map";
import {
  ALERTS,
  choicesInWords,
  INCHES,
  LEVELS,
  UNCONFIRMED,
  type AlertChoices,
  type AlertType,
  type SaveOutcome,
} from "./alerts";

export interface AreaAlerts {
  id: string;
  name: string;
  choices: AlertChoices;
}

/** The server actions the list calls, passed in from the server. */
export interface AlertActions {
  save: (id: string, choices: AlertChoices) => Promise<SaveOutcome>;
  saveForAll: (choices: AlertChoices) => Promise<SaveOutcome>;
}

/** The line under an area: a save is running, or what the last one came to. */
type Note = { kind: "saving" | "saved" | "failed"; text: string };

const SAVING: Note = { kind: "saving", text: "Saving…" };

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

export function AlertsList({
  areas,
  openArea,
  actions,
}: {
  areas: readonly AreaAlerts[];
  /** The area the address names, open at first and scrolled to. */
  openArea: string | null;
  actions: AlertActions;
}) {
  const initial = () => new Map(areas.map(({ id, choices }) => [id, choices]));
  /** What the page shows. */
  const [shown, setShown] = useState<ReadonlyMap<string, AlertChoices>>(initial);
  const [notes, setNotes] = useState<ReadonlyMap<string, Note>>(new Map());
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set(openArea ? [openArea] : []));
  /** While every area is being set, nothing else can change. */
  const [copying, setCopying] = useState(false);
  /** What Medi last knew to be saved. */
  const saved = useRef(new Map(shown));
  /** The save each area waits for, and the save in front of the next one. */
  const newest = useRef(new Map<string, number>());
  const count = useRef(0);
  const queue = useRef(Promise.resolve());

  useEffect(() => {
    // The first area is in view already, under the heading.
    if (areas.findIndex(({ id }) => id === openArea) < 1) return;
    document.getElementById(`alerts-${openArea}`)?.scrollIntoView({ block: "start" });
    // Once, when the page opens: later renders have the same areas and address.
  }, []);

  /** Shows `next` on `ids` at once, then saves it. The note goes under `from`. */
  function change(
    from: string,
    ids: readonly string[],
    next: AlertChoices,
    call: () => Promise<SaveOutcome>,
    done: string,
  ): Promise<void> {
    const mine = ++count.current;
    for (const id of ids) newest.current.set(id, mine);
    const waiting = () => ids.filter((id) => newest.current.get(id) === mine);
    setShown((before) => withEach(before, ids, () => next));
    setNotes((before) => withEach(before, [from], () => SAVING));
    queue.current = queue.current.then(async () => {
      if (waiting().length === 0) return;
      const outcome = await attempt(call);
      for (const [id, choices] of outcome.choices) saved.current.set(id, choices);
      // An area changed again while this ran shows the newer choice, whose save is next.
      const settled = waiting();
      setShown((before) => withEach(before, settled, (id) => saved.current.get(id)!));
      if (!settled.includes(from)) return;
      const note: Note =
        outcome.status === "saved"
          ? { kind: "saved", text: done }
          : { kind: "failed", text: outcome.message };
      setNotes((before) => withEach(before, [from], () => note));
    });
    return queue.current;
  }

  const toggle = (id: string) =>
    setOpen((before) => {
      const next = new Set(before);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  return (
    <ul className="alerts-list">
      {areas.map(({ id, name }) => {
        const choices = shown.get(id)!;
        return (
          <AreaRow
            key={id}
            id={id}
            name={name}
            choices={choices}
            note={notes.get(id)}
            open={open.has(id)}
            others={areas.length - 1}
            copying={copying}
            onToggle={() => toggle(id)}
            onChange={(next) => void change(id, [id], next, () => actions.save(id, next), "Saved.")}
            onCopy={async () => {
              setCopying(true);
              // An earlier note on another area is no longer about what it shows.
              setNotes(new Map());
              await change(
                id,
                areas.map((area) => area.id),
                choices,
                () => actions.saveForAll(choices),
                `Saved for all ${areas.length} areas.`,
              );
              setCopying(false);
            }}
          />
        );
      })}
    </ul>
  );
}

function AreaRow({
  id,
  name,
  choices,
  note,
  open,
  others,
  copying,
  onToggle,
  onChange,
  onCopy,
}: {
  id: string;
  name: string;
  choices: AlertChoices;
  note: Note | undefined;
  open: boolean;
  /** How many other areas there are. */
  others: number;
  copying: boolean;
  onToggle: () => void;
  onChange: (next: AlertChoices) => void;
  onCopy: () => Promise<void>;
}) {
  const panel = `alerts-panel-${id}`;
  const words = `alerts-words-${id}`;
  return (
    <li id={`alerts-${id}`}>
      <h2>
        <button
          type="button"
          className="alerts-toggle"
          aria-expanded={open}
          aria-controls={panel}
          aria-describedby={words}
          onClick={onToggle}
        >
          {name}
        </button>
      </h2>
      <p id={words} className="muted">
        <Measure text={choicesInWords(choices)} />
      </p>
      <div id={panel} hidden={!open}>
        <fieldset className="alerts-choices" disabled={copying}>
          <legend className="visually-hidden">Alerts for {name}</legend>
          {ALERTS.map((alert) => (
            <AlertRow
              key={alert.type}
              id={`${alert.type}-${id}`}
              type={alert.type}
              name={alert.name}
              choices={choices}
              onChange={onChange}
            />
          ))}
        </fieldset>
        {others > 0 ? (
          <CopyToAll name={name} others={others} copying={copying} onCopy={onCopy} />
        ) : null}
      </div>
      {/* Outside the panel, so closing the area doesn't hide a save that failed. */}
      <div className="alerts-note">
        <p role="status">{note && note.kind !== "failed" ? note.text : ""}</p>
        <p role="alert" className="error">
          {note?.kind === "failed" ? note.text : ""}
        </p>
      </div>
    </li>
  );
}

/** One alert: its name, its level or amount when it has one, and a checkbox for each way to send it. */
function AlertRow({
  id,
  type,
  name,
  choices,
  onChange,
}: {
  id: string;
  type: AlertType;
  name: string;
  choices: AlertChoices;
  onChange: (next: AlertChoices) => void;
}) {
  const set = (part: object) => onChange({ ...choices, [type]: { ...choices[type], ...part } });
  return (
    <div className="alert-choice" role="group" aria-labelledby={`${id}-name`}>
      <span id={`${id}-name`} className="alert-choice-name">
        {name}
      </span>
      {(["email", "phone"] as const).map((channel) => (
        <label key={channel} className="alert-check">
          <input
            type="checkbox"
            checked={choices[type][channel]}
            onChange={(event) => set({ [channel]: event.target.checked })}
          />
          {channel === "email" ? "Email" : "Phone"}
        </label>
      ))}
      {type === "danger" ? (
        <label className="alert-amount">
          Level
          <select
            value={choices.danger.level}
            onChange={(event) => set({ level: Number(event.target.value) as DangerLevel })}
          >
            {LEVELS.map((level) => (
              <option key={level} value={level}>
                {dangerLabel(level)}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      {type === "snow" ? (
        <label className="alert-amount">
          At least
          <select
            value={choices.snow.inches}
            onChange={(event) => set({ inches: Number(event.target.value) })}
          >
            {INCHES.map((inches) => (
              <option key={inches} value={inches} aria-label={spokenLengths(length(inches))}>
                {length(inches)}
              </option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}

/** "Use these for all my areas", which asks first: it replaces what every other area has. */
function CopyToAll({
  name,
  others,
  copying,
  onCopy,
}: {
  name: string;
  others: number;
  copying: boolean;
  onCopy: () => Promise<void>;
}) {
  const [asking, setAsking] = useState(false);
  const [focus, setFocus] = useState<"cancel" | "button" | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  // Focus moves after the buttons have drawn, since the target may not exist before.
  useEffect(() => {
    if (!focus) return;
    (focus === "cancel" ? cancel : button).current?.focus();
    setFocus(null);
  }, [focus]);
  const close = () => {
    setAsking(false);
    setFocus("button");
  };
  if (!asking) {
    return (
      <button
        ref={button}
        type="button"
        className="button-quiet"
        disabled={copying}
        onClick={() => {
          setAsking(true);
          setFocus("cancel");
        }}
      >
        Use these for all my areas
      </button>
    );
  }
  const question =
    others === 1
      ? "Replace the alerts on your other area with these?"
      : `Replace the alerts on your ${others} other areas with these?`;
  return (
    <div
      className="area-confirm"
      role="group"
      aria-label={question}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.key !== "Escape" || copying) return;
        event.preventDefault();
        close();
      }}
    >
      <p>{question} This can&apos;t be undone.</p>
      <div className="area-actions">
        <button
          type="button"
          disabled={copying}
          onClick={async () => {
            await onCopy();
            close();
          }}
        >
          {copying ? "Replacing…" : "Replace"}
          <span className="visually-hidden"> with the alerts for {name}</span>
        </button>
        <button
          ref={cancel}
          type="button"
          className="button-quiet"
          disabled={copying}
          onClick={close}
        >
          Cancel
        </button>
      </div>
    </div>
  );
}
